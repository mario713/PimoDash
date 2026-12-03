package server

import (
	"errors"
	"fmt"
	"time"

	"buf.build/go/protovalidate"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/reflection"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
)

const (
	keepaliveInterval      = 60 * time.Second
	keepaliveTimeout       = 20 * time.Second
	keepaliveMinClientPing = 10 * time.Second
	maxStreamsPerClient    = 64
)

func New(deps Deps, opts Options) (*grpc.Server, error) {
	if err := checkPreconditions(deps, opts); err != nil {
		return nil, err
	}
	validator, err := protovalidate.New()
	if err != nil {
		return nil, fmt.Errorf("server: build request validator: %w", err)
	}

	chain := newInterceptorChain(deps.Logger, validator)
	serverOptions := []grpc.ServerOption{
		grpc.MaxRecvMsgSize(opts.MaxMessageBytes),
		grpc.MaxConcurrentStreams(maxStreamsPerClient),
		grpc.KeepaliveParams(keepalive.ServerParameters{
			Time:    keepaliveInterval,
			Timeout: keepaliveTimeout,
		}),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             keepaliveMinClientPing,
			PermitWithoutStream: true,
		}),
		grpc.ChainUnaryInterceptor(chain.unary...),
		grpc.ChainStreamInterceptor(chain.stream...),
	}
	if opts.AuthToken != "" {
		serverOptions = append(serverOptions, grpc.InTapHandle(bearerAuth(opts.AuthToken)))
	}
	if opts.TLS != nil {
		serverOptions = append(serverOptions, grpc.Creds(credentials.NewTLS(opts.TLS)))
	}

	srv := grpc.NewServer(serverOptions...)
	pimodashv1.RegisterDeviceServiceServer(srv, &deviceService{
		host:      deps.Host,
		spec:      deps.Spec,
		detection: deps.Detection,
		build:     deps.Build,
	})
	pimodashv1.RegisterDisplayServiceServer(srv, &displayService{display: deps.Display})
	pimodashv1.RegisterAssetServiceServer(srv, &assetService{assets: deps.Assets})
	pimodashv1.RegisterPeripheralServiceServer(srv, &peripheralService{peripherals: deps.Peripherals})
	registerHealth(srv)
	if opts.Reflection {
		reflection.Register(srv)
	}
	return srv, nil
}

func checkPreconditions(deps Deps, opts Options) error {
	switch {
	case deps.Logger == nil:
		return errors.New("server: logger is required")
	case deps.Host == nil:
		return errors.New("server: host is required")
	case deps.Display == nil:
		return errors.New("server: display is required")
	case deps.Assets == nil:
		return errors.New("server: assets is required")
	case deps.Peripherals == nil:
		return errors.New("server: peripherals is required")
	case deps.Spec.Model == "":
		return errors.New("server: display spec is required")
	case opts.MaxMessageBytes <= 0:
		return fmt.Errorf("server: max message bytes must be positive, got %d", opts.MaxMessageBytes)
	}
	return nil
}

func registerHealth(srv *grpc.Server) {
	healthServer := health.NewServer()
	for service := range srv.GetServiceInfo() {
		healthServer.SetServingStatus(service, healthpb.HealthCheckResponse_SERVING)
	}
	healthpb.RegisterHealthServer(srv, healthServer)
}
