package imaging

import (
	"fmt"
	"image"
	"image/color"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/inky"
)

func allOrientations() []Orientation {
	var all []Orientation
	for _, rotation := range []int{0, 90, 180, 270} {
		for _, flipHorizontal := range []bool{false, true} {
			for _, flipVertical := range []bool{false, true} {
				all = append(all, Orientation{Rotation: rotation, FlipHorizontal: flipHorizontal, FlipVertical: flipVertical})
			}
		}
	}
	return all
}

func orientationName(o Orientation) string {
	return fmt.Sprintf("rotation=%d/flipH=%t/flipV=%t", o.Rotation, o.FlipHorizontal, o.FlipVertical)
}

func testPalette() color.Palette {
	palette := make(color.Palette, 16)
	for i := range palette {
		palette[i] = color.RGBA{R: uint8(i * 16), G: uint8(255 - i*16), B: uint8(i), A: 0xFF}
	}
	return palette
}

func numberedFrame(width, height int) *image.Paletted {
	frame := image.NewPaletted(image.Rect(0, 0, width, height), testPalette())
	for i := range frame.Pix {
		frame.Pix[i] = uint8(i)
	}
	return frame
}

func rows(frame *image.Paletted) [][]uint8 {
	out := make([][]uint8, frame.Rect.Dy())
	for y := range out {
		out[y] = frame.Pix[y*frame.Stride : y*frame.Stride+frame.Rect.Dx()]
	}
	return out
}

func flipped(frame *image.Paletted, horizontal, vertical bool) *image.Paletted {
	size := frame.Rect.Size()
	out := image.NewPaletted(frame.Rect, frame.Palette)
	for y := range size.Y {
		for x := range size.X {
			fromX, fromY := x, y
			if horizontal {
				fromX = size.X - 1 - x
			}
			if vertical {
				fromY = size.Y - 1 - y
			}
			out.SetColorIndex(x, y, frame.ColorIndexAt(fromX, fromY))
		}
	}
	return out
}

func TestOrientationValidate(t *testing.T) {
	for _, rotation := range []int{0, 90, 180, 270} {
		require.NoError(t, Orientation{Rotation: rotation, FlipHorizontal: true, FlipVertical: true}.Validate())
	}
	for _, rotation := range []int{-90, 1, 45, 91, 360, 450} {
		require.ErrorIs(t, Orientation{Rotation: rotation}.Validate(), errs.ErrInvalidArgument, "rotation %d", rotation)
	}
}

func TestCanvasSize(t *testing.T) {
	spec, ok := inky.SpecByModel(inky.ModelImpression73Spectra)
	require.True(t, ok)
	for _, o := range allOrientations() {
		want := image.Pt(800, 480)
		if o.Rotation == 90 || o.Rotation == 270 {
			want = image.Pt(480, 800)
		}
		require.Equal(t, want, CanvasSize(spec, o), orientationName(o))
	}
}

func TestToNativeRotations(t *testing.T) {
	landscape := numberedFrame(3, 2)
	portrait := numberedFrame(2, 3)
	cases := []struct {
		name        string
		frame       *image.Paletted
		orientation Orientation
		want        [][]uint8
	}{
		{"identity", landscape, Orientation{}, [][]uint8{{0, 1, 2}, {3, 4, 5}}},
		{"flip horizontal", landscape, Orientation{FlipHorizontal: true}, [][]uint8{{2, 1, 0}, {5, 4, 3}}},
		{"flip vertical", landscape, Orientation{FlipVertical: true}, [][]uint8{{3, 4, 5}, {0, 1, 2}}},
		{"rotate 180", landscape, Orientation{Rotation: 180}, [][]uint8{{5, 4, 3}, {2, 1, 0}}},
		{"rotate 90", portrait, Orientation{Rotation: 90}, [][]uint8{{1, 3, 5}, {0, 2, 4}}},
		{"rotate 270", portrait, Orientation{Rotation: 270}, [][]uint8{{4, 2, 0}, {5, 3, 1}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			native := ToNative(tc.frame, tc.orientation)
			require.Equal(t, image.Rect(0, 0, 3, 2), native.Rect)
			require.Equal(t, 3, native.Stride)
			require.Equal(t, tc.want, rows(native))
		})
	}
}

func TestToNativeAppliesFlipsInCanvasSpaceBeforeRotating(t *testing.T) {
	for _, o := range allOrientations() {
		t.Run(orientationName(o), func(t *testing.T) {
			frame := numberedFrame(3, 2)
			if o.Rotation == 90 || o.Rotation == 270 {
				frame = numberedFrame(2, 3)
			}
			want := ToNative(flipped(frame, o.FlipHorizontal, o.FlipVertical), Orientation{Rotation: o.Rotation})
			require.Equal(t, rows(want), rows(ToNative(frame, o)))
		})
	}
}

func TestToNativeKeepsEveryPixelOnce(t *testing.T) {
	for _, o := range allOrientations() {
		t.Run(orientationName(o), func(t *testing.T) {
			frame := numberedFrame(5, 3)
			native := ToNative(frame, o)
			require.Equal(t, native.Rect.Dx(), native.Stride)
			require.Equal(t, image.Point{}, native.Rect.Min)
			if o.Rotation == 90 || o.Rotation == 270 {
				require.Equal(t, image.Pt(3, 5), native.Rect.Size())
			} else {
				require.Equal(t, image.Pt(5, 3), native.Rect.Size())
			}
			require.ElementsMatch(t, frame.Pix, native.Pix)
		})
	}
}

func TestToNativeReturnsIndependentCopy(t *testing.T) {
	frame := numberedFrame(4, 3)
	native := ToNative(frame, Orientation{})
	require.Equal(t, frame.Rect, native.Rect)
	require.Equal(t, frame.Stride, native.Stride)
	require.Equal(t, frame.Pix, native.Pix)
	require.Equal(t, frame.Palette, native.Palette)

	native.Pix[0] = 9
	native.Palette[0] = color.RGBA{R: 1, G: 2, B: 3, A: 0xFF}
	require.Equal(t, uint8(0), frame.Pix[0])
	require.Equal(t, testPalette()[0], frame.Palette[0])
}

func TestToNativeAcceptsFrameWithOffsetBounds(t *testing.T) {
	base := numberedFrame(6, 4)
	sub := base.SubImage(image.Rect(2, 1, 5, 3)).(*image.Paletted)
	native := ToNative(sub, Orientation{Rotation: 180})
	require.Equal(t, image.Rect(0, 0, 3, 2), native.Rect)
	require.Equal(t, [][]uint8{{16, 15, 14}, {10, 9, 8}}, rows(native))
}

func TestNativeRegionCoversTheSamePixelsAsToNative(t *testing.T) {
	regions := []image.Rectangle{
		image.Rect(0, 0, 7, 5),
		image.Rect(0, 0, 1, 1),
		image.Rect(6, 4, 7, 5),
		image.Rect(2, 1, 5, 3),
		image.Rect(0, 3, 7, 5),
		image.Rect(4, 0, 7, 2),
	}
	for _, o := range allOrientations() {
		for _, region := range regions {
			t.Run(fmt.Sprintf("%s/%v", orientationName(o), region), func(t *testing.T) {
				canvas := image.Pt(7, 5)
				frame := image.NewPaletted(image.Rectangle{Max: canvas}, testPalette())
				for y := region.Min.Y; y < region.Max.Y; y++ {
					for x := region.Min.X; x < region.Max.X; x++ {
						frame.SetColorIndex(x, y, 1)
					}
				}
				native := ToNative(frame, o)
				mapped := NativeRegion(region, canvas, o)
				require.True(t, mapped.In(native.Rect))
				require.Equal(t, region.Dx()*region.Dy(), mapped.Dx()*mapped.Dy())
				for y := range native.Rect.Dy() {
					for x := range native.Rect.Dx() {
						inside := image.Pt(x, y).In(mapped)
						require.Equal(t, inside, native.ColorIndexAt(x, y) == 1, "native pixel (%d,%d)", x, y)
					}
				}
			})
		}
	}
}

func TestNativeRegionOfEmptyRegionIsEmpty(t *testing.T) {
	for _, o := range allOrientations() {
		require.True(t, NativeRegion(image.Rectangle{}, image.Pt(7, 5), o).Empty(), orientationName(o))
		require.True(t, NativeRegion(image.Rect(3, 3, 3, 4), image.Pt(7, 5), o).Empty(), orientationName(o))
	}
}
