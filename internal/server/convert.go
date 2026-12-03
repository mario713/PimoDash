package server

import (
	"image"
	"image/color"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
	"github.com/mario713/pimodash/internal/display"
	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/render"
)

func optional[M, T any](message *M, convert func(*M) T) *T {
	if message == nil {
		return nil
	}
	value := convert(message)
	return &value
}

func paintFromProto(p *pimodashv1.Paint) render.Paint {
	if rgb := p.GetRgb(); rgb != nil {
		return render.Paint{RGB: color.RGBA{
			R: uint8(rgb.GetRed()),
			G: uint8(rgb.GetGreen()),
			B: uint8(rgb.GetBlue()),
			A: 0xFF,
		}}
	}
	return render.Paint{Ink: inky.Ink(p.GetInk())}
}

func paintOrWhite(p *pimodashv1.Paint) render.Paint {
	if p == nil {
		return render.Paint{Ink: inky.InkWhite}
	}
	return paintFromProto(p)
}

func strokeFromProto(s *pimodashv1.Stroke) render.Stroke {
	return render.Stroke{
		Paint: paintFromProto(s.GetPaint()),
		Width: float64(s.GetWidth()),
	}
}

func rectFromProto(r *pimodashv1.Rect) image.Rectangle {
	x, y := int(r.GetX()), int(r.GetY())
	return image.Rect(x, y, x+int(r.GetWidth()), y+int(r.GetHeight()))
}

func pointFromProto(p *pimodashv1.Point) image.Point {
	return image.Pt(int(p.GetX()), int(p.GetY()))
}

func pointsFromProto(points []*pimodashv1.Point) []image.Point {
	converted := make([]image.Point, len(points))
	for i, p := range points {
		converted[i] = pointFromProto(p)
	}
	return converted
}

func renderOptionsFromProto(r *pimodashv1.RenderOptions) display.RenderOptions {
	options := display.RenderOptions{Dither: imaging.Dither(r.GetDither())}
	if r != nil && r.Saturation != nil {
		saturation := float64(*r.Saturation)
		options.Saturation = &saturation
	}
	return options
}

func rgbToProto(c color.RGBA) *pimodashv1.Rgb {
	return &pimodashv1.Rgb{Red: uint32(c.R), Green: uint32(c.G), Blue: uint32(c.B)}
}

func timestampToProto(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}
