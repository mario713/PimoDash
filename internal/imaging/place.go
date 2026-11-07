package imaging

import (
	"fmt"
	"image"
	"image/draw"
	"math"

	"github.com/mario713/pimodash/internal/errs"
)

func Place(dst draw.Image, dest image.Rectangle, src Source, fit Fit) error {
	if dest.Empty() {
		return fmt.Errorf("%w: destination %v is empty", errs.ErrInvalidArgument, dest)
	}
	size, err := fittedSize(src.Size(), dest.Size(), fit)
	if err != nil {
		return err
	}
	origin := dest.Min.Add(dest.Size().Sub(size).Div(2))
	visible := image.Rectangle{Min: origin, Max: origin.Add(size)}.Intersect(dest).Intersect(dst.Bounds())
	if visible.Empty() {
		return nil
	}
	img, err := src.Render(size)
	if err != nil {
		return err
	}
	draw.Draw(dst, visible, img, img.Bounds().Min.Add(visible.Min.Sub(origin)), draw.Over)
	return nil
}

func fittedSize(natural, box image.Point, fit Fit) (image.Point, error) {
	horizontal := float64(box.X) / float64(natural.X)
	vertical := float64(box.Y) / float64(natural.Y)
	var scale float64
	switch fit {
	case FitContain:
		scale = math.Min(horizontal, vertical)
	case FitCover:
		scale = math.Max(horizontal, vertical)
	case FitStretch:
		return box, nil
	case FitNone:
		return natural, nil
	default:
		return image.Point{}, fmt.Errorf("%w: unknown fit %d", errs.ErrInvalidArgument, fit)
	}
	width := math.Max(1, math.Round(float64(natural.X)*scale))
	height := math.Max(1, math.Round(float64(natural.Y)*scale))
	if !(width <= math.MaxInt32 && height <= math.MaxInt32) {
		return image.Point{}, fmt.Errorf("%w: a %dx%d image scaled to fit %dx%d is too large", errs.ErrInvalidArgument, natural.X, natural.Y, box.X, box.Y)
	}
	return image.Pt(int(width), int(height)), nil
}
