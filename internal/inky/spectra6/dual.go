package spectra6

import (
	"context"
	"fmt"
	"image"
	"time"

	"github.com/mario713/pimodash/internal/inky"
)

const (
	regBTSTN         = 0x05
	regBTSTP         = 0x06
	regANTM          = 0x74
	regAGID          = 0x86
	regCMDA4         = 0xA4
	regDCDC          = 0xA5
	regBuckBoostVDDN = 0xB0
	regTFTVCOMPower  = 0xB1
	regEnBuf         = 0xB6
	regBoostVDDPEn   = 0xB7
	regCCSET         = 0xE0
	regCMD66         = 0xF0
)

const (
	dualResetSettle     = 300 * time.Millisecond
	dualBusyTimeout     = time.Second
	dualRefreshTimeout  = 65 * time.Second
	partialRefreshDelay = 30 * time.Millisecond
	windowDisableDelay  = 300 * time.Millisecond
)

type dual struct {
	panel
}

func newDual(spec inky.Spec, bus inky.Bus) (inky.Driver, error) {
	if len(spec.Pins.CS) != 2 {
		return nil, fmt.Errorf("spectra6: %s needs two chip-select lines, spec %s has %d",
			spec.Controller, spec.Model, len(spec.Pins.CS))
	}
	p, err := newPanel(spec, bus, image.Pt(1600, 2*halfColumns), true, inky.LineCS0, inky.LineCS1)
	if err != nil {
		return nil, err
	}
	return &dual{panel: p}, nil
}

func (d *dual) Show(ctx context.Context, frame *image.Paletted, opts inky.ShowOptions) error {
	s, err := d.prepare(ctx, frame, opts)
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)

	whole := halfWindow{gates: span{0, d.layout.rows()/2 - 1}, sources: span{0, halfColumns - 1}}
	windows := [2]halfWindow{whole, whole}
	refresh := byte(refreshFull)
	partial := opts.Region != nil
	if partial {
		windows = halfWindows(d.layout.bounds(*opts.Region))
		refresh = refreshPartial
	}
	var data [2][]byte
	for half, w := range windows {
		data[half] = d.layout.pack(frame.Pix, w.rows(), w.columns(half))
	}

	if err := d.port.reset(ctx, dualResetSettle); err != nil {
		return err
	}
	if _, err := d.port.awaitReady(ctx, dualBusyTimeout); err != nil {
		return err
	}
	if err := d.port.run(dualSetup(s)...); err != nil {
		return err
	}
	if partial {
		err := d.port.run(
			command{chip0, regPTLW, windows[0].register()},
			command{chip1, regPTLW, windows[1].register()},
		)
		if err != nil {
			return err
		}
	}
	err = d.port.run(
		command{chip0, regDTM, data[0]},
		command{chip1, regDTM, data[1]},
		command{bothChips, regPON, nil},
	)
	if err != nil {
		return err
	}
	if _, err := d.port.awaitReady(ctx, dualBusyTimeout); err != nil {
		return err
	}
	if partial {
		if err := d.port.sleep(ctx, partialRefreshDelay); err != nil {
			return err
		}
	}
	if err := d.port.run(command{bothChips, regDRF, []byte{refresh}}); err != nil {
		return err
	}
	released, err := d.port.awaitRefresh(ctx, dualRefreshTimeout)
	if err != nil {
		return err
	}
	if err := d.port.run(command{bothChips, regPOF, []byte{0x00}}); err != nil {
		return err
	}
	if _, err := d.port.awaitReady(ctx, dualBusyTimeout); err != nil {
		return err
	}
	if partial {
		if err := d.port.sleep(ctx, windowDisableDelay); err != nil {
			return err
		}
		if err := d.port.run(command{bothChips, regPTLW, windowDisable()}); err != nil {
			return err
		}
	}
	if !released {
		return refreshTimedOut(dualRefreshTimeout)
	}
	return nil
}

func dualSetup(s settings) []command {
	return []command{
		{chip0, regANTM, []byte{0x00, 0x0C, 0x0C, 0xD9, 0xDD, 0xDD, 0x15, 0x15, 0x55}},
		{bothChips, regCMD66, []byte{0x49, 0x55, 0x13, 0x5D, 0x05, 0x10}},
		{bothChips, regPSR, []byte{0xDF, 0x6B}},
		{chip0, regDCDC, []byte{0x44, 0x54, 0x00}},
		{bothChips, regPLL, []byte{s.frameRate}},
		{bothChips, regCDI, []byte{s.border<<5 | 0x17}},
		{bothChips, regTCON, []byte{0x03, 0x03}},
		{chip0, regPOFS, []byte{0x00, 0xC0, 0x03, 0xA8}},
		{chip1, regPOFS, []byte{0x00, 0xC0, 0x03, 0x9A}},
		{bothChips, regAGID, []byte{0x10}},
		{bothChips, regPWS, []byte{0x22}},
		{bothChips, regCCSET, []byte{0x01}},
		{bothChips, regTRES, []byte{0x04, 0xB0, 0x03, 0x20}},
		{chip0, regCMDA4, []byte{0x03, 0x00, 0x01, 0x03, 0x00, 0x03, 0x00, 0x00, 0x00}},
		{chip0, regPWR, []byte{0x0F, 0x00, 0x28, 0x2C, 0x28, 0x38}},
		{chip0, regEnBuf, []byte{0x07}},
		{chip0, regBTSTP, []byte{0xE0, 0x20}},
		{chip0, regBoostVDDPEn, []byte{0x01}},
		{chip0, regBTSTN, []byte{0xE0, 0x20}},
		{chip0, regBuckBoostVDDN, []byte{0x01}},
		{chip0, regTFTVCOMPower, []byte{0x02}},
	}
}

func (p port) awaitReady(ctx context.Context, timeout time.Duration) (bool, error) {
	return p.await(ctx, true, fastPoll, &budget{timeout: timeout})
}

func (p port) awaitRefresh(ctx context.Context, timeout time.Duration) (bool, error) {
	b := budget{timeout: timeout}
	asserted, err := p.await(ctx, false, fastPoll, &b)
	if err != nil {
		return false, err
	}
	if !asserted {
		return true, nil
	}
	return p.await(ctx, true, slowPoll, &b)
}
