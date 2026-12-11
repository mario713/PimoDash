package imaging

import (
	"fmt"
	"image"
	"image/color"

	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/inky"
)

type diffusion struct {
	dx, dy int
	weight float32
}

var (
	floydSteinberg = []diffusion{{1, 0, 7.0 / 16}, {-1, 1, 3.0 / 16}, {0, 1, 5.0 / 16}, {1, 1, 1.0 / 16}}
	atkinson       = []diffusion{{1, 0, 1.0 / 8}, {2, 0, 1.0 / 8}, {-1, 1, 1.0 / 8}, {0, 1, 1.0 / 8}, {1, 1, 1.0 / 8}, {0, 2, 1.0 / 8}}
)

const (
	bayerSize   = 8
	bayerSpread = 128
	carriedRows = 3
)

var bayerThresholds = bayerMatrix(bayerSize)

func bayerMatrix(size int) [][]float32 {
	ranks := [][]int{{0}}
	for n := 1; n < size; n *= 2 {
		next := make([][]int, 2*n)
		for y := range next {
			next[y] = make([]int, 2*n)
			for x := range next[y] {
				next[y][x] = 4*ranks[y%n][x%n] + [2][2]int{{0, 2}, {3, 1}}[y/n][x/n]
			}
		}
		ranks = next
	}
	thresholds := make([][]float32, size)
	for y := range thresholds {
		thresholds[y] = make([]float32, size)
		for x := range thresholds[y] {
			thresholds[y][x] = (float32(ranks[y][x])+0.5)/float32(size*size) - 0.5
		}
	}
	return thresholds
}

func clampLevel(v float32) float32 {
	return min(max(v, 0), 255)
}

func nearestInk(palette [][3]float32, value [3]float32) uint8 {
	best, bestDistance := 0, float32(-1)
	for i, ink := range palette {
		var distance float32
		for c := range 3 {
			d := value[c] - ink[c]
			distance += d * d
		}
		if bestDistance < 0 || distance < bestDistance {
			best, bestDistance = i, distance
		}
	}
	return uint8(best)
}

func matchingPalette(spec inky.Spec, saturation float64) [][3]float32 {
	blended := spec.BlendedPalette(saturation)
	palette := make([][3]float32, len(blended))
	for i, c := range blended {
		ink := color.RGBAModel.Convert(c).(color.RGBA)
		palette[i] = [3]float32{float32(ink.R), float32(ink.G), float32(ink.B)}
	}
	return palette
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
	var kernel []diffusion
	switch opts.Dither {
	case DitherFloydSteinberg:
		kernel = floydSteinberg
	case DitherAtkinson:
		kernel = atkinson
	case DitherBayer, DitherNone:
	default:
		return nil, fmt.Errorf("%w: unknown dither method %d", errs.ErrInvalidArgument, opts.Dither)
	}
	if len(spec.Palette) == 0 {
		return nil, fmt.Errorf("imaging: panel %s has no inks", spec.Model)
	}
	palette := matchingPalette(spec, opts.Saturation)
	nominal := make([]color.RGBA, len(spec.Palette))
	for i, c := range spec.Palette {
		nominal[i] = c.Nominal
	}
	inkOf := indexByColor(nominal)

	size := src.Rect.Size()
	frame := image.NewPaletted(image.Rectangle{Max: size}, spec.NominalPalette())
	var carried [carriedRows][]float32
	for i := range carried {
		carried[i] = make([]float32, size.X*3)
	}
	for y := range size.Y {
		row := carried[y%carriedRows]
		for x := range size.X {
			at := y*src.Stride + x*4
			pixel := color.RGBA{R: src.Pix[at], G: src.Pix[at+1], B: src.Pix[at+2], A: src.Pix[at+3]}
			if ink, exact := inkOf[pixel]; exact {
				frame.Pix[y*frame.Stride+x] = ink
				continue
			}
			var value, probe [3]float32
			for c := range 3 {
				value[c] = clampLevel(float32(src.Pix[at+c]) + row[x*3+c])
				probe[c] = value[c]
			}
			if opts.Dither == DitherBayer {
				offset := bayerThresholds[y%bayerSize][x%bayerSize] * bayerSpread
				for c := range 3 {
					probe[c] = clampLevel(value[c] + offset)
				}
			}
			ink := nearestInk(palette, probe)
			frame.Pix[y*frame.Stride+x] = ink
			for _, d := range kernel {
				nx, ny := x+d.dx, y+d.dy
				if nx < 0 || nx >= size.X || ny >= size.Y {
					continue
				}
				target := carried[ny%carriedRows]
				for c := range 3 {
					target[nx*3+c] += (value[c] - palette[ink][c]) * d.weight
				}
			}
		}
		clear(row)
	}
	return frame, nil
}
