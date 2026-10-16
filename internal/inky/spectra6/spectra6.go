package spectra6

import (
	"context"
	"fmt"
	"image"
	"time"

	"github.com/mario713/pimodash/internal/inky"
)

const (
	regPSR  = 0x00
	regPWR  = 0x01
	regPOF  = 0x02
	regPOFS = 0x03
	regPON  = 0x04
	regDTM  = 0x10
	regDRF  = 0x12
	regPLL  = 0x30
	regCDI  = 0x50
	regTCON = 0x60
	regTRES = 0x61
	regPTLW = 0x83
	regPWS  = 0xE3
)

const (
	refreshFull    = 0x00
	refreshPartial = 0x01
	windowEnable   = 0x01
)

const (
	resetPulse = 30 * time.Millisecond
	fastPoll   = 10 * time.Millisecond
	slowPoll   = 100 * time.Millisecond
)

func New(spec inky.Spec, bus inky.Bus) (inky.Driver, error) {
	switch spec.Controller {
	case inky.ControllerE673:
		return newSingle(spec, bus, e673())
	case inky.ControllerE640:
		return newSingle(spec, bus, e640())
	case inky.ControllerEL133UF1:
		return newDual(spec, bus)
	}
	return nil, fmt.Errorf("spectra6: controller %s is not a Spectra 6 controller", spec.Controller)
}

func inkCode(ink inky.Ink) (byte, error) {
	switch ink {
	case inky.InkBlack:
		return 0, nil
	case inky.InkWhite:
		return 1, nil
	case inky.InkYellow:
		return 2, nil
	case inky.InkRed:
		return 3, nil
	case inky.InkBlue:
		return 5, nil
	case inky.InkGreen:
		return 6, nil
	}
	return 0, fmt.Errorf("spectra6: ink %s has no controller code", ink)
}

func frameRate(speed inky.Speed) (byte, error) {
	switch speed {
	case inky.SpeedNormal:
		return 0x08, nil
	case inky.SpeedMedium:
		return 0x04, nil
	case inky.SpeedFast:
		return 0x07, nil
	}
	return 0, fmt.Errorf("spectra6: speed %s has no frame rate setting", speed)
}

type panel struct {
	spec   inky.Spec
	port   port
	layout layout
}

func newPanel(spec inky.Spec, bus inky.Bus, size image.Point, rotated bool, chipSelects ...inky.Line) (panel, error) {
	if spec.Bounds().Size() != size {
		return panel{}, fmt.Errorf("spectra6: %s drives a %dx%d panel, spec %s is %dx%d",
			spec.Controller, size.X, size.Y, spec.Model, spec.Width, spec.Height)
	}
	codes := make([]byte, len(spec.Palette))
	for i, entry := range spec.Palette {
		code, err := inkCode(entry.Ink)
		if err != nil {
			return panel{}, err
		}
		codes[i] = code
	}
	return panel{
		spec:   spec,
		port:   port{bus: bus, chipSelects: chipSelects},
		layout: layout{width: spec.Width, height: spec.Height, rotated: rotated, codes: codes},
	}, nil
}

type settings struct {
	frameRate byte
	border    byte
}

func (p panel) prepare(ctx context.Context, frame *image.Paletted, opts inky.ShowOptions) (settings, error) {
	if err := inky.CheckFrame(p.spec, frame); err != nil {
		return settings{}, fmt.Errorf("spectra6: %w", err)
	}
	if err := inky.CheckShowOptions(p.spec, opts); err != nil {
		return settings{}, fmt.Errorf("spectra6: %w", err)
	}
	rate, err := frameRate(opts.Speed)
	if err != nil {
		return settings{}, err
	}
	if err := ctx.Err(); err != nil {
		return settings{}, fmt.Errorf("spectra6: %w", err)
	}
	border, _ := p.spec.InkIndex(opts.Border)
	return settings{frameRate: rate, border: p.layout.codes[border]}, nil
}

func refreshTimedOut(timeout time.Duration) error {
	return fmt.Errorf("spectra6: refresh still running after %s: %w", timeout, inky.ErrRefreshTimeout)
}

type chips uint8

const (
	chip0 chips = 1 << iota
	chip1
	bothChips = chip0 | chip1
)

type command struct {
	chips    chips
	register byte
	data     []byte
}

type budget struct {
	timeout time.Duration
	waited  time.Duration
}

type port struct {
	bus         inky.Bus
	chipSelects []inky.Line
}

func (p port) reset(ctx context.Context, settle time.Duration) error {
	if err := p.pulseReset(ctx, settle); err != nil {
		return fmt.Errorf("spectra6: reset: %w", err)
	}
	return nil
}

func (p port) pulseReset(ctx context.Context, settle time.Duration) error {
	if err := p.bus.Set(inky.LineReset, false); err != nil {
		return err
	}
	if err := p.bus.Sleep(ctx, resetPulse); err != nil {
		return err
	}
	if err := p.bus.Set(inky.LineReset, true); err != nil {
		return err
	}
	return p.bus.Sleep(ctx, settle)
}

func (p port) run(commands ...command) error {
	for _, c := range commands {
		if err := p.transfer(c); err != nil {
			return fmt.Errorf("spectra6: command 0x%02X: %w", c.register, err)
		}
	}
	return nil
}

func (p port) transfer(c command) error {
	for i, line := range p.chipSelects {
		if c.chips&(1<<i) == 0 {
			continue
		}
		if err := p.bus.Set(line, false); err != nil {
			return err
		}
	}
	if err := p.bus.Set(inky.LineDC, false); err != nil {
		return err
	}
	if err := p.bus.Tx([]byte{c.register}); err != nil {
		return err
	}
	if c.data != nil {
		if err := p.bus.Set(inky.LineDC, true); err != nil {
			return err
		}
		if err := p.bus.Tx(c.data); err != nil {
			return err
		}
	}
	for _, line := range p.chipSelects {
		if err := p.bus.Set(line, true); err != nil {
			return err
		}
	}
	return p.bus.Set(inky.LineDC, false)
}

func (p port) ready() (bool, error) {
	ready, err := p.bus.Ready()
	if err != nil {
		return false, fmt.Errorf("spectra6: read busy line: %w", err)
	}
	return ready, nil
}

func (p port) sleep(ctx context.Context, d time.Duration) error {
	if err := p.bus.Sleep(ctx, d); err != nil {
		return fmt.Errorf("spectra6: wait for panel: %w", err)
	}
	return nil
}

func (p port) await(ctx context.Context, wantReady bool, poll time.Duration, b *budget) (bool, error) {
	for {
		ready, err := p.ready()
		if err != nil {
			return false, err
		}
		if ready == wantReady {
			return true, nil
		}
		if b.waited >= b.timeout {
			return false, nil
		}
		if err := p.sleep(ctx, poll); err != nil {
			return false, err
		}
		b.waited += poll
	}
}
