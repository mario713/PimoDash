package spectra6

import (
	"context"
	"image"
	"time"

	"github.com/mario713/pimodash/internal/inky"
)

const (
	regBTST1 = 0x05
	regBTST2 = 0x06
	regBTST3 = 0x08
	regVDCS  = 0x82
	regCMDH  = 0xAA
)

const (
	borderFloat          = 0xFF
	singleResetSettle    = 30 * time.Millisecond
	singleBusyTimeout    = 300 * time.Millisecond
	singleRefreshTimeout = 40 * time.Second
)

type variant struct {
	size           image.Point
	rotated        bool
	resolution     []byte
	refreshBoost   []byte
	partialRefresh byte
	panelRestore   []byte
}

func e673() variant {
	return variant{
		size:           image.Pt(800, 480),
		resolution:     []byte{0x03, 0x20, 0x01, 0xE0},
		refreshBoost:   []byte{0x6F, 0x1F, 0x17, 0x49},
		partialRefresh: refreshPartial,
		panelRestore:   []byte{0x4F, 0x6E},
	}
}

func e640() variant {
	return variant{
		size:           image.Pt(600, 400),
		rotated:        true,
		resolution:     []byte{0x01, 0x90, 0x02, 0x58},
		refreshBoost:   []byte{0x6F, 0x1F, 0x17, 0x47},
		partialRefresh: refreshFull,
	}
}

type single struct {
	panel
	variant variant
}

func newSingle(spec inky.Spec, bus inky.Bus, v variant) (inky.Driver, error) {
	p, err := newPanel(spec, bus, v.size, v.rotated, inky.LineCS0)
	if err != nil {
		return nil, err
	}
	return &single{panel: p, variant: v}, nil
}

func (d *single) Show(ctx context.Context, frame *image.Paletted, opts inky.ShowOptions) error {
	s, err := d.prepare(ctx, frame, opts)
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)

	rows := span{0, d.layout.rows() - 1}
	columns := span{0, d.layout.columns() - 1}
	refresh := byte(refreshFull)
	partial := opts.Region != nil
	if partial {
		rows, columns = d.layout.bounds(*opts.Region)
		columns = columns.aligned(4)
		refresh = d.variant.partialRefresh
	}
	data := d.layout.pack(frame.Pix, rows, columns)

	if err := d.port.reset(ctx, singleResetSettle); err != nil {
		return err
	}
	if _, err := d.port.settle(ctx, singleBusyTimeout); err != nil {
		return err
	}
	if err := d.port.run(d.setup(s)...); err != nil {
		return err
	}
	if partial {
		err := d.port.run(
			command{chip0, regCDI, []byte{borderFloat}},
			command{chip0, regPTLW, windowRegister(columns.first, columns.last, rows.first, rows.last)},
		)
		if err != nil {
			return err
		}
	}
	if err := d.port.run(command{chip0, regDTM, data}, command{chip0, regPON, nil}); err != nil {
		return err
	}
	if _, err := d.port.settle(ctx, singleBusyTimeout); err != nil {
		return err
	}
	err = d.port.run(
		command{chip0, regBTST2, d.variant.refreshBoost},
		command{chip0, regDRF, []byte{refresh}},
	)
	if err != nil {
		return err
	}
	released, err := d.port.settle(ctx, singleRefreshTimeout)
	if err != nil {
		return err
	}
	if err := d.port.run(command{chip0, regPOF, []byte{0x00}}); err != nil {
		return err
	}
	if _, err := d.port.settle(ctx, singleBusyTimeout); err != nil {
		return err
	}
	if d.variant.panelRestore != nil {
		if err := d.port.run(command{chip0, regPSR, d.variant.panelRestore}); err != nil {
			return err
		}
		if _, err := d.port.settle(ctx, singleBusyTimeout); err != nil {
			return err
		}
	}
	if partial {
		if err := d.port.run(command{chip0, regPTLW, windowDisable()}); err != nil {
			return err
		}
	}
	if !released {
		return refreshTimedOut(singleRefreshTimeout)
	}
	return nil
}

func (d *single) setup(s settings) []command {
	return []command{
		{chip0, regCMDH, []byte{0x49, 0x55, 0x20, 0x08, 0x09, 0x18}},
		{chip0, regPWR, []byte{0x3F}},
		{chip0, regPSR, []byte{0x5F, 0x69}},
		{chip0, regBTST1, []byte{0x40, 0x1F, 0x1F, 0x2C}},
		{chip0, regBTST3, []byte{0x6F, 0x1F, 0x1F, 0x22}},
		{chip0, regBTST2, []byte{0x6F, 0x1F, 0x17, 0x17}},
		{chip0, regPOFS, []byte{0x00, 0x54, 0x00, 0x44}},
		{chip0, regTCON, []byte{0x02, 0x00}},
		{chip0, regPLL, []byte{s.frameRate}},
		{chip0, regCDI, []byte{s.border<<5 | 0x1F}},
		{chip0, regTRES, d.variant.resolution},
		{chip0, regPWS, []byte{0x2F}},
		{chip0, regVDCS, []byte{0x01}},
	}
}

func (p port) settle(ctx context.Context, timeout time.Duration) (bool, error) {
	ready, err := p.ready()
	if err != nil {
		return false, err
	}
	if ready {
		return true, p.sleep(ctx, timeout)
	}
	return p.await(ctx, true, slowPoll, &budget{timeout: timeout})
}
