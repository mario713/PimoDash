package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/coreos/go-systemd/v22/daemon"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"

	"github.com/mario713/pimodash/internal/assets"
	"github.com/mario713/pimodash/internal/config"
	"github.com/mario713/pimodash/internal/display"
	"github.com/mario713/pimodash/internal/host"
	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky/board"
	"github.com/mario713/pimodash/internal/peripherals"
	"github.com/mario713/pimodash/internal/server"
)

const (
	hostRoot     = "/"
	drainTimeout = 5 * time.Second
)

type App struct {
	logger      *slog.Logger
	board       *board.Board
	display     *display.Manager
	peripherals *peripherals.Service
	grpc        *grpc.Server
	listener    net.Listener
}

func New(cfg config.Config, build server.Build, logger *slog.Logger) (_ *App, err error) {
	token, err := cfg.Server.Auth.ResolveToken()
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	tlsConfig, err := cfg.Server.TLS.Load()
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	border, err := cfg.Display.BorderInk()
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	dither, err := cfg.Display.DitherMode()
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}

	brd, err := openBoard(cfg.Display, logger)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, brd.Close())
		}
	}()

	store, err := assets.Open(assets.Options{
		Dir:           cfg.Assets.Dir,
		MaxAssetBytes: cfg.Assets.MaxAssetBytes,
		MaxTotalBytes: cfg.Assets.MaxTotalBytes,
		Identify:      identifyAsset,
		Verify:        assetVerifier(imaging.Limits{MaxPixels: int(cfg.Display.MaxImagePixels)}),
	})
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}

	manager, err := display.New(display.Config{
		Spec:               brd.Spec,
		Driver:             brd.Driver,
		Assets:             store,
		Orientation:        cfg.Display.Orientation(),
		Border:             border,
		Dither:             dither,
		Saturation:         cfg.Display.Saturation,
		MinRefreshInterval: cfg.Display.MinRefreshInterval,
		MaxImagePixels:     int(cfg.Display.MaxImagePixels),
		Logger:             logger,
	})
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}

	periph, err := peripherals.New(peripherals.Config{
		LED:      brd.LED,
		Buttons:  brd.Buttons,
		Debounce: cfg.Peripherals.ButtonDebounce,
		Logger:   logger,
	})
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}

	grpcServer, err := server.New(server.Deps{
		Spec:        brd.Spec,
		Detection:   brd.Detection,
		Host:        host.NewReader(hostRoot),
		Display:     manager,
		Assets:      store,
		Peripherals: periph,
		Build:       build,
		Logger:      logger,
	}, server.Options{
		MaxMessageBytes: int(cfg.Server.MaxMessageBytes),
		Reflection:      cfg.Server.Reflection,
		AuthToken:       token,
		TLS:             tlsConfig,
	})
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}

	listener, err := listen(cfg.Server)
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}

	logger.Info("pimodashd ready",
		"version", build.Version,
		"listen", listener.Addr().String(),
		"model", brd.Spec.Model,
		"controller", string(brd.Spec.Controller),
		"authentication", cfg.Server.Auth.Mode,
		"tls", tlsConfig != nil,
	)
	return &App{
		logger:      logger,
		board:       brd,
		display:     manager,
		peripherals: periph,
		grpc:        grpcServer,
		listener:    listener,
	}, nil
}

func openBoard(cfg config.Display, logger *slog.Logger) (*board.Board, error) {
	brd, err := board.Open(board.Options{
		Driver:    cfg.Driver,
		Model:     cfg.Model,
		MockDir:   cfg.MockDir,
		NewDriver: NewDriver,
		Logger:    logger,
	})
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	return brd, nil
}

func (a *App) Addr() net.Addr {
	return a.listener.Addr()
}

func (a *App) Run(ctx context.Context) error {
	group, groupCtx := errgroup.WithContext(ctx)
	var work sync.WaitGroup
	work.Add(2)
	group.Go(func() error {
		defer work.Done()
		return a.display.Run(groupCtx)
	})
	group.Go(func() error {
		defer work.Done()
		return a.peripherals.Run(groupCtx)
	})
	group.Go(func() error {
		if err := a.grpc.Serve(a.listener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			return fmt.Errorf("app: serve gRPC: %w", err)
		}
		return nil
	})
	group.Go(func() error {
		<-groupCtx.Done()
		notify(a.logger, daemon.SdNotifyStopping)
		a.logger.Info("shutting down")
		a.stopServing(&work)
		return nil
	})
	group.Go(func() error {
		watchdog(groupCtx, a.logger)
		return nil
	})
	notify(a.logger, daemon.SdNotifyReady)

	err := group.Wait()
	return errors.Join(err, a.board.Close())
}

func (a *App) stopServing(work *sync.WaitGroup) {
	stopped := make(chan struct{})
	go func() {
		a.grpc.GracefulStop()
		close(stopped)
	}()
	work.Wait()
	timer := time.NewTimer(drainTimeout)
	defer timer.Stop()
	select {
	case <-stopped:
	case <-timer.C:
		a.logger.Info("closing the calls that are still open", "waited", drainTimeout)
		a.grpc.Stop()
		<-stopped
	}
}
