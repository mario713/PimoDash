package render

import (
	"image"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/require"
)

var testWindow = window{minX: 0, minY: 0, maxX: 10, maxY: 8}

func requireVertex(t *testing.T, want, got vertex) {
	t.Helper()
	require.InDelta(t, want.x, got.x, 1e-9)
	require.InDelta(t, want.y, got.y, 1e-9)
}

func TestClipSegment(t *testing.T) {
	tests := []struct {
		name     string
		a, b     vertex
		from, to vertex
		visible  bool
	}{
		{name: "inside", a: vertex{1, 1}, b: vertex{9, 7}, from: vertex{1, 1}, to: vertex{9, 7}, visible: true},
		{name: "on the edge", a: vertex{0, 0}, b: vertex{10, 8}, from: vertex{0, 0}, to: vertex{10, 8}, visible: true},
		{name: "leaves to the right", a: vertex{5, 4}, b: vertex{15, 4}, from: vertex{5, 4}, to: vertex{10, 4}, visible: true},
		{name: "enters from the top", a: vertex{5, -4}, b: vertex{5, 4}, from: vertex{5, 0}, to: vertex{5, 4}, visible: true},
		{name: "crosses both sides", a: vertex{-10, 4}, b: vertex{30, 4}, from: vertex{0, 4}, to: vertex{10, 4}, visible: true},
		{name: "crosses diagonally", a: vertex{-2, -2}, b: vertex{12, 12}, from: vertex{0, 0}, to: vertex{8, 8}, visible: true},
		{name: "slanted", a: vertex{-4, 2}, b: vertex{4, 6}, from: vertex{0, 4}, to: vertex{4, 6}, visible: true},
		{name: "touches a corner", a: vertex{-2, 2}, b: vertex{2, -2}, from: vertex{0, 0}, to: vertex{0, 0}, visible: true},
		{name: "left of the window", a: vertex{-5, 1}, b: vertex{-1, 7}},
		{name: "above the window", a: vertex{1, -3}, b: vertex{9, -3}},
		{name: "passes a corner outside", a: vertex{-4, 2}, b: vertex{2, -4}},
		{name: "point inside", a: vertex{3, 3}, b: vertex{3, 3}, from: vertex{3, 3}, to: vertex{3, 3}, visible: true},
		{name: "point outside", a: vertex{13, 3}, b: vertex{13, 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			from, to, visible := testWindow.clipSegment(tt.a, tt.b)
			require.Equal(t, tt.visible, visible)
			requireVertex(t, tt.from, from)
			requireVertex(t, tt.to, to)

			to, from, visible = testWindow.clipSegment(tt.b, tt.a)
			require.Equal(t, tt.visible, visible)
			requireVertex(t, tt.from, from)
			requireVertex(t, tt.to, to)
		})
	}
}

func TestClipPathLeavesPathsInsideTheWindowAsTheyAre(t *testing.T) {
	points := []vertex{{1, 1}, {9, 1}, {9, 7}, {9, 7}, {0, 8}}
	for _, closed := range []bool{false, true} {
		runs := testWindow.clipPath(points, closed)

		require.Equal(t, []run{{points: points, closed: closed}}, runs)
		require.Same(t, &points[0], &runs[0].points[0])
	}
}

func TestClipPathCutsAnOpenPathWhereItLeavesTheWindow(t *testing.T) {
	points := []vertex{{2, 2}, {4, 2}, {4, -6}, {7, -6}, {7, 4}, {20, 4}, {20, 6}, {3, 6}, {3, 20}}

	runs := testWindow.clipPath(points, false)

	require.Equal(t, []run{
		{points: []vertex{{2, 2}, {4, 2}, {4, 0}}},
		{points: []vertex{{7, 0}, {7, 4}, {10, 4}}},
		{points: []vertex{{10, 6}, {3, 6}, {3, 8}}},
	}, runs)
}

func TestClipPathKeepsTheJoinAtTheStartOfARing(t *testing.T) {
	ring := []vertex{{5, 4}, {5, -9}, {30, -9}, {30, 6}, {2, 6}}

	runs := testWindow.clipPath(ring, true)

	require.Equal(t, []run{{points: []vertex{{10, 6}, {2, 6}, {5, 4}, {5, 0}}}}, runs)
	require.Equal(t, []vertex{{5, 4}, {5, -9}, {30, -9}, {30, 6}, {2, 6}}, ring)
}

func TestClipPathOfARingThatStartsOutside(t *testing.T) {
	ring := []vertex{{-5, 4}, {5, 4}, {5, 20}, {-5, 20}}

	runs := testWindow.clipPath(ring, true)

	require.Equal(t, []run{{points: []vertex{{0, 4}, {5, 4}, {5, 8}}}}, runs)
}

func TestClipPathDropsWhatLiesOutside(t *testing.T) {
	require.Empty(t, testWindow.clipPath([]vertex{{-5, -5}, {-1, 20}, {-9, 3}}, true))
	require.Empty(t, testWindow.clipPath([]vertex{{20, 3}, {20, 3}}, false))
}

func area(ring []vertex) float64 {
	var doubled float64
	for i, current := range ring {
		next := ring[(i+1)%len(ring)]
		doubled += current.x*next.y - next.x*current.y
	}
	return math.Abs(doubled) / 2
}

func distinct(ring []vertex) []vertex {
	var kept []vertex
	for i, v := range ring {
		if v != ring[(i+1)%len(ring)] {
			kept = append(kept, v)
		}
	}
	return kept
}

func TestClipRing(t *testing.T) {
	tests := []struct {
		name string
		ring []vertex
		want []vertex
	}{
		{
			name: "inside",
			ring: []vertex{{1, 1}, {9, 1}, {5, 7}},
			want: []vertex{{1, 1}, {9, 1}, {5, 7}},
		},
		{
			name: "around the window",
			ring: []vertex{{-50, -50}, {50, -50}, {50, 50}, {-50, 50}},
			want: []vertex{{0, 0}, {10, 0}, {10, 8}, {0, 8}},
		},
		{
			name: "corner cut off",
			ring: []vertex{{6, 4}, {14, 4}, {6, 12}},
			want: []vertex{{6, 4}, {10, 4}, {10, 8}, {6, 8}},
		},
		{
			name: "outside",
			ring: []vertex{{20, 1}, {30, 1}, {25, 7}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clipped := testWindow.clipRing(tt.ring)

			require.ElementsMatch(t, tt.want, distinct(clipped))
			require.InDelta(t, area(tt.want), area(clipped), 1e-9)
		})
	}
}

func TestClippingKeepsEveryVertexInsideTheWindow(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 11))
	w := windowAround(image.Rect(0, 0, 800, 480), 12)
	for range 200 {
		points := make([]vertex, 3+random.IntN(40))
		for i := range points {
			points[i] = vertex{x: float64(random.IntN(1<<17) - 1<<16), y: float64(random.IntN(1<<17) - 1<<16)}
		}
		for _, v := range w.clipRing(points) {
			require.True(t, w.holds(v), "ring vertex %v", v)
		}
		for _, closed := range []bool{false, true} {
			for _, r := range w.clipPath(points, closed) {
				require.GreaterOrEqual(t, len(r.points), 2)
				for _, v := range r.points {
					require.True(t, w.holds(v), "path vertex %v", v)
				}
			}
		}
	}
}
