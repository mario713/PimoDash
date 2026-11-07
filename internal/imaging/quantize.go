package imaging

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"github.com/makeworld-the-better-one/dither/v2"

	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/inky"
)

const (
	bayerSize     = 8
	bayerStrength = 0.5
)

func newDitherer(palette []color.RGBA, method Dither) (*dither.Ditherer, error) {
	colors := make([]color.Color, len(palette))
	for i, c := range palette {
		colors[i] = c
	}
	ditherer := dither.NewDitherer(colors)
	switch method {
	case DitherFloydSteinberg:
		ditherer.Matrix = dither.FloydSteinberg
	case DitherAtkinson:
		ditherer.Matrix = dither.Atkinson
	case DitherBayer:
		ditherer.Mapper = dither.Bayer(bayerSize, bayerSize, bayerStrength)
	case DitherNone:
		ditherer.Mapper = func(_, _ int, r, g, b uint16) (uint16, uint16, uint16) {
			return r, g, b
		}
	default:
		return nil, fmt.Errorf("%w: unknown dither method %d", errs.ErrInvalidArgument, method)
	}
	return ditherer, nil
}

func stretchLevel(value, black, white uint8) uint8 {
	level := (float64(value) - float64(black)) / (float64(white) - float64(black))
	return uint8(math.Round(255 * min(max(level, 0), 1)))
}

func matchingPalette(spec inky.Spec, saturation float64) ([]color.RGBA, error) {
	blackIndex, hasBlack := spec.InkIndex(inky.InkBlack)
	whiteIndex, hasWhite := spec.InkIndex(inky.InkWhite)
	if !hasBlack || !hasWhite {
		return nil, fmt.Errorf("imaging: panel %s has no black and white ink to anchor its tonal range", spec.Model)
	}
	blended := spec.BlendedPalette(saturation)
	black := color.RGBAModel.Convert(blended[blackIndex]).(color.RGBA)
	white := color.RGBAModel.Convert(blended[whiteIndex]).(color.RGBA)
	palette := make([]color.RGBA, len(blended))
	for i, c := range blended {
		ink := color.RGBAModel.Convert(c).(color.RGBA)
		palette[i] = color.RGBA{
			R: stretchLevel(ink.R, black.R, white.R),
			G: stretchLevel(ink.G, black.G, white.G),
			B: stretchLevel(ink.B, black.B, white.B),
			A: 0xFF,
		}
	}
	return palette, nil
}

func indexByColor(colors []color.RGBA) map[color.RGBA]uint8 {
	index := make(map[color.RGBA]uint8, len(colors))
	for i, c := range colors {
		if _, taken := index[c]; !taken {
			index[c] = uint8(i)
		}
	}
	return index
}

func Quantize(src *image.RGBA, spec inky.Spec, opts QuantizeOptions) (*image.Paletted, error) {
	if !(opts.Saturation >= 0 && opts.Saturation <= 1) {
		return nil, fmt.Errorf("%w: saturation %v is outside 0 to 1", errs.ErrInvalidArgument, opts.Saturation)
	}
	palette, err := matchingPalette(spec, opts.Saturation)
	if err != nil {
		return nil, err
	}
	ditherer, err := newDitherer(palette, opts.Dither)
	if err != nil {
		return nil, err
	}
	nominal := make([]color.RGBA, len(spec.Palette))
	for i, c := range spec.Palette {
		nominal[i] = c.Nominal
	}
	inkOf := indexByColor(nominal)
	matchOf := indexByColor(palette)

	size := src.Rect.Size()
	work := image.NewRGBA(image.Rectangle{Max: size})
	for y := range size.Y {
		from := src.Pix[y*src.Stride : y*src.Stride+size.X*4]
		to := work.Pix[y*work.Stride : y*work.Stride+size.X*4]
		for at := 0; at < len(from); at += 4 {
			pixel := color.RGBA{R: from[at], G: from[at+1], B: from[at+2], A: from[at+3]}
			if ink, exact := inkOf[pixel]; exact {
				pixel = palette[ink]
			}
			to[at], to[at+1], to[at+2], to[at+3] = pixel.R, pixel.G, pixel.B, 0xFF
		}
	}
	ditherer.Dither(work)

	frame := image.NewPaletted(image.Rectangle{Max: size}, spec.NominalPalette())
	for y := range size.Y {
		from := src.Pix[y*src.Stride : y*src.Stride+size.X*4]
		matched := work.Pix[y*work.Stride : y*work.Stride+size.X*4]
		to := frame.Pix[y*frame.Stride : y*frame.Stride+size.X]
		for x := range to {
			at := x * 4
			if ink, exact := inkOf[color.RGBA{R: from[at], G: from[at+1], B: from[at+2], A: from[at+3]}]; exact {
				to[x] = ink
				continue
			}
			to[x] = matchOf[color.RGBA{R: matched[at], G: matched[at+1], B: matched[at+2], A: 0xFF}]
		}
	}
	return frame, nil
}
