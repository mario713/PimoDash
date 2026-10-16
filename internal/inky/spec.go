package inky

import (
	"image"
	"image/color"
)

type Controller string

const (
	ControllerUC8159    Controller = "UC8159"
	ControllerAC073TC1A Controller = "AC073TC1A"
	ControllerE673      Controller = "E673"
	ControllerE640      Controller = "E640"
	ControllerEL133UF1  Controller = "EL133UF1"
)

type Speed uint8

const (
	SpeedNormal Speed = iota + 1
	SpeedMedium
	SpeedFast
)

func (s Speed) String() string {
	switch s {
	case SpeedNormal:
		return "normal"
	case SpeedMedium:
		return "medium"
	case SpeedFast:
		return "fast"
	}
	return "unknown"
}

const NoPin = -1

type Pins struct {
	Reset      int
	Busy       int
	BusyPullUp bool
	DC         int
	CS         []int
}

type Button struct {
	Name string
	GPIO int
}

type Spec struct {
	Model          string
	Name           string
	Controller     Controller
	Variants       []uint8
	Width          int
	Height         int
	Palette        []InkColor
	PartialRefresh bool
	Speeds         []Speed
	SPIHz          int64
	Pins           Pins
	LED            int
	Buttons        []Button
}

func (s Spec) Bounds() image.Rectangle {
	return image.Rect(0, 0, s.Width, s.Height)
}

func (s Spec) InkIndex(ink Ink) (uint8, bool) {
	for i, c := range s.Palette {
		if c.Ink == ink {
			return uint8(i), true
		}
	}
	return 0, false
}

func (s Spec) SupportsSpeed(speed Speed) bool {
	for _, v := range s.Speeds {
		if v == speed {
			return true
		}
	}
	return false
}

func (s Spec) NominalPalette() color.Palette {
	p := make(color.Palette, len(s.Palette))
	for i, c := range s.Palette {
		p[i] = c.Nominal
	}
	return p
}

func (s Spec) BlendedPalette(saturation float64) color.Palette {
	p := make(color.Palette, len(s.Palette))
	for i, c := range s.Palette {
		p[i] = color.RGBA{
			R: blend(c.Measured.R, c.Nominal.R, saturation),
			G: blend(c.Measured.G, c.Nominal.G, saturation),
			B: blend(c.Measured.B, c.Nominal.B, saturation),
			A: 0xFF,
		}
	}
	return p
}

func blend(measured, nominal uint8, saturation float64) uint8 {
	return uint8(float64(float64(measured)*saturation) + float64(float64(nominal)*(1-saturation)))
}
