package render

import (
	"image"
	"image/color"
	"math"

	"github.com/fogleman/gg"
)

const (
	thinnestCrispStroke = 1
	outlinePen          = 1
	rasterGuard         = 1
	clipMargin          = 1024
)

func gridOffset(strokeWidth float64) float64 {
	if math.Mod(math.Round(max(strokeWidth, 1)), 2) == 1 {
		return 0.5
	}
	return 0
}

func reach(strokeWidth float64) int {
	return int(strokeWidth/2) + 2
}

func clipWindow(visible image.Rectangle, strokeWidth float64) window {
	return windowAround(visible, reach(strokeWidth)+clipMargin)
}

func (p *painter) strokeWidth(stroke Stroke) float64 {
	if p.antialias {
		return stroke.Width
	}
	return max(stroke.Width, thinnestCrispStroke)
}

func rasterize(area image.Rectangle, trace func(dc *gg.Context)) *image.RGBA {
	guarded := image.NewRGBA(image.Rect(0, 0, area.Dx()+rasterGuard, area.Dy()+rasterGuard))
	dc := gg.NewContextForRGBA(guarded)
	dc.Translate(float64(rasterGuard-area.Min.X), float64(rasterGuard-area.Min.Y))
	dc.SetColor(color.Opaque)
	trace(dc)
	return &image.RGBA{Pix: guarded.Pix[guarded.PixOffset(rasterGuard, rasterGuard):], Stride: guarded.Stride, Rect: area}
}

func (p *painter) cover(area image.Rectangle, c color.RGBA, trace func(dc *gg.Context, visible image.Rectangle)) {
	visible := area.Intersect(p.target.Rect)
	if visible.Empty() {
		return
	}
	p.apply(rasterize(visible, func(dc *gg.Context) { trace(dc, visible) }), c)
}

func foldSpan(lo, hi, start, end int) (int, int) {
	half := start + (end-start+1)/2
	mirroredLo, mirroredHi := start+end-hi, start+end-lo
	switch {
	case hi <= half:
		return lo, hi
	case mirroredHi <= half:
		return mirroredLo, mirroredHi
	}
	return min(lo, mirroredLo), half
}

func (p *painter) coverSymmetric(area image.Rectangle, c color.RGBA, trace func(dc *gg.Context)) {
	visible := area.Intersect(p.target.Rect)
	if visible.Empty() {
		return
	}
	var folded image.Rectangle
	folded.Min.X, folded.Max.X = foldSpan(visible.Min.X, visible.Max.X, area.Min.X, area.Max.X)
	folded.Min.Y, folded.Max.Y = foldSpan(visible.Min.Y, visible.Max.Y, area.Min.Y, area.Max.Y)
	quadrant := rasterize(folded, trace)
	last := area.Min.Add(area.Max).Sub(image.Pt(1, 1))
	coverage := image.NewRGBA(visible)
	for y := visible.Min.Y; y < visible.Max.Y; y++ {
		for x := visible.Min.X; x < visible.Max.X; x++ {
			coverage.SetRGBA(x, y, quadrant.RGBAAt(min(x, last.X-x), min(y, last.Y-y)))
		}
	}
	p.apply(coverage, c)
}

func (p *painter) paints(fill *Paint, stroke *Stroke) (fillColor, strokeColor color.RGBA, err error) {
	if fill != nil {
		if fillColor, err = p.resolver.Color(*fill); err != nil {
			return color.RGBA{}, color.RGBA{}, err
		}
	}
	if stroke != nil {
		if strokeColor, err = p.resolver.Color(stroke.Paint); err != nil {
			return color.RGBA{}, color.RGBA{}, err
		}
	}
	return fillColor, strokeColor, nil
}

type box struct {
	x, y, width, height float64
}

func boxOf(bounds image.Rectangle) box {
	return box{x: float64(bounds.Min.X), y: float64(bounds.Min.Y), width: float64(bounds.Dx()), height: float64(bounds.Dy())}
}

func (b box) grow(by float64) box {
	return box{x: b.x - by, y: b.y - by, width: b.width + 2*by, height: b.height + 2*by}
}

func (b box) empty() bool {
	return b.width <= 0 || b.height <= 0
}

func (b box) trace(dc *gg.Context, radius float64) {
	radius = min(radius, b.width/2, b.height/2)
	if radius <= 0 {
		dc.DrawRectangle(b.x, b.y, b.width, b.height)
		return
	}
	dc.DrawRoundedRectangle(b.x, b.y, b.width, b.height, radius)
}

func (p *painter) rect(op Rect) error {
	fillColor, strokeColor, err := p.paints(op.Fill, op.Stroke)
	if err != nil {
		return err
	}
	outline := boxOf(op.Bounds)
	radius := min(op.CornerRadius, outline.width/2, outline.height/2)
	if op.Fill != nil {
		p.coverSymmetric(op.Bounds, fillColor, func(dc *gg.Context) {
			outline.trace(dc, radius)
			dc.Fill()
		})
	}
	if op.Stroke != nil {
		width := p.strokeWidth(*op.Stroke)
		outward, inward := width/2-gridOffset(width), width/2+gridOffset(width)
		outer, inner := outline.grow(outward), outline.grow(-inward)
		outerRadius, innerRadius := 0.0, 0.0
		if radius > 0 {
			outerRadius, innerRadius = radius+outward, radius-inward
		}
		p.coverSymmetric(op.Bounds.Inset(-reach(width)), strokeColor, func(dc *gg.Context) {
			dc.SetFillRuleEvenOdd()
			outer.trace(dc, outerRadius)
			if !inner.empty() {
				inner.trace(dc, innerRadius)
			}
			dc.Fill()
		})
	}
	return nil
}

func (p *painter) ellipse(op Ellipse) error {
	fillColor, strokeColor, err := p.paints(op.Fill, op.Stroke)
	if err != nil {
		return err
	}
	outline := boxOf(op.Bounds)
	centerX, centerY := outline.x+outline.width/2, outline.y+outline.height/2
	if op.Fill != nil {
		p.coverSymmetric(op.Bounds, fillColor, func(dc *gg.Context) {
			dc.DrawEllipse(centerX, centerY, outline.width/2, outline.height/2)
			dc.Fill()
		})
	}
	if op.Stroke != nil {
		width := p.strokeWidth(*op.Stroke)
		radiusX, radiusY := outline.width/2-gridOffset(width), outline.height/2-gridOffset(width)
		p.coverSymmetric(op.Bounds.Inset(-reach(width)), strokeColor, func(dc *gg.Context) {
			if radiusX <= width/2 || radiusY <= width/2 {
				dc.DrawEllipse(centerX, centerY, radiusX+width/2, radiusY+width/2)
				dc.Fill()
				return
			}
			dc.DrawEllipse(centerX, centerY, radiusX, radiusY)
			dc.SetLineWidth(width)
			dc.Stroke()
		})
	}
	return nil
}

func hull(points []image.Point) image.Rectangle {
	bounds := image.Rectangle{Min: points[0], Max: points[0].Add(image.Pt(1, 1))}
	for _, point := range points[1:] {
		bounds = bounds.Union(image.Rectangle{Min: point, Max: point.Add(image.Pt(1, 1))})
	}
	return bounds
}

func coincide(points []image.Point) bool {
	for _, point := range points[1:] {
		if point != points[0] {
			return false
		}
	}
	return true
}

func traceVertices(dc *gg.Context, points []vertex, offset float64) {
	dc.NewSubPath()
	for _, point := range points {
		dc.LineTo(point.x+offset, point.y+offset)
	}
}

func strokePoints(dc *gg.Context, points []image.Point, width float64, closed bool, visible image.Rectangle) {
	offset := gridOffset(width)
	if coincide(points) {
		dc.DrawCircle(float64(points[0].X)+offset, float64(points[0].Y)+offset, width/2)
		dc.Fill()
		return
	}
	for _, run := range clipWindow(visible, width).clipPath(vertices(points), closed) {
		traceVertices(dc, run.points, offset)
		if run.closed {
			dc.ClosePath()
		}
	}
	dc.SetLineWidth(width)
	dc.Stroke()
}

func fillPoints(dc *gg.Context, points []image.Point, visible image.Rectangle) {
	ring := clipWindow(visible, outlinePen).clipRing(vertices(points))
	if len(ring) > 0 {
		traceVertices(dc, ring, gridOffset(outlinePen))
		dc.ClosePath()
		dc.Fill()
	}
	strokePoints(dc, points, outlinePen, true, visible)
}

func (p *painter) line(op Line) error {
	strokeColor, err := p.resolver.Color(op.Stroke.Paint)
	if err != nil {
		return err
	}
	width := p.strokeWidth(op.Stroke)
	p.cover(hull(op.Points).Inset(-reach(width)), strokeColor, func(dc *gg.Context, visible image.Rectangle) {
		strokePoints(dc, op.Points, width, false, visible)
	})
	return nil
}

func (p *painter) polygon(op Polygon) error {
	fillColor, strokeColor, err := p.paints(op.Fill, op.Stroke)
	if err != nil {
		return err
	}
	if op.Fill != nil {
		p.cover(hull(op.Points).Inset(-reach(outlinePen)), fillColor, func(dc *gg.Context, visible image.Rectangle) {
			fillPoints(dc, op.Points, visible)
		})
	}
	if op.Stroke != nil {
		width := p.strokeWidth(*op.Stroke)
		p.cover(hull(op.Points).Inset(-reach(width)), strokeColor, func(dc *gg.Context, visible image.Rectangle) {
			strokePoints(dc, op.Points, width, true, visible)
		})
	}
	return nil
}
