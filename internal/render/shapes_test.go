package render

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/fogleman/gg"
	"github.com/stretchr/testify/require"
)

var stage = image.Pt(12, 10)

func TestFilledRectSetsExactlyThePixelsInsideItsBounds(t *testing.T) {
	for _, antialias := range []bool{false, true} {
		img := render(t, stage, antialias, Rect{Bounds: image.Rect(2, 2, 6, 5), Fill: fill(black)})

		require.Equal(t, []string{
			"............",
			"............",
			"..####......",
			"..####......",
			"..####......",
			"............",
			"............",
			"............",
			"............",
			"............",
		}, mono(img))
	}
}

func TestRectStrokeIsCentredOnTheOutline(t *testing.T) {
	tests := []struct {
		name string
		op   Rect
		want []string
	}{
		{"one pixel wide", Rect{Bounds: image.Rect(2, 2, 8, 7), Stroke: stroke(black, 1)}, []string{
			"............",
			"............",
			"..######....",
			"..#....#....",
			"..#....#....",
			"..#....#....",
			"..######....",
			"............",
			"............",
			"............",
		}},
		{"two pixels wide", Rect{Bounds: image.Rect(3, 3, 9, 8), Stroke: stroke(black, 2)}, []string{
			"............",
			"............",
			"..########..",
			"..########..",
			"..##....##..",
			"..##....##..",
			"..##....##..",
			"..########..",
			"..########..",
			"............",
		}},
		{"three pixels wide", Rect{Bounds: image.Rect(3, 3, 10, 9), Stroke: stroke(black, 3)}, []string{
			"............",
			"............",
			"..#########.",
			"..#########.",
			"..#########.",
			"..###...###.",
			"..###...###.",
			"..#########.",
			"..#########.",
			"..#########.",
		}},
		{"wider than the rectangle", Rect{Bounds: image.Rect(4, 4, 6, 6), Stroke: stroke(black, 4)}, []string{
			"............",
			"............",
			"..######....",
			"..######....",
			"..######....",
			"..######....",
			"..######....",
			"..######....",
			"............",
			"............",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, antialias := range []bool{false, true} {
				require.Equal(t, tt.want, mono(render(t, stage, antialias, tt.op)))
			}
		})
	}
}

func TestRectIsFilledBeforeItIsStroked(t *testing.T) {
	img := render(t, image.Pt(6, 5), false, Rect{Bounds: image.Rect(1, 1, 5, 4), Fill: fill(red), Stroke: stroke(black, 1)})

	require.Equal(t, []string{
		"......",
		".####.",
		".#rr#.",
		".####.",
		"......",
	}, picture(img, map[color.RGBA]byte{white: '.', black: '#', red: 'r'}))
}

func TestRoundedRect(t *testing.T) {
	bounds := image.Rect(1, 1, 11, 9)

	require.Equal(t, []string{
		"............",
		"..########..",
		".##########.",
		".##########.",
		".##########.",
		".##########.",
		".##########.",
		".##########.",
		"..########..",
		"............",
	}, mono(render(t, stage, false, Rect{Bounds: bounds, Fill: fill(black), CornerRadius: 3})))

	require.Equal(t, []string{
		"............",
		"..########..",
		".##......##.",
		".#........#.",
		".#........#.",
		".#........#.",
		".#........#.",
		".##......##.",
		"..########..",
		"............",
	}, mono(render(t, stage, false, Rect{Bounds: bounds, Stroke: stroke(black, 1), CornerRadius: 3})))
}

func TestCornerRadiusIsClampedToHalfTheShorterSide(t *testing.T) {
	bounds := image.Rect(1, 2, 11, 8)
	for _, antialias := range []bool{false, true} {
		for _, op := range []Rect{
			{Bounds: bounds, Fill: fill(black)},
			{Bounds: bounds, Stroke: stroke(black, 1)},
			{Bounds: bounds, Fill: fill(red), Stroke: stroke(black, 2)},
		} {
			exact, oversized := op, op
			exact.CornerRadius, oversized.CornerRadius = 3, 500

			require.Equal(t, render(t, stage, antialias, exact), render(t, stage, antialias, oversized))
		}
	}

	require.Equal(t, []string{
		"............",
		"............",
		"..########..",
		".##########.",
		".##########.",
		".##########.",
		".##########.",
		"..########..",
		"............",
		"............",
	}, mono(render(t, stage, false, Rect{Bounds: bounds, Fill: fill(black), CornerRadius: 500})))
}

func TestHorizontalLineSetsExactlyOneRow(t *testing.T) {
	line := Line{Points: []image.Point{{0, 5}, {9, 5}}, Stroke: *stroke(black, 1)}

	require.Equal(t, []string{
		"............",
		"............",
		"............",
		"............",
		"............",
		"##########..",
		"............",
		"............",
		"............",
		"............",
	}, mono(render(t, stage, false, line)))

	smooth := render(t, stage, true, line)
	require.Equal(t, image.Rect(0, 5, 10, 6), inkBounds(smooth))
	requireSolid(t, smooth, image.Rect(1, 5, 9, 6), black)
}

func TestLineGeometry(t *testing.T) {
	tests := []struct {
		name string
		op   Line
		want []string
	}{
		{"vertical", Line{Points: []image.Point{{3, 1}, {3, 8}}, Stroke: *stroke(black, 1)}, []string{
			"............",
			"...#........",
			"...#........",
			"...#........",
			"...#........",
			"...#........",
			"...#........",
			"...#........",
			"...#........",
			"............",
		}},
		{"reversed", Line{Points: []image.Point{{9, 5}, {0, 5}}, Stroke: *stroke(black, 1)}, []string{
			"............",
			"............",
			"............",
			"............",
			"............",
			"##########..",
			"............",
			"............",
			"............",
			"............",
		}},
		{"diagonal", Line{Points: []image.Point{{1, 1}, {8, 8}}, Stroke: *stroke(black, 1)}, []string{
			"............",
			".#..........",
			"..#.........",
			"...#........",
			"....#.......",
			".....#......",
			"......#.....",
			".......#....",
			"........#...",
			"............",
		}},
		{"two pixels wide", Line{Points: []image.Point{{3, 5}, {8, 5}}, Stroke: *stroke(black, 2)}, []string{
			"............",
			"............",
			"............",
			"............",
			"..#######...",
			"..#######...",
			"............",
			"............",
			"............",
			"............",
		}},
		{"three pixels wide", Line{Points: []image.Point{{3, 5}, {8, 5}}, Stroke: *stroke(black, 3)}, []string{
			"............",
			"............",
			"............",
			"............",
			"..########..",
			"..########..",
			"..########..",
			"............",
			"............",
			"............",
		}},
		{"polyline", Line{Points: []image.Point{{1, 8}, {1, 2}, {6, 2}, {6, 6}, {10, 6}}, Stroke: *stroke(black, 1)}, []string{
			"............",
			"............",
			".######.....",
			".#....#.....",
			".#....#.....",
			".#....#.....",
			".#....#####.",
			".#..........",
			".#..........",
			"............",
		}},
		{"repeated points", Line{Points: []image.Point{{2, 3}, {2, 3}, {7, 3}, {7, 3}}, Stroke: *stroke(black, 1)}, []string{
			"............",
			"............",
			"............",
			"..######....",
			"............",
			"............",
			"............",
			"............",
			"............",
			"............",
		}},
		{"single position", Line{Points: []image.Point{{5, 5}, {5, 5}}, Stroke: *stroke(black, 1)}, []string{
			"............",
			"............",
			"............",
			"............",
			"............",
			".....#......",
			"............",
			"............",
			"............",
			"............",
		}},
		{"single position three pixels wide", Line{Points: []image.Point{{5, 5}, {5, 5}}, Stroke: *stroke(black, 3)}, []string{
			"............",
			"............",
			"............",
			"............",
			"....###.....",
			"....###.....",
			"....###.....",
			"............",
			"............",
			"............",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, mono(render(t, stage, false, tt.op)))
		})
	}
}

func TestHairlineStrokesStayVisibleWithoutAntialiasing(t *testing.T) {
	for _, width := range []float64{0.01, 0.25, 0.5, 0.75, 1} {
		require.Equal(t, []string{
			"............",
			"............",
			"..######....",
			"..#....#....",
			"..#....#....",
			"..######....",
			"............",
			"............",
			"......#####.",
			"............",
		}, mono(render(t, stage, false,
			Rect{Bounds: image.Rect(2, 2, 8, 6), Stroke: stroke(black, width)},
			Line{Points: []image.Point{{6, 8}, {10, 8}}, Stroke: *stroke(black, width)},
		)), "width %v", width)
	}
}

func TestEllipseIsInscribedInItsBounds(t *testing.T) {
	bounds := image.Rect(1, 1, 11, 9)

	require.Equal(t, []string{
		"............",
		"....####....",
		"..########..",
		".##########.",
		".##########.",
		".##########.",
		".##########.",
		"..########..",
		"....####....",
		"............",
	}, mono(render(t, stage, false, Ellipse{Bounds: bounds, Fill: fill(black)})))

	require.Equal(t, []string{
		"............",
		"....####....",
		"..##....##..",
		".##......##.",
		".#........#.",
		".#........#.",
		".##......##.",
		"..##....##..",
		"....####....",
		"............",
	}, mono(render(t, stage, false, Ellipse{Bounds: bounds, Stroke: stroke(black, 1)})))

	require.Equal(t, []string{
		"...######...",
		"..########..",
		".###....###.",
		"###......###",
		"##........##",
		"##........##",
		"###......###",
		".###....###.",
		"..########..",
		"...######...",
	}, mono(render(t, stage, false, Ellipse{Bounds: bounds, Stroke: stroke(black, 2)})))

	outlines := []struct {
		op   Ellipse
		want image.Rectangle
	}{
		{Ellipse{Bounds: image.Rect(10, 20, 91, 57), Fill: fill(black)}, image.Rect(10, 20, 91, 57)},
		{Ellipse{Bounds: image.Rect(10, 20, 91, 57), Stroke: stroke(black, 1)}, image.Rect(10, 20, 91, 57)},
		{Ellipse{Bounds: image.Rect(30, 5, 50, 95), Fill: fill(black)}, image.Rect(30, 5, 50, 95)},
		{Ellipse{Bounds: image.Rect(30, 5, 50, 95), Stroke: stroke(black, 2)}, image.Rect(29, 4, 51, 96)},
		{Ellipse{Bounds: image.Rect(30, 5, 50, 95), Stroke: stroke(black, 3)}, image.Rect(29, 4, 51, 96)},
		{Ellipse{Bounds: image.Rect(20, 20, 60, 60), Fill: fill(red), Stroke: stroke(black, 6)}, image.Rect(17, 17, 63, 63)},
	}
	for _, outline := range outlines {
		for _, antialias := range []bool{false, true} {
			require.Equal(t, outline.want, inkBounds(render(t, image.Pt(100, 100), antialias, outline.op)))
		}
	}
}

func TestSmallEllipses(t *testing.T) {
	tests := []struct {
		name string
		op   Ellipse
		want image.Rectangle
	}{
		{"one pixel fill", Ellipse{Bounds: image.Rect(5, 5, 6, 6), Fill: fill(black)}, image.Rect(5, 5, 6, 6)},
		{"one pixel stroke", Ellipse{Bounds: image.Rect(5, 5, 6, 6), Stroke: stroke(black, 1)}, image.Rect(5, 5, 6, 6)},
		{"two pixel fill", Ellipse{Bounds: image.Rect(5, 5, 7, 7), Fill: fill(black)}, image.Rect(5, 5, 7, 7)},
		{"two pixel stroke", Ellipse{Bounds: image.Rect(5, 5, 7, 7), Stroke: stroke(black, 1)}, image.Rect(5, 5, 7, 7)},
		{"thick stroke swallowing the middle", Ellipse{Bounds: image.Rect(4, 4, 8, 6), Stroke: stroke(black, 4)}, image.Rect(2, 2, 10, 8)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, inkBounds(render(t, stage, false, tt.op)))
		})
	}
}

func TestRectsAndEllipsesAreSymmetric(t *testing.T) {
	for width := 1; width <= 36; width++ {
		for _, height := range []int{width, width/2 + 1, width + 7} {
			bounds := image.Rect(4, 4, 4+width, 4+height)
			for _, op := range []Op{
				Ellipse{Bounds: bounds, Fill: fill(black)},
				Ellipse{Bounds: bounds, Stroke: stroke(black, 1)},
				Ellipse{Bounds: bounds, Stroke: stroke(black, 2)},
				Ellipse{Bounds: bounds, Stroke: stroke(black, 3)},
				Rect{Bounds: bounds, Fill: fill(black), CornerRadius: 5},
				Rect{Bounds: bounds, Stroke: stroke(black, 1), CornerRadius: 5},
				Rect{Bounds: bounds, Stroke: stroke(black, 2), CornerRadius: 1000},
				Rect{Bounds: bounds, Stroke: stroke(black, 3)},
			} {
				for _, antialias := range []bool{false, true} {
					img := render(t, image.Pt(width+8, height+8), antialias, op)
					right, bottom := img.Rect.Dx()-1, img.Rect.Dy()-1
					for y := range img.Rect.Dy() {
						for x := range img.Rect.Dx() {
							if img.RGBAAt(x, y) != img.RGBAAt(right-x, y) || img.RGBAAt(x, y) != img.RGBAAt(x, bottom-y) {
								require.Failf(t, "lopsided shape", "%#v antialias=%v at (%d,%d)", op, antialias, x, y)
							}
						}
					}
				}
			}
		}
	}
}

func TestPolygonGeometry(t *testing.T) {
	tests := []struct {
		name string
		op   Polygon
		want []string
	}{
		{"filled rectangle includes its vertices", Polygon{Points: []image.Point{{2, 2}, {6, 2}, {6, 5}, {2, 5}}, Fill: fill(black)}, []string{
			"............",
			"............",
			"..#####.....",
			"..#####.....",
			"..#####.....",
			"..#####.....",
			"............",
			"............",
			"............",
			"............",
		}},
		{"winding direction does not matter", Polygon{Points: []image.Point{{2, 5}, {6, 5}, {6, 2}, {2, 2}}, Fill: fill(black)}, []string{
			"............",
			"............",
			"..#####.....",
			"..#####.....",
			"..#####.....",
			"..#####.....",
			"............",
			"............",
			"............",
			"............",
		}},
		{"filled triangle", Polygon{Points: []image.Point{{1, 1}, {10, 1}, {1, 8}}, Fill: fill(black)}, []string{
			"............",
			".##########.",
			".#########..",
			".########...",
			".######.....",
			".#####......",
			".####.......",
			".###........",
			".#..........",
			"............",
		}},
		{"stroked triangle is closed", Polygon{Points: []image.Point{{1, 1}, {10, 1}, {1, 8}}, Stroke: stroke(black, 1)}, []string{
			"............",
			".##########.",
			".#......##..",
			".#.....##...",
			".#....#.....",
			".#...#......",
			".#.##.......",
			".###........",
			".#..........",
			"............",
		}},
		{"collinear points", Polygon{Points: []image.Point{{2, 5}, {5, 5}, {9, 5}}, Fill: fill(black)}, []string{
			"............",
			"............",
			"............",
			"............",
			"............",
			"..########..",
			"............",
			"............",
			"............",
			"............",
		}},
		{"single position", Polygon{Points: []image.Point{{5, 5}, {5, 5}, {5, 5}}, Fill: fill(black)}, []string{
			"............",
			"............",
			"............",
			"............",
			"............",
			".....#......",
			"............",
			"............",
			"............",
			"............",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, mono(render(t, stage, false, tt.op)))
		})
	}
}

func TestPolygonIsFilledBeforeItIsStroked(t *testing.T) {
	img := render(t, image.Pt(8, 7), false, Polygon{Points: []image.Point{{1, 1}, {6, 1}, {6, 5}, {1, 5}}, Fill: fill(red), Stroke: stroke(black, 1)})

	require.Equal(t, []string{
		"........",
		".######.",
		".#rrrr#.",
		".#rrrr#.",
		".#rrrr#.",
		".######.",
		"........",
	}, picture(img, map[color.RGBA]byte{white: '.', black: '#', red: 'r'}))
}

func TestShapesOutsideTheCanvasAreClippedNotRejected(t *testing.T) {
	tests := []struct {
		name string
		op   Op
		want []string
	}{
		{"rect over the corner", Rect{Bounds: image.Rect(-5, -5, 3, 2), Fill: fill(black)}, []string{
			"###...",
			"###...",
			"......",
			"......",
		}},
		{"rect covering everything", Rect{Bounds: image.Rect(-coordinateLimit, -coordinateLimit, coordinateLimit, coordinateLimit), Fill: fill(black), CornerRadius: 40}, []string{
			"######",
			"######",
			"######",
			"######",
		}},
		{"rect stroke with its outline outside", Rect{Bounds: image.Rect(-10, 1, 20, 3), Stroke: stroke(black, 1)}, []string{
			"......",
			"######",
			"######",
			"......",
		}},
		{"rect beside the canvas", Rect{Bounds: image.Rect(6, 0, 9, 4), Fill: fill(black), Stroke: stroke(black, 1)}, []string{
			"......",
			"......",
			"......",
			"......",
		}},
		{"ellipse covering everything", Ellipse{Bounds: image.Rect(-100, -100, 106, 104), Fill: fill(black)}, []string{
			"######",
			"######",
			"######",
			"######",
		}},
		{"ellipse above the canvas", Ellipse{Bounds: image.Rect(0, -9, 6, -1), Fill: fill(black), Stroke: stroke(black, 1)}, []string{
			"......",
			"......",
			"......",
			"......",
		}},
		{"line crossing the canvas", Line{Points: []image.Point{{-coordinateLimit, 2}, {coordinateLimit, 2}}, Stroke: *stroke(black, 1)}, []string{
			"......",
			"......",
			"######",
			"......",
		}},
		{"line leaving the canvas", Line{Points: []image.Point{{3, -5}, {3, 900}}, Stroke: *stroke(black, 2)}, []string{
			"..##..",
			"..##..",
			"..##..",
			"..##..",
		}},
		{"line below the canvas", Line{Points: []image.Point{{0, 40}, {5, 41}}, Stroke: *stroke(black, 3)}, []string{
			"......",
			"......",
			"......",
			"......",
		}},
		{"polygon over the edge", Polygon{Points: []image.Point{{3, -4}, {30, -4}, {30, 30}, {3, 30}}, Fill: fill(black)}, []string{
			"...###",
			"...###",
			"...###",
			"...###",
		}},
		{"polygon left of the canvas", Polygon{Points: []image.Point{{-9, 0}, {-2, 0}, {-2, 3}}, Fill: fill(black), Stroke: stroke(black, 1)}, []string{
			"......",
			"......",
			"......",
			"......",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, antialias := range []bool{false, true} {
				require.Equal(t, tt.want, mono(render(t, image.Pt(6, 4), antialias, tt.op)))
			}
		})
	}
}

func moved(op Op, by image.Point) Op {
	shifted := func(points []image.Point) []image.Point {
		result := make([]image.Point, len(points))
		for i, point := range points {
			result[i] = point.Add(by)
		}
		return result
	}
	switch op := op.(type) {
	case Rect:
		op.Bounds = op.Bounds.Add(by)
		return op
	case Ellipse:
		op.Bounds = op.Bounds.Add(by)
		return op
	case Line:
		op.Points = shifted(op.Points)
		return op
	case Polygon:
		op.Points = shifted(op.Points)
		return op
	case Text:
		op.Position = op.Position.Add(by)
		return op
	}
	return op
}

func cropped(img *image.RGBA, window image.Rectangle) *image.RGBA {
	crop := image.NewRGBA(image.Rectangle{Max: window.Size()})
	draw.Draw(crop, crop.Rect, img, window.Min, draw.Src)
	return crop
}

func TestClippingMatchesCropping(t *testing.T) {
	window := image.Rect(30, 20, 52, 37)
	zigzag := []image.Point{{10, 50}, {33, 22}, {41, 35}, {55, 18}, {70, 40}}
	ops := map[string]Op{
		"filled rect":     Rect{Bounds: image.Rect(20, 10, 45, 30), Fill: fill(black)},
		"stroked rect":    Rect{Bounds: image.Rect(35, 25, 70, 50), Fill: fill(red), Stroke: stroke(black, 3)},
		"hairline rect":   Rect{Bounds: image.Rect(32, 22, 50, 35), Stroke: stroke(black, 1)},
		"thin line":       Line{Points: zigzag, Stroke: *stroke(black, 1)},
		"filled polygon":  Polygon{Points: zigzag, Fill: fill(black)},
		"stroked polygon": Polygon{Points: zigzag, Fill: fill(yellow), Stroke: stroke(black, 1)},
		"text":            Text{Text: "Clipped text\nsecond line", Position: image.Pt(41, 28), Font: FontRef{Builtin: FontBold}, Size: 14, Paint: paint(black), HAlign: HAlignCenter, VAlign: VAlignMiddle, LineSpacing: 1},
		"large text":      Text{Text: "W", Position: image.Pt(20, 60), Font: FontRef{Builtin: FontRegular}, Size: 70, Paint: paint(blue), HAlign: HAlignLeft, VAlign: VAlignBottom, LineSpacing: 1},
	}
	for name, op := range ops {
		for _, antialias := range []bool{false, true} {
			want := cropped(render(t, image.Pt(80, 60), antialias, op), window)
			require.Greater(t, len(colours(want)), 1, "%s leaves the window blank", name)

			got := render(t, window.Size(), antialias, moved(op, image.Point{}.Sub(window.Min)))

			requireSameImage(t, want, got, "%s antialias=%v", name, antialias)
		}
	}
}

func TestClippingCurvesMatchesCroppingThemClosely(t *testing.T) {
	window := image.Rect(30, 20, 52, 37)
	zigzag := []image.Point{{10, 50}, {33, 22}, {41, 35}, {55, 18}, {70, 40}}
	ops := map[string]Op{
		"thick line":      Line{Points: zigzag, Stroke: *stroke(blue, 6)},
		"thick polygon":   Polygon{Points: zigzag, Fill: fill(yellow), Stroke: stroke(black, 4)},
		"filled ellipse":  Ellipse{Bounds: image.Rect(20, 10, 60, 30), Fill: fill(black)},
		"stroked ellipse": Ellipse{Bounds: image.Rect(25, 15, 75, 45), Fill: fill(yellow), Stroke: stroke(black, 3)},
		"rounded rect":    Rect{Bounds: image.Rect(20, 10, 45, 30), Fill: fill(black), CornerRadius: 8},
		"rounded outline": Rect{Bounds: image.Rect(34, 12, 78, 33), Stroke: stroke(black, 2), CornerRadius: 9},
	}
	for name, op := range ops {
		want := cropped(render(t, image.Pt(80, 60), true, op), window)
		require.Greater(t, len(colours(want)), 1, "%s leaves the window blank", name)

		got := render(t, window.Size(), true, moved(op, image.Point{}.Sub(window.Min)))

		for i := range want.Pix {
			require.InDelta(t, want.Pix[i], got.Pix[i], 24, "%s byte %d", name, i)
		}
	}
}

func TestShapesWithoutAntialiasingUseOnlyThePaintColour(t *testing.T) {
	ops := []Op{
		Ellipse{Bounds: image.Rect(3, 3, 60, 40), Fill: fill(red), Stroke: stroke(blue, 3)},
		Rect{Bounds: image.Rect(30, 20, 90, 70), Fill: fill(yellow), Stroke: stroke(black, 2), CornerRadius: 12},
		Line{Points: []image.Point{{5, 70}, {40, 45}, {95, 78}}, Stroke: *stroke(black, 5)},
		Polygon{Points: []image.Point{{70, 5}, {97, 30}, {60, 33}}, Fill: fill(blue), Stroke: stroke(red, 1)},
	}

	crisp := colours(render(t, image.Pt(100, 80), false, ops...))
	require.Len(t, crisp, 5)
	for _, c := range []color.RGBA{white, black, red, blue, yellow} {
		require.Contains(t, crisp, c)
	}

	smooth := colours(render(t, image.Pt(100, 80), true, ops...))
	require.Greater(t, len(smooth), 5)
	for c := range smooth {
		require.Equal(t, uint8(0xFF), c.A)
	}
}

func TestAntialiasedEdgesBlendWithTheCanvasBeneath(t *testing.T) {
	img := render(t, image.Pt(40, 40), true,
		Fill{Paint: paint(blue)},
		Ellipse{Bounds: image.Rect(4, 4, 36, 36), Fill: fill(red)},
	)

	require.Equal(t, red, img.RGBAAt(20, 20))
	require.Equal(t, blue, img.RGBAAt(0, 0))
	blended := 0
	for c := range colours(img) {
		require.Zero(t, c.G)
		require.Equal(t, uint8(0xFF), c.A)
		require.InDelta(t, 0xFF, int(c.R)+int(c.B), 1)
		if c != red && c != blue {
			blended++
		}
	}
	require.Greater(t, blended, 10)
}

func TestAntialiasedCoverageIsProportional(t *testing.T) {
	img := render(t, image.Pt(5, 3), true, Line{Points: []image.Point{{0, 1}, {4, 1}}, Stroke: *stroke(black, 0.5)})

	for x := 1; x <= 3; x++ {
		covered := img.RGBAAt(x, 1)
		require.InDelta(t, 0x80, int(covered.R), 1)
		require.Equal(t, color.RGBA{R: covered.R, G: covered.R, B: covered.R, A: 0xFF}, covered)
		require.Equal(t, white, img.RGBAAt(x, 0))
		require.Equal(t, white, img.RGBAAt(x, 2))
	}
}

func traceWhole(dc *gg.Context, points []image.Point, width float64, closed bool) {
	dc.NewSubPath()
	for _, point := range points {
		dc.LineTo(float64(point.X)+gridOffset(width), float64(point.Y)+gridOffset(width))
	}
	if closed {
		dc.ClosePath()
	}
}

func requireCoverageWithin(t *testing.T, want, got *image.RGBA, tolerance int, format string, args ...any) {
	t.Helper()
	context := fmt.Sprintf(format, args...)
	require.Equal(t, want.Rect, got.Rect, context)
	levels := map[uint8]bool{}
	for y := want.Rect.Min.Y; y < want.Rect.Max.Y; y++ {
		for x := want.Rect.Min.X; x < want.Rect.Max.X; x++ {
			expected := want.RGBAAt(x, y).A
			levels[expected] = true
			require.InDeltaf(t, expected, got.RGBAAt(x, y).A, float64(tolerance), "%s: pixel (%d,%d)", context, x, y)
		}
	}
	require.True(t, levels[0x00] && levels[0xFF], "%s: the shape does not cross the area", context)
}

func TestShapesReachingFarBeyondTheCanvasAreDrawnAsIfTheyWereWhole(t *testing.T) {
	area := image.Rect(0, 0, 64, 48)
	far := []image.Point{{-30000, -20011}, {32000, 97}, {-503, 31000}, {20, 12}, {40, -29000}}
	for _, width := range []float64{1, 7, 60} {
		for _, closed := range []bool{false, true} {
			want := rasterize(area, func(dc *gg.Context) {
				traceWhole(dc, far, width, closed)
				dc.SetLineWidth(width)
				dc.Stroke()
			})

			got := rasterize(area, func(dc *gg.Context) { strokePoints(dc, far, width, closed, area) })

			requireCoverageWithin(t, want, got, 4, "stroke width=%v closed=%v", width, closed)
		}
	}

	want := rasterize(area, func(dc *gg.Context) {
		traceWhole(dc, far, outlinePen, true)
		dc.Fill()
		traceWhole(dc, far, outlinePen, true)
		dc.SetLineWidth(outlinePen)
		dc.Stroke()
	})

	got := rasterize(area, func(dc *gg.Context) { fillPoints(dc, far, area) })

	requireCoverageWithin(t, want, got, 4, "fill")
}

func TestShapesReachingFarBeyondTheCanvasCostWhatIsVisible(t *testing.T) {
	points := make([]image.Point, 4096)
	for i := range points {
		points[i] = image.Pt(-1<<20, -1<<20+i)
		if i%2 == 1 {
			points[i] = image.Pt(1<<20, 1<<20-i)
		}
	}
	canvas := image.Pt(40, 30)
	visible := image.Rectangle{Max: canvas}
	for _, r := range clipWindow(visible, 1024).clipPath(vertices(points), true) {
		for _, v := range r.points {
			require.True(t, v.x >= -2000 && v.x <= 2000 && v.y >= -2000 && v.y <= 2000, "vertex %v", v)
		}
	}
	for _, v := range clipWindow(visible, outlinePen).clipRing(vertices(points)) {
		require.True(t, v.x >= -2000 && v.x <= 2000 && v.y >= -2000 && v.y <= 2000, "vertex %v", v)
	}

	img := render(t, canvas, false,
		Polygon{Points: points[:128], Fill: fill(blue), Stroke: stroke(red, 64)},
		Line{Points: points[:128], Stroke: *stroke(red, 64)},
	)

	requireSolid(t, img, img.Rect, red)
}
