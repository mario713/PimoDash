package acep

import (
	"context"

	"github.com/mario713/pimodash/internal/inky"
)

const (
	cmdPOFS  = 0x03
	cmdBTST1 = 0x05
	cmdBTST2 = 0x06
	cmdBTST3 = 0x08
	cmdIPC   = 0x13
	cmdVDCS  = 0x82
	cmdTVDCS = 0x84
	cmdAGID  = 0x86
	cmdCMDH  = 0xAA
	cmdCCSET = 0xE0
	cmdTSSET = 0xE6
)

const (
	ac073tc1aWidth  = 800
	ac073tc1aHeight = 480
)

func (d *driver) setupAC073TC1A(ctx context.Context, border byte) error {
	if err := d.holdReset(ctx, false); err != nil {
		return err
	}
	if err := d.holdReset(ctx, true); err != nil {
		return err
	}
	if err := d.holdReset(ctx, false); err != nil {
		return err
	}
	if err := d.bus.Set(inky.LineReset, true); err != nil {
		return err
	}
	if _, err := d.waitReady(ctx, resetTimeout); err != nil {
		return err
	}
	return d.sendAll([]command{
		{cmdCMDH, []byte{0x49, 0x55, 0x20, 0x08, 0x09, 0x18}},
		{cmdPWR, []byte{0x3F, 0x00, 0x32, 0x2A, 0x0E, 0x2A}},
		{cmdPSR, []byte{0x5F, 0x69}},
		{cmdPOFS, []byte{0x00, 0x54, 0x00, 0x44}},
		{cmdBTST1, []byte{0x40, 0x1F, 0x1F, 0x2C}},
		{cmdBTST2, []byte{0x6F, 0x1F, 0x16, 0x25}},
		{cmdBTST3, []byte{0x6F, 0x1F, 0x1F, 0x22}},
		{cmdIPC, []byte{0x00, 0x04}},
		{cmdPLL, []byte{0x02}},
		{cmdTSE, []byte{0x00}},
		{cmdCDI, []byte{border<<5 | 0x17}},
		{cmdTCON, []byte{0x02, 0x00}},
		{cmdTRES, []byte{0x03, 0x20, 0x01, 0xE0}},
		{cmdVDCS, []byte{0x1E}},
		{cmdTVDCS, []byte{0x00}},
		{cmdAGID, []byte{0x00}},
		{cmdPWS, []byte{0x2F}},
		{cmdCCSET, []byte{0x00}},
		{cmdTSSET, []byte{0x00}},
	})
}
