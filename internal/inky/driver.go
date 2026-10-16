package inky

import (
	"context"
	"errors"
	"fmt"
	"image"
	"time"
)

var ErrRefreshTimeout = errors.New("panel did not release its busy line before the refresh timeout")

type ShowOptions struct {
	Region *image.Rectangle
	Speed  Speed
	Border Ink
}

type Driver interface {
	Show(ctx context.Context, frame *image.Paletted, opts ShowOptions) error
}

type Line uint8

const (
	LineReset Line = iota + 1
	LineDC
	LineCS0
	LineCS1
)

func (l Line) String() string {
	switch l {
	case LineReset:
		return "reset"
	case LineDC:
		return "dc"
	case LineCS0:
		return "cs0"
	case LineCS1:
		return "cs1"
	}
	return fmt.Sprintf("line(%d)", uint8(l))
}

type Bus interface {
	Set(line Line, high bool) error
	Ready() (bool, error)
	Tx(data []byte) error
	Sleep(ctx context.Context, d time.Duration) error
}

type OutputPin interface {
	Set(high bool) error
}

type InputPin interface {
	Read() (bool, error)
	WaitForEdge(timeout time.Duration) bool
}

func CheckFrame(spec Spec, frame *image.Paletted) error {
	if frame == nil {
		return errors.New("frame is nil")
	}
	if frame.Rect != spec.Bounds() || frame.Stride != spec.Width {
		return fmt.Errorf("frame is %v with stride %d, want %v with stride %d", frame.Rect, frame.Stride, spec.Bounds(), spec.Width)
	}
	if len(frame.Pix) < spec.Width*spec.Height {
		return fmt.Errorf("frame holds %d pixels, want %d", len(frame.Pix), spec.Width*spec.Height)
	}
	limit := uint8(len(spec.Palette))
	for i, v := range frame.Pix[:spec.Width*spec.Height] {
		if v >= limit {
			return fmt.Errorf("frame pixel (%d,%d) has index %d, panel has %d inks", i%spec.Width, i/spec.Width, v, limit)
		}
	}
	return nil
}

func CheckShowOptions(spec Spec, opts ShowOptions) error {
	if !spec.SupportsSpeed(opts.Speed) {
		return fmt.Errorf("speed %s is not supported by %s", opts.Speed, spec.Controller)
	}
	if _, ok := spec.InkIndex(opts.Border); !ok {
		return fmt.Errorf("border ink %s is not available on %s", opts.Border, spec.Controller)
	}
	if opts.Region == nil {
		return nil
	}
	if !spec.PartialRefresh {
		return fmt.Errorf("partial refresh is not supported by %s", spec.Controller)
	}
	if opts.Region.Empty() || !opts.Region.In(spec.Bounds()) {
		return fmt.Errorf("region %v must be a non-empty rectangle inside %v", *opts.Region, spec.Bounds())
	}
	return nil
}

type DetectionSource uint8

const (
	DetectedByEEPROM DetectionSource = iota + 1
	DetectedByConfig
	DetectedMock
)

type Detection struct {
	Source DetectionSource
	EEPROM *EEPROM
}

type ButtonPin struct {
	Name string
	Pin  InputPin
}
