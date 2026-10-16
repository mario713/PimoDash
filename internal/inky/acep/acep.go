package acep

import (
	"context"
	"fmt"
	"image"
	"time"

	"github.com/mario713/pimodash/internal/inky"
)

const (
	cmdPSR  = 0x00
	cmdPWR  = 0x01
	cmdPOF  = 0x02
	cmdPON  = 0x04
	cmdDTM  = 0x10
	cmdDRF  = 0x12
	cmdPLL  = 0x30
	cmdTSE  = 0x41
	cmdCDI  = 0x50
	cmdTCON = 0x60
	cmdTRES = 0x61
	cmdPWS  = 0xE3
)

const (
	resetHold    = 100 * time.Millisecond
	resetTimeout = time.Second
	edgePoll     = 10 * time.Millisecond
)

type command struct {
	register byte
	data     []byte
}

type driver struct {
	spec           inky.Spec
	bus            inky.Bus
	setup          func(ctx context.Context, border byte) error
	phaseData      []byte
	powerTimeout   time.Duration
	refreshTimeout time.Duration
}

func New(spec inky.Spec, bus inky.Bus) (inky.Driver, error) {
	d := &driver{spec: spec, bus: bus}
	switch spec.Controller {
	case inky.ControllerUC8159:
		resolution, ok := uc8159Resolution(spec.Width, spec.Height)
		if !ok {
			return nil, unsupportedResolution(spec)
		}
		d.setup = func(ctx context.Context, border byte) error {
			return d.setupUC8159(ctx, resolution, border)
		}
		d.powerTimeout = 200 * time.Millisecond
		d.refreshTimeout = 32 * time.Second
	case inky.ControllerAC073TC1A:
		if spec.Width != ac073tc1aWidth || spec.Height != ac073tc1aHeight {
			return nil, unsupportedResolution(spec)
		}
		d.setup = d.setupAC073TC1A
		d.phaseData = []byte{0x00}
		d.powerTimeout = 400 * time.Millisecond
		d.refreshTimeout = 45 * time.Second
	default:
		return nil, fmt.Errorf("acep: controller %s is not a seven-colour panel controller", spec.Controller)
	}
	return d, nil
}

func unsupportedResolution(spec inky.Spec) error {
	return fmt.Errorf("acep: %s does not drive a %dx%d panel", spec.Controller, spec.Width, spec.Height)
}

func (d *driver) Show(ctx context.Context, frame *image.Paletted, opts inky.ShowOptions) error {
	if err := inky.CheckFrame(d.spec, frame); err != nil {
		return fmt.Errorf("acep: %w", err)
	}
	if err := inky.CheckShowOptions(d.spec, opts); err != nil {
		return fmt.Errorf("acep: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("acep: %w", err)
	}
	border, _ := d.spec.InkIndex(opts.Border)
	if err := d.update(context.WithoutCancel(ctx), frame, border); err != nil {
		return fmt.Errorf("acep: show on %s: %w", d.spec.Controller, err)
	}
	return nil
}

func (d *driver) update(ctx context.Context, frame *image.Paletted, border byte) error {
	if err := d.setup(ctx, border); err != nil {
		return err
	}
	if err := d.send(cmdDTM, d.pack(frame)); err != nil {
		return err
	}
	if err := d.send(cmdPON, nil); err != nil {
		return err
	}
	if _, err := d.waitReady(ctx, d.powerTimeout); err != nil {
		return err
	}
	if err := d.send(cmdDRF, d.phaseData); err != nil {
		return err
	}
	refreshed, err := d.waitReady(ctx, d.refreshTimeout)
	if err != nil {
		return err
	}
	if err := d.send(cmdPOF, d.phaseData); err != nil {
		return err
	}
	if _, err := d.waitReady(ctx, d.powerTimeout); err != nil {
		return err
	}
	if !refreshed {
		return inky.ErrRefreshTimeout
	}
	return nil
}

func (d *driver) pack(frame *image.Paletted) []byte {
	pixels := frame.Pix[:d.spec.Width*d.spec.Height]
	packed := make([]byte, len(pixels)/2)
	for i := range packed {
		packed[i] = pixels[2*i]<<4 | pixels[2*i+1]
	}
	return packed
}

func (d *driver) holdReset(ctx context.Context, high bool) error {
	if err := d.bus.Set(inky.LineReset, high); err != nil {
		return err
	}
	return d.bus.Sleep(ctx, resetHold)
}

func (d *driver) sendAll(commands []command) error {
	for _, c := range commands {
		if err := d.send(c.register, c.data); err != nil {
			return err
		}
	}
	return nil
}

func (d *driver) send(register byte, data []byte) error {
	if err := d.write(false, []byte{register}); err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	return d.write(true, data)
}

func (d *driver) write(isData bool, payload []byte) error {
	if err := d.bus.Set(inky.LineCS0, false); err != nil {
		return err
	}
	if err := d.bus.Set(inky.LineDC, isData); err != nil {
		return err
	}
	if err := d.bus.Tx(payload); err != nil {
		return err
	}
	return d.bus.Set(inky.LineCS0, true)
}

func (d *driver) waitReady(ctx context.Context, timeout time.Duration) (bool, error) {
	ready, err := d.bus.Ready()
	if err != nil {
		return false, err
	}
	if ready {
		return true, d.bus.Sleep(ctx, timeout)
	}
	for waited := time.Duration(0); waited < timeout; {
		if err := d.bus.Sleep(ctx, edgePoll); err != nil {
			return false, err
		}
		waited += edgePoll
		ready, err = d.bus.Ready()
		if err != nil {
			return false, err
		}
		if ready {
			return true, nil
		}
	}
	return false, nil
}
