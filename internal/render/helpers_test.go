package render

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
)

var (
	black  = color.RGBA{A: 0xFF}
	white  = color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	red    = color.RGBA{R: 0xFF, A: 0xFF}
	blue   = color.RGBA{B: 0xFF, A: 0xFF}
	yellow = color.RGBA{R: 0xFF, G: 0xFF, A: 0xFF}
)

func paint(c color.RGBA) Paint {
	return Paint{RGB: c}
}

func fill(c color.RGBA) *Paint {
	return &Paint{RGB: c}
}

func stroke(c color.RGBA, width float64) *Stroke {
	return &Stroke{Paint: Paint{RGB: c}, Width: width}
}

var (
	errUnresolvable  = errors.New("unresolvable reference")
	unresolvable     = Paint{Ink: 0xEE}
	unresolvableFont = FontRef{AssetID: "missing-font"}
)

type resolver struct {
	inks      map[inky.Ink]color.RGBA
	fonts     map[string]*Font
	images    map[string]imaging.Source
	paints    []Paint
	fontRefs  []FontRef
	imageRefs []ImageRef
}

func (r *resolver) Color(p Paint) (color.RGBA, error) {
	r.paints = append(r.paints, p)
	if p == unresolvable {
		return color.RGBA{}, errUnresolvable
	}
	if c, ok := r.inks[p.Ink]; ok {
		return c, nil
	}
	return p.RGB, nil
}

func (r *resolver) Font(ref FontRef) (*Font, error) {
	r.fontRefs = append(r.fontRefs, ref)
	if ref.AssetID == "" {
		return Builtin(ref.Builtin)
	}
	if f, ok := r.fonts[ref.AssetID]; ok {
		return f, nil
	}
	return nil, errUnresolvable
}

func (r *resolver) Image(ref ImageRef) (imaging.Source, error) {
	r.imageRefs = append(r.imageRefs, ref)
	if src, ok := r.images[ref.AssetID]; ok {
		return src, nil
	}
	return nil, errUnresolvable
}

func source(t *testing.T, img image.Image) imaging.Source {
	t.Helper()
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, img))
	src, err := imaging.Load(encoded.Bytes(), imaging.Limits{MaxPixels: 1 << 20})
	require.NoError(t, err)
	return src
}

func tile(t *testing.T) imaging.Source {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			img.SetNRGBA(x, y, [...]color.NRGBA{color.NRGBA(red), color.NRGBA(blue), color.NRGBA(yellow), {}}[y/2*2+x/2])
		}
	}
	return source(t, img)
}

func render(t *testing.T, size image.Point, antialias bool, ops ...Op) *image.RGBA {
	t.Helper()
	c := NewCanvas(size)
	require.NoError(t, c.Draw(context.Background(), ops, antialias, &resolver{}))
	return c.Snapshot()
}

func picture(img *image.RGBA, legend map[color.RGBA]byte) []string {
	rows := make([]string, 0, img.Rect.Dy())
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		var row strings.Builder
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			symbol, known := legend[img.RGBAAt(x, y)]
			if !known {
				symbol = '?'
			}
			row.WriteByte(symbol)
		}
		rows = append(rows, row.String())
	}
	return rows
}

func mono(img *image.RGBA) []string {
	return picture(img, map[color.RGBA]byte{white: '.', black: '#'})
}

func inkBounds(img *image.RGBA) image.Rectangle {
	bounds := image.Rectangle{}
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if img.RGBAAt(x, y) != white {
				bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return bounds
}

func colours(img *image.RGBA) map[color.RGBA]int {
	counts := map[color.RGBA]int{}
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			counts[img.RGBAAt(x, y)]++
		}
	}
	return counts
}

func requireSolid(t *testing.T, img *image.RGBA, area image.Rectangle, want color.RGBA) {
	t.Helper()
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			require.Equalf(t, want, img.RGBAAt(x, y), "pixel (%d,%d)", x, y)
		}
	}
}

func requireSameImage(t *testing.T, want, got *image.RGBA, format string, args ...any) {
	t.Helper()
	context := fmt.Sprintf(format, args...)
	require.Equal(t, want.Rect, got.Rect, context)
	for y := want.Rect.Min.Y; y < want.Rect.Max.Y; y++ {
		for x := want.Rect.Min.X; x < want.Rect.Max.X; x++ {
			require.Equalf(t, want.RGBAAt(x, y), got.RGBAAt(x, y), "%s: pixel (%d,%d)", context, x, y)
		}
	}
}
