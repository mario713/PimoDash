package imaging

import (
	"errors"
	"image"

	"github.com/srwiley/rasterx"
	"golang.org/x/image/math/fixed"
)

const (
	maxSVGEdges       = 1 << 22
	svgBasePixels     = 1 << 22
	svgPaintsPerPixel = 512
	gradientPixel     = 12
	gradientStop      = 16
)

var errSVGBudget = errors.New("svg drawing budget exceeded")

type meteredScanner struct {
	rasterx.Scanner
	bounds   image.Rectangle
	stops    int64
	edges    int64
	pixels   int64
	pending  bool
	gradient bool
	last     fixed.Point26_6
}

func newMeteredScanner(scanner rasterx.Scanner, bounds image.Rectangle, stops int64) *meteredScanner {
	return &meteredScanner{
		Scanner: scanner,
		bounds:  bounds,
		stops:   stops,
		edges:   maxSVGEdges,
		pixels:  svgBasePixels + svgPaintsPerPixel*int64(bounds.Dx())*int64(bounds.Dy()),
	}
}

func distance(a, b fixed.Int26_6) int64 {
	return max(int64(a)-int64(b), int64(b)-int64(a)) >> 6
}

func (m *meteredScanner) spend(pixels int64) {
	if m.pixels -= pixels; m.pixels < 0 {
		panic(errSVGBudget)
	}
}

func (m *meteredScanner) edge(to fixed.Point26_6) {
	if m.edges--; m.edges < 0 {
		panic(errSVGBudget)
	}
	m.pending, m.last = true, to
}

func (m *meteredScanner) Start(a fixed.Point26_6) {
	m.edge(a)
	m.Scanner.Start(a)
}

func (m *meteredScanner) Line(b fixed.Point26_6) {
	m.spend(distance(m.last.X, b.X) + distance(m.last.Y, b.Y))
	m.edge(b)
	m.Scanner.Line(b)
}

func (m *meteredScanner) SetColor(c any) {
	if _, m.gradient = c.(rasterx.ColorFunc); m.gradient {
		m.spend(gradientStop * m.stops)
	}
	m.Scanner.SetColor(c)
}

func (m *meteredScanner) Clear() {
	m.pending = false
	m.Scanner.Clear()
}

func (m *meteredScanner) Draw() {
	if m.pending {
		extent := m.GetPathExtent()
		area := image.Rect(extent.Min.X.Floor(), extent.Min.Y.Floor(), extent.Max.X.Floor()+1, extent.Max.Y.Floor()+1).Intersect(m.bounds)
		pixels := int64(area.Dx()) * int64(area.Dy())
		if m.gradient {
			pixels *= gradientPixel + m.stops
		}
		m.spend(pixels)
	}
	m.Scanner.Draw()
}
