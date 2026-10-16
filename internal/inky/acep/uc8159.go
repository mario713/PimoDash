package acep

import (
	"context"
	"encoding/binary"
)

const (
	cmdPFS = 0x03
	cmdDAM = 0x65
)

func uc8159Resolution(width, height int) (byte, bool) {
	switch {
	case width == 600 && height == 448:
		return 0b11, true
	case width == 640 && height == 400:
		return 0b10, true
	}
	return 0, false
}

func (d *driver) setupUC8159(ctx context.Context, resolution, border byte) error {
	if err := d.holdReset(ctx, false); err != nil {
		return err
	}
	if err := d.holdReset(ctx, true); err != nil {
		return err
	}
	if _, err := d.waitReady(ctx, resetTimeout); err != nil {
		return err
	}
	size := binary.BigEndian.AppendUint16(nil, uint16(d.spec.Width))
	size = binary.BigEndian.AppendUint16(size, uint16(d.spec.Height))
	return d.sendAll([]command{
		{cmdTRES, size},
		{cmdPSR, []byte{resolution<<6 | 0x2F, 0x08}},
		{cmdPWR, []byte{0x37, 0x00, 0x23, 0x23}},
		{cmdPLL, []byte{0x3C}},
		{cmdTSE, []byte{0x00}},
		{cmdCDI, []byte{border<<5 | 0x17}},
		{cmdTCON, []byte{0x22}},
		{cmdDAM, []byte{0x00}},
		{cmdPWS, []byte{0xAA}},
		{cmdPFS, []byte{0x00}},
	})
}
