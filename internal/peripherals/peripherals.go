package peripherals

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/mario713/pimodash/internal/events"
	"github.com/mario713/pimodash/internal/inky"
)

const eventBuffer = 64

type ButtonAction uint8

const (
	ButtonPressed ButtonAction = iota + 1
	ButtonReleased
)

type ButtonEvent struct {
	Button string
	Action ButtonAction
	Time   time.Time
}

type Config struct {
	LED      inky.OutputPin
	Buttons  []inky.ButtonPin
	Debounce time.Duration
	Logger   *slog.Logger
}

type phase uint8

const (
	phaseIdle phase = iota
	phaseRunning
	phaseStopped
)

type Service struct {
	led      inky.OutputPin
	buttons  []inky.ButtonPin
	debounce time.Duration
	logger   *slog.Logger
	hub      *events.Hub[ButtonEvent]

	mu    sync.Mutex
	phase phase
	blink *blink
}

func New(cfg Config) (*Service, error) {
	if cfg.Logger == nil {
		return nil, errors.New("peripherals: logger is required")
	}
	if cfg.Debounce <= 0 {
		return nil, fmt.Errorf("peripherals: debounce must be positive, got %s", cfg.Debounce)
	}
	names := make(map[string]struct{}, len(cfg.Buttons))
	for _, button := range cfg.Buttons {
		if button.Name == "" {
			return nil, errors.New("peripherals: button name is empty")
		}
		if button.Pin == nil {
			return nil, fmt.Errorf("peripherals: button %s has no pin", button.Name)
		}
		if _, duplicate := names[button.Name]; duplicate {
			return nil, fmt.Errorf("peripherals: button %s is configured twice", button.Name)
		}
		names[button.Name] = struct{}{}
	}
	return &Service{
		led:      cfg.LED,
		buttons:  slices.Clone(cfg.Buttons),
		debounce: cfg.Debounce,
		logger:   cfg.Logger,
		hub:      events.NewHub[ButtonEvent](eventBuffer),
	}, nil
}

func (s *Service) Run(ctx context.Context) error {
	s.mu.Lock()
	if s.phase != phaseIdle {
		s.mu.Unlock()
		return errors.New("peripherals: Run may only be called once")
	}
	s.phase = phaseRunning
	s.mu.Unlock()

	var watchers sync.WaitGroup
	for _, button := range s.buttons {
		watchers.Go(func() { s.watch(ctx, button) })
	}
	<-ctx.Done()

	s.mu.Lock()
	s.phase = phaseStopped
	s.stopBlink()
	if s.led != nil {
		if err := s.led.Set(false); err != nil {
			s.logger.Error("switching the led off at shutdown failed", "error", err)
		}
	}
	s.mu.Unlock()

	watchers.Wait()
	s.hub.Close()
	return nil
}

func (s *Service) SubscribeButtons() *events.Subscription[ButtonEvent] {
	return s.hub.Subscribe()
}

func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
