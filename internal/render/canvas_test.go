package render

import (
	"context"
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
)

func TestNewCanvasIsOpaqueWhite(t *testing.T) {
	c := NewCanvas(image.Pt(7, 5))

	require.Equal(t, image.Pt(7, 5), c.Size())
	snapshot := c.Snapshot()
	require.Equal(t, image.Rect(0, 0, 7, 5), snapshot.Rect)
	require.Equal(t, 28, snapshot.Stride)
	require.Len(t, snapshot.Pix, 140)
	requireSolid(t, snapshot, snapshot.Rect, white)
}

func TestSnapshotIsAnIndependentCopy(t *testing.T) {
	c := NewCanvas(image.Pt(4, 4))
	before := c.Snapshot()
	before.SetRGBA(1, 1, red)

	requireSolid(t, c.Snapshot(), image.Rect(0, 0, 4, 4), white)

	clean := c.Snapshot()
	require.NoError(t, c.Draw(context.Background(), []Op{Fill{Paint: paint(blue)}}, false, &resolver{}))
	requireSolid(t, clean, clean.Rect, white)
	requireSolid(t, c.Snapshot(), clean.Rect, blue)
}

func TestDrawWithoutOperationsChangesNothing(t *testing.T) {
	c := NewCanvas(image.Pt(3, 3))

	require.NoError(t, c.Draw(context.Background(), nil, true, &resolver{}))

	requireSolid(t, c.Snapshot(), image.Rect(0, 0, 3, 3), white)
}

type cancellingResolver struct {
	resolver
	cancel context.CancelFunc
}

func (r *cancellingResolver) Color(p Paint) (color.RGBA, error) {
	r.cancel()
	return r.resolver.Color(p)
}

func TestDrawStopsBetweenOperationsWhenItsContextEnds(t *testing.T) {
	c := NewCanvas(image.Pt(4, 4))
	ctx, cancel := context.WithCancel(context.Background())
	r := &cancellingResolver{cancel: cancel}

	err := c.Draw(ctx, []Op{Fill{Paint: paint(red)}, Fill{Paint: paint(blue)}}, false, r)

	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, []Paint{paint(red)}, r.paints)
	requireSolid(t, c.Snapshot(), image.Rect(0, 0, 4, 4), white)

	err = c.Draw(ctx, []Op{Fill{Paint: paint(red)}}, false, &resolver{})
	require.ErrorIs(t, err, context.Canceled)
	requireSolid(t, c.Snapshot(), image.Rect(0, 0, 4, 4), white)

	expired, release := context.WithDeadline(context.Background(), time.Unix(0, 0))
	defer release()
	err = c.Draw(expired, []Op{Fill{Paint: paint(red)}}, false, &resolver{})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NotErrorIs(t, err, errs.ErrInvalidArgument)
}

func TestDrawIsNotAppliedWhenItsContextEndsDuringTheLastOperation(t *testing.T) {
	c := NewCanvas(image.Pt(4, 4))
	ctx, cancel := context.WithCancel(context.Background())
	r := &cancellingResolver{cancel: cancel}

	err := c.Draw(ctx, []Op{Fill{Paint: paint(red)}}, false, r)

	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, []Paint{paint(red)}, r.paints)
	requireSolid(t, c.Snapshot(), image.Rect(0, 0, 4, 4), white)
}

func TestFillCoversTheWholeCanvas(t *testing.T) {
	for _, antialias := range []bool{false, true} {
		img := render(t, image.Pt(9, 6), antialias, Fill{Paint: paint(red)})

		requireSolid(t, img, img.Rect, red)
	}
}

func TestOperationsApplyInOrder(t *testing.T) {
	img := render(t, image.Pt(6, 4), false,
		Rect{Bounds: image.Rect(0, 0, 4, 4), Fill: fill(red)},
		Fill{Paint: paint(yellow)},
		Rect{Bounds: image.Rect(1, 1, 5, 3), Fill: fill(blue)},
		Rect{Bounds: image.Rect(2, 0, 3, 4), Fill: fill(black)},
	)

	require.Equal(t, []string{
		"yy#yyy",
		"yb#bby",
		"yb#bby",
		"yy#yyy",
	}, picture(img, map[color.RGBA]byte{yellow: 'y', blue: 'b', black: '#'}))
}

func TestDrawingAccumulatesAcrossCalls(t *testing.T) {
	c := NewCanvas(image.Pt(4, 2))
	require.NoError(t, c.Draw(context.Background(), []Op{Rect{Bounds: image.Rect(0, 0, 2, 2), Fill: fill(black)}}, false, &resolver{}))
	require.NoError(t, c.Draw(context.Background(), []Op{Rect{Bounds: image.Rect(3, 0, 4, 2), Fill: fill(black)}}, false, &resolver{}))

	require.Equal(t, []string{"##.#", "##.#"}, mono(c.Snapshot()))
}

func TestPaintsAreResolvedThroughTheResolver(t *testing.T) {
	r := &resolver{inks: map[inky.Ink]color.RGBA{inky.InkRed: {R: 200, G: 10, B: 20, A: 0xFF}, inky.InkBlue: {R: 1, G: 2, B: 3, A: 0xFF}}}
	c := NewCanvas(image.Pt(5, 5))

	require.NoError(t, c.Draw(context.Background(), []Op{
		Fill{Paint: Paint{Ink: inky.InkBlue}},
		Rect{Bounds: image.Rect(1, 1, 4, 4), Fill: &Paint{Ink: inky.InkRed}, Stroke: &Stroke{Paint: Paint{RGB: yellow}, Width: 1}},
	}, false, r))

	require.Equal(t, []Paint{{Ink: inky.InkBlue}, {Ink: inky.InkRed}, {RGB: yellow}}, r.paints)
	img := c.Snapshot()
	require.Equal(t, color.RGBA{R: 1, G: 2, B: 3, A: 0xFF}, img.RGBAAt(0, 0))
	require.Equal(t, yellow, img.RGBAAt(1, 1))
	require.Equal(t, color.RGBA{R: 200, G: 10, B: 20, A: 0xFF}, img.RGBAAt(2, 2))
}

func TestResolverErrorsAreReturnedUnchangedAndLeaveTheCanvasAlone(t *testing.T) {
	text := Text{Text: "x", Position: image.Pt(1, 1), Font: FontRef{Builtin: FontRegular}, Size: 12, Paint: paint(black), HAlign: HAlignLeft, VAlign: VAlignTop, LineSpacing: 1}
	with := func(change func(*Text)) Text {
		changed := text
		change(&changed)
		return changed
	}
	triangle := []image.Point{{0, 0}, {3, 0}, {0, 3}}
	tests := []struct {
		name string
		op   Op
	}{
		{"fill colour", Fill{Paint: unresolvable}},
		{"rect fill colour", Rect{Bounds: image.Rect(0, 0, 2, 2), Fill: &unresolvable}},
		{"rect stroke colour", Rect{Bounds: image.Rect(0, 0, 2, 2), Fill: fill(red), Stroke: &Stroke{Paint: unresolvable, Width: 1}}},
		{"ellipse fill colour", Ellipse{Bounds: image.Rect(0, 0, 2, 2), Fill: &unresolvable}},
		{"ellipse stroke colour", Ellipse{Bounds: image.Rect(0, 0, 2, 2), Fill: fill(red), Stroke: &Stroke{Paint: unresolvable, Width: 1}}},
		{"line colour", Line{Points: triangle, Stroke: Stroke{Paint: unresolvable, Width: 1}}},
		{"polygon fill colour", Polygon{Points: triangle, Fill: &unresolvable}},
		{"polygon stroke colour", Polygon{Points: triangle, Fill: fill(red), Stroke: &Stroke{Paint: unresolvable, Width: 1}}},
		{"text colour", with(func(op *Text) { op.Paint = unresolvable })},
		{"text font", with(func(op *Text) { op.Font = unresolvableFont })},
		{"image", Image{Source: ImageRef{AssetID: "missing-image"}, Fit: imaging.FitContain}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewCanvas(image.Pt(8, 8))
			require.NoError(t, c.Draw(context.Background(), []Op{Rect{Bounds: image.Rect(2, 2, 4, 4), Fill: fill(blue)}}, false, &resolver{}))
			before := c.Snapshot()

			err := c.Draw(context.Background(), []Op{Fill{Paint: paint(black)}, tt.op, Fill{Paint: paint(yellow)}}, true, &resolver{})

			require.True(t, err == errUnresolvable, "got %v", err)
			require.Equal(t, before, c.Snapshot())
		})
	}
}

func TestInvalidOperationsAreRejectedAndLeaveTheCanvasAlone(t *testing.T) {
	text := Text{Text: "x", Position: image.Pt(1, 1), Font: FontRef{Builtin: FontRegular}, Size: 12, Paint: paint(black), HAlign: HAlignLeft, VAlign: VAlignTop, LineSpacing: 1}
	with := func(change func(*Text)) Text {
		changed := text
		change(&changed)
		return changed
	}
	triangle := []image.Point{{0, 0}, {3, 0}, {0, 3}}
	tests := []struct {
		name string
		op   Op
	}{
		{"nil operation", nil},
		{"pointer operation", &Fill{Paint: paint(red)}},
		{"rect with empty bounds", Rect{Bounds: image.Rect(2, 2, 2, 5), Fill: fill(red)}},
		{"rect with inverted bounds", Rect{Bounds: image.Rectangle{Min: image.Pt(5, 5), Max: image.Pt(1, 1)}, Fill: fill(red)}},
		{"rect without paints", Rect{Bounds: image.Rect(0, 0, 2, 2)}},
		{"rect with negative corner radius", Rect{Bounds: image.Rect(0, 0, 2, 2), Fill: fill(red), CornerRadius: -1}},
		{"rect with nan corner radius", Rect{Bounds: image.Rect(0, 0, 2, 2), Fill: fill(red), CornerRadius: math.NaN()}},
		{"rect with infinite corner radius", Rect{Bounds: image.Rect(0, 0, 2, 2), Fill: fill(red), CornerRadius: math.Inf(1)}},
		{"rect with zero stroke width", Rect{Bounds: image.Rect(0, 0, 2, 2), Stroke: stroke(red, 0)}},
		{"rect with negative stroke width", Rect{Bounds: image.Rect(0, 0, 2, 2), Fill: fill(red), Stroke: stroke(red, -2)}},
		{"rect with nan stroke width", Rect{Bounds: image.Rect(0, 0, 2, 2), Stroke: stroke(red, math.NaN())}},
		{"rect with infinite stroke width", Rect{Bounds: image.Rect(0, 0, 2, 2), Stroke: stroke(red, math.Inf(1))}},
		{"rect beyond the coordinate range", Rect{Bounds: image.Rect(0, 0, coordinateLimit+1, 2), Fill: fill(red)}},
		{"ellipse with empty bounds", Ellipse{Bounds: image.Rect(1, 1, 4, 1), Fill: fill(red)}},
		{"ellipse without paints", Ellipse{Bounds: image.Rect(0, 0, 2, 2)}},
		{"ellipse with zero stroke width", Ellipse{Bounds: image.Rect(0, 0, 2, 2), Stroke: stroke(red, 0)}},
		{"ellipse beyond the coordinate range", Ellipse{Bounds: image.Rect(-coordinateLimit-1, 0, 2, 2), Fill: fill(red)}},
		{"line without points", Line{Stroke: *stroke(red, 1)}},
		{"line with one point", Line{Points: []image.Point{{1, 1}}, Stroke: *stroke(red, 1)}},
		{"line with zero stroke width", Line{Points: []image.Point{{1, 1}, {2, 2}}, Stroke: *stroke(red, 0)}},
		{"line with nan stroke width", Line{Points: []image.Point{{1, 1}, {2, 2}}, Stroke: *stroke(red, math.NaN())}},
		{"line beyond the coordinate range", Line{Points: []image.Point{{1, 1}, {2, coordinateLimit + 1}}, Stroke: *stroke(red, 1)}},
		{"polygon with two points", Polygon{Points: triangle[:2], Fill: fill(red)}},
		{"polygon without paints", Polygon{Points: triangle}},
		{"polygon with zero stroke width", Polygon{Points: triangle, Stroke: stroke(red, 0)}},
		{"polygon beyond the coordinate range", Polygon{Points: []image.Point{{0, 0}, {3, 0}, {0, -coordinateLimit - 1}}, Fill: fill(red)}},
		{"text without horizontal alignment", with(func(op *Text) { op.HAlign = 0 })},
		{"text with unknown horizontal alignment", with(func(op *Text) { op.HAlign = HAlignRight + 1 })},
		{"text without vertical alignment", with(func(op *Text) { op.VAlign = 0 })},
		{"text with unknown vertical alignment", with(func(op *Text) { op.VAlign = VAlignBottom + 1 })},
		{"text with zero size", with(func(op *Text) { op.Size = 0 })},
		{"text with negative size", with(func(op *Text) { op.Size = -12 })},
		{"text with nan size", with(func(op *Text) { op.Size = math.NaN() })},
		{"text with infinite size", with(func(op *Text) { op.Size = math.Inf(1) })},
		{"text with oversized glyphs", with(func(op *Text) { op.Size = maxTextSize + 1 })},
		{"text with zero line spacing", with(func(op *Text) { op.LineSpacing = 0 })},
		{"text with negative line spacing", with(func(op *Text) { op.LineSpacing = -1 })},
		{"text with nan line spacing", with(func(op *Text) { op.LineSpacing = math.NaN() })},
		{"text with infinite line spacing", with(func(op *Text) { op.LineSpacing = math.Inf(1) })},
		{"text with negative max width", with(func(op *Text) { op.MaxWidth = -1 })},
		{"text with nan max width", with(func(op *Text) { op.MaxWidth = math.NaN() })},
		{"text with infinite max width", with(func(op *Text) { op.MaxWidth = math.Inf(1) })},
		{"text beyond the coordinate range", with(func(op *Text) { op.Position = image.Pt(coordinateLimit+1, 0) })},
		{"image with unknown fit", Image{Source: ImageRef{AssetID: "tile"}}},
		{"image with empty destination", Image{Source: ImageRef{AssetID: "tile"}, Dest: &image.Rectangle{}, Fit: imaging.FitStretch}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewCanvas(image.Pt(8, 8))
			r := &resolver{images: map[string]imaging.Source{"tile": tile(t)}}

			err := c.Draw(context.Background(), []Op{Fill{Paint: paint(black)}, tt.op}, false, r)

			require.ErrorIs(t, err, errs.ErrInvalidArgument)
			requireSolid(t, c.Snapshot(), image.Rect(0, 0, 8, 8), white)
		})
	}
}

func TestOperationsAreValidatedBeforeAnythingIsResolved(t *testing.T) {
	r := &resolver{}
	c := NewCanvas(image.Pt(4, 4))

	err := c.Draw(context.Background(), []Op{Fill{Paint: paint(black)}, Line{Points: []image.Point{{0, 0}}, Stroke: *stroke(red, 1)}}, false, r)

	require.ErrorIs(t, err, errs.ErrInvalidArgument)
	require.ErrorContains(t, err, "op 1")
	require.Empty(t, r.paints)
}
