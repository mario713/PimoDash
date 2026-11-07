package imaging

import (
	"fmt"
	"image"

	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/inky"
)

func (o Orientation) Validate() error {
	switch o.Rotation {
	case 0, 90, 180, 270:
		return nil
	}
	return fmt.Errorf("%w: rotation %d is not one of 0, 90, 180, 270", errs.ErrInvalidArgument, o.Rotation)
}

func (o Orientation) swapsAxes() bool {
	return o.Rotation == 90 || o.Rotation == 270
}

func CanvasSize(spec inky.Spec, o Orientation) image.Point {
	if o.swapsAxes() {
		return image.Pt(spec.Height, spec.Width)
	}
	return image.Pt(spec.Width, spec.Height)
}

func nativePoint(p, canvas image.Point, o Orientation) image.Point {
	if o.FlipHorizontal {
		p.X = canvas.X - 1 - p.X
	}
	if o.FlipVertical {
		p.Y = canvas.Y - 1 - p.Y
	}
	switch o.Rotation {
	case 90:
		return image.Pt(p.Y, canvas.X-1-p.X)
	case 180:
		return image.Pt(canvas.X-1-p.X, canvas.Y-1-p.Y)
	case 270:
		return image.Pt(canvas.Y-1-p.Y, p.X)
	}
	return p
}

func ToNative(frame *image.Paletted, o Orientation) *image.Paletted {
	canvas := frame.Rect.Size()
	size := canvas
	if o.swapsAxes() {
		size = image.Pt(canvas.Y, canvas.X)
	}
	native := image.NewPaletted(image.Rectangle{Max: size}, append(frame.Palette[:0:0], frame.Palette...))
	for y := range canvas.Y {
		row := frame.Pix[y*frame.Stride : y*frame.Stride+canvas.X]
		for x, index := range row {
			p := nativePoint(image.Pt(x, y), canvas, o)
			native.Pix[p.Y*native.Stride+p.X] = index
		}
	}
	return native
}

func NativeRegion(region image.Rectangle, canvas image.Point, o Orientation) image.Rectangle {
	if region.Empty() {
		return image.Rectangle{}
	}
	first := nativePoint(region.Min, canvas, o)
	last := nativePoint(region.Max.Sub(image.Pt(1, 1)), canvas, o)
	covered := image.Rectangle{Min: first, Max: last}.Canon()
	covered.Max = covered.Max.Add(image.Pt(1, 1))
	return covered
}
