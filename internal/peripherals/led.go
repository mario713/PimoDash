package peripherals

import (
	"context"
	"fmt"
	"time"

	"github.com/mario713/pimodash/internal/errs"
)

type blink struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func (s *Service) SetLED(on bool) error {
	if s.led == nil {
		return errNoLED()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.phase == phaseStopped {
		return fmt.Errorf("%w: peripherals have shut down", errs.ErrUnavailable)
	}
	s.stopBlink()
	if err := s.led.Set(on); err != nil {
		return fmt.Errorf("peripherals: set led: %w", err)
	}
	return nil
}

func (s *Service) BlinkLED(on, off time.Duration, count uint32) error {
	if s.led == nil {
		return errNoLED()
	}
	if on <= 0 || off <= 0 {
		return fmt.Errorf("%w: blink on and off times must be positive, got %s and %s", errs.ErrInvalidArgument, on, off)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.phase == phaseStopped {
		return fmt.Errorf("%w: peripherals have shut down", errs.ErrUnavailable)
	}
	s.stopBlink()
	ctx, cancel := context.WithCancel(context.Background())
	current := &blink{cancel: cancel, done: make(chan struct{})}
	s.blink = current
	go func() {
		defer close(current.done)
		defer cancel()
		s.runBlink(ctx, on, off, count)
	}()
	return nil
}

func (s *Service) stopBlink() {
	if s.blink == nil {
		return
	}
	s.blink.cancel()
	<-s.blink.done
	s.blink = nil
}

func (s *Service) runBlink(ctx context.Context, on, off time.Duration, count uint32) {
	for cycle := uint32(0); count == 0 || cycle < count; cycle++ {
		if err := s.led.Set(true); err != nil {
			s.logger.Error("blink stopped: switching the led on failed", "error", err)
			if err := s.led.Set(false); err != nil {
				s.logger.Error("switching the led off after a failed blink failed", "error", err)
			}
			return
		}
		lit := sleep(ctx, on)
		if err := s.led.Set(false); err != nil {
			s.logger.Error("blink stopped: switching the led off failed", "error", err)
			return
		}
		if !lit || !sleep(ctx, off) {
			return
		}
	}
}

func errNoLED() error {
	return fmt.Errorf("%w: this board has no LED", errs.ErrFailedPrecondition)
}
