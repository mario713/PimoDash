package imaging

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/errs"
)

var untouched = color.RGBA{R: 7, G: 7, B: 7, A: 0xFF}

type gridSource struct {
	size     image.Point
	rendered []image.Point
	fail     error
	holes    bool
}

func (s *gridSource) MediaType() string {
	return "image/png"
}

func (s *gridSource) Size() image.Point {
	return s.size
}

func (s *gridSource) Render(size image.Point) (image.Image, error) {
	s.rendered = append(s.rendered, size)
	if s.fail != nil {
		return nil, s.fail
	}
	img := image.NewRGBA(image.Rectangle{Max: size})
	for y := range size.Y {
		for x := range size.X {
			if s.holes && (x+y)%2 == 1 {
				continue
			}
			img.SetRGBA(x, y, gridColor(x, y))
		}
	}
	return img, nil
}

func gridColor(x, y int) color.RGBA {
	return color.RGBA{R: uint8(x), G: uint8(y), B: 200, A: 0xFF}
}

func backdrop(width, height int) *image.RGBA {
	return solidImage(width, height, untouched)
}

func requirePlaced(t *testing.T, dst *image.RGBA, origin image.Point, size image.Point, visible image.Rectangle) {
	t.Helper()
	placed := image.Rectangle{Min: origin, Max: origin.Add(size)}.Intersect(visible)
	for y := dst.Rect.Min.Y; y < dst.Rect.Max.Y; y++ {
		for x := dst.Rect.Min.X; x < dst.Rect.Max.X; x++ {
			want := untouched
			if image.Pt(x, y).In(placed) {
				want = gridColor(x-origin.X, y-origin.Y)
			}
			require.Equal(t, want, dst.RGBAAt(x, y), "pixel (%d,%d)", x, y)
		}
	}
}

func TestPlaceFitGeometry(t *testing.T) {
	cases := []struct {
		name    string
		natural image.Point
		dest    image.Rectangle
		fit     Fit
		size    image.Point
		origin  image.Point
	}{
		{"contain landscape in square", image.Pt(40, 20), image.Rect(10, 10, 50, 50), FitContain, image.Pt(40, 20), image.Pt(10, 20)},
		{"contain portrait in square", image.Pt(20, 40), image.Rect(10, 10, 50, 50), FitContain, image.Pt(20, 40), image.Pt(20, 10)},
		{"contain scales up", image.Pt(4, 2), image.Rect(10, 10, 50, 50), FitContain, image.Pt(40, 20), image.Pt(10, 20)},
		{"contain scales down", image.Pt(200, 100), image.Rect(0, 0, 40, 40), FitContain, image.Pt(40, 20), image.Pt(0, 10)},
		{"contain rounds the free dimension", image.Pt(3, 2), image.Rect(0, 0, 10, 10), FitContain, image.Pt(10, 7), image.Pt(0, 1)},
		{"contain never drops below one pixel", image.Pt(250, 1), image.Rect(5, 5, 15, 15), FitContain, image.Pt(10, 1), image.Pt(5, 9)},
		{"contain exact fit", image.Pt(30, 20), image.Rect(2, 3, 32, 23), FitContain, image.Pt(30, 20), image.Pt(2, 3)},
		{"cover crops the sides", image.Pt(40, 20), image.Rect(10, 10, 50, 50), FitCover, image.Pt(80, 40), image.Pt(-10, 10)},
		{"cover crops top and bottom", image.Pt(20, 40), image.Rect(10, 10, 50, 50), FitCover, image.Pt(40, 80), image.Pt(10, -10)},
		{"cover scales down", image.Pt(200, 100), image.Rect(0, 0, 40, 40), FitCover, image.Pt(80, 40), image.Pt(-20, 0)},
		{"cover rounds the cropped dimension", image.Pt(3, 2), image.Rect(0, 0, 10, 10), FitCover, image.Pt(15, 10), image.Pt(-2, 0)},
		{"stretch fills the destination", image.Pt(40, 20), image.Rect(10, 10, 50, 50), FitStretch, image.Pt(40, 40), image.Pt(10, 10)},
		{"stretch ignores aspect ratio", image.Pt(7, 200), image.Rect(3, 4, 60, 9), FitStretch, image.Pt(57, 5), image.Pt(3, 4)},
		{"none centres a small image", image.Pt(10, 6), image.Rect(10, 10, 50, 50), FitNone, image.Pt(10, 6), image.Pt(25, 27)},
		{"none crops a large image around its centre", image.Pt(100, 60), image.Rect(10, 10, 50, 50), FitNone, image.Pt(100, 60), image.Pt(-20, 0)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dst := backdrop(64, 64)
			src := &gridSource{size: tc.natural}
			require.NoError(t, Place(dst, tc.dest, src, tc.fit))
			require.Equal(t, []image.Point{tc.size}, src.rendered)
			requirePlaced(t, dst, tc.origin, tc.size, tc.dest)
		})
	}
}

func TestPlaceClipsToTheTargetImage(t *testing.T) {
	dst := backdrop(32, 32)
	src := &gridSource{size: image.Pt(40, 40)}
	dest := image.Rect(-10, 20, 30, 60)
	require.NoError(t, Place(dst, dest, src, FitStretch))
	requirePlaced(t, dst, image.Pt(-10, 20), image.Pt(40, 40), dest.Intersect(dst.Rect))
}

func TestPlaceHonoursTargetBoundsThatDoNotStartAtTheOrigin(t *testing.T) {
	base := backdrop(64, 64)
	dst := base.SubImage(image.Rect(16, 16, 48, 48)).(*image.RGBA)
	src := &gridSource{size: image.Pt(20, 20)}
	dest := image.Rect(10, 10, 30, 30)
	require.NoError(t, Place(dst, dest, src, FitContain))
	requirePlaced(t, base, image.Pt(10, 10), image.Pt(20, 20), dest.Intersect(dst.Rect))
}

func TestPlaceOutsideTheTargetDoesNotRender(t *testing.T) {
	for _, dest := range []image.Rectangle{
		image.Rect(-50, 0, -10, 20),
		image.Rect(0, 32, 20, 60),
		image.Rect(100, 100, 140, 140),
		image.Rect(32, 0, 64, 32),
	} {
		dst := backdrop(32, 32)
		src := &gridSource{size: image.Pt(10, 10)}
		for _, fit := range []Fit{FitContain, FitCover, FitStretch, FitNone} {
			require.NoError(t, Place(dst, dest, src, fit))
		}
		require.Empty(t, src.rendered)
		requirePlaced(t, dst, image.Point{}, image.Point{}, image.Rectangle{})
	}
}

func TestPlaceRejectsInvalidArguments(t *testing.T) {
	dst := backdrop(32, 32)
	src := &gridSource{size: image.Pt(10, 10)}
	for _, dest := range []image.Rectangle{{}, image.Rect(5, 5, 5, 20), image.Rect(5, 5, 20, 5), {Min: image.Pt(9, 9), Max: image.Pt(3, 3)}} {
		require.ErrorIs(t, Place(dst, dest, src, FitContain), errs.ErrInvalidArgument, "dest %v", dest)
	}
	for _, fit := range []Fit{0, 5, 99} {
		require.ErrorIs(t, Place(dst, image.Rect(0, 0, 10, 10), src, fit), errs.ErrInvalidArgument, "fit %d", fit)
		require.ErrorIs(t, Place(dst, image.Rect(100, 100, 110, 110), src, fit), errs.ErrInvalidArgument, "fit %d", fit)
	}
	require.Empty(t, src.rendered)
	requirePlaced(t, dst, image.Point{}, image.Point{}, image.Rectangle{})
}

func TestPlaceDrawsOverExistingContent(t *testing.T) {
	dst := backdrop(8, 8)
	src := &gridSource{size: image.Pt(8, 8), holes: true}
	require.NoError(t, Place(dst, dst.Rect, src, FitStretch))
	for y := range 8 {
		for x := range 8 {
			want := gridColor(x, y)
			if (x+y)%2 == 1 {
				want = untouched
			}
			require.Equal(t, want, dst.RGBAAt(x, y), "pixel (%d,%d)", x, y)
		}
	}
}

func TestPlaceReturnsRenderErrorsUnchanged(t *testing.T) {
	failure := errors.New("render failed")
	dst := backdrop(8, 8)
	err := Place(dst, dst.Rect, &gridSource{size: image.Pt(4, 4), fail: failure}, FitContain)
	require.ErrorIs(t, err, failure)
	requirePlaced(t, dst, image.Point{}, image.Point{}, image.Rectangle{})
}

func TestPlaceRejectsScaledSizesBeyondThePixelLimit(t *testing.T) {
	src, err := Load(encodePNG(t, solidImage(1, 50, red)), Limits{MaxPixels: 1 << 20})
	require.NoError(t, err)
	dst := backdrop(800, 480)
	require.ErrorIs(t, Place(dst, dst.Rect, src, FitCover), errs.ErrInvalidArgument)
	require.NoError(t, Place(dst, dst.Rect, src, FitContain))

	sliver := &gridSource{size: image.Pt(1, 1<<30)}
	require.ErrorIs(t, Place(dst, dst.Rect, sliver, FitCover), errs.ErrInvalidArgument)
	require.Empty(t, sliver.rendered)
}

func TestPlaceRealSources(t *testing.T) {
	half := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 10"><rect width="20" height="10" fill="#0000ff"/></svg>`
	sources := map[string][]byte{
		"png": encodePNG(t, solidImage(20, 10, blue)),
		"svg": []byte(half),
	}
	for name, data := range sources {
		t.Run(name, func(t *testing.T) {
			src, err := Load(data, testLimits)
			require.NoError(t, err)
			dst := backdrop(60, 60)
			require.NoError(t, Place(dst, image.Rect(10, 10, 50, 50), src, FitContain))
			for y := range 60 {
				for x := range 60 {
					want := untouched
					if image.Pt(x, y).In(image.Rect(10, 20, 50, 40)) {
						want = blue
					}
					require.Equal(t, want, dst.RGBAAt(x, y), "pixel (%d,%d)", x, y)
				}
			}
		})
	}
}

func TestPlaceOntoPalettedImage(t *testing.T) {
	dst := image.NewPaletted(image.Rect(0, 0, 8, 8), color.Palette{black, white, red})
	var target draw.Image = dst
	src, err := Load(encodePNG(t, solidImage(4, 4, red)), testLimits)
	require.NoError(t, err)
	require.NoError(t, Place(target, image.Rect(2, 2, 6, 6), src, FitNone))
	require.Equal(t, uint8(2), dst.ColorIndexAt(3, 3))
	require.Equal(t, uint8(0), dst.ColorIndexAt(0, 0))
}
