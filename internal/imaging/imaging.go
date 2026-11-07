package imaging

import "image"

type Fit uint8

const (
	FitContain Fit = iota + 1
	FitCover
	FitStretch
	FitNone
)

type Dither uint8

const (
	DitherFloydSteinberg Dither = iota + 1
	DitherAtkinson
	DitherBayer
	DitherNone
)

type Orientation struct {
	Rotation       int
	FlipHorizontal bool
	FlipVertical   bool
}

type Limits struct {
	MaxPixels int
}

type Source interface {
	MediaType() string
	Size() image.Point
	Render(size image.Point) (image.Image, error)
}

type QuantizeOptions struct {
	Dither     Dither
	Saturation float64
}
