package render

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"

	"github.com/mario713/pimodash/internal/errs"
)

func label(text string, at image.Point, h HAlign, v VAlign) Text {
	return Text{Text: text, Position: at, Font: FontRef{Builtin: FontRegular}, Size: 20, Paint: paint(black), HAlign: h, VAlign: v, LineSpacing: 1}
}

func widthOf(face font.Face, line string) int {
	return int(lineWidth(face, line))
}

func withUnitsPerEm(t *testing.T, data []byte, unitsPerEm uint16) []byte {
	t.Helper()
	crafted := bytes.Clone(data)
	for record := 12; record < 12+16*int(binary.BigEndian.Uint16(crafted[4:])); record += 16 {
		if string(crafted[record:record+4]) == "head" {
			head := binary.BigEndian.Uint32(crafted[record+8:])
			binary.BigEndian.PutUint16(crafted[head+18:], unitsPerEm)
			return crafted
		}
	}
	require.FailNow(t, "the font has no head table")
	return nil
}

type vertical struct {
	ascent, descent, lineHeight int
}

func faceOf(t *testing.T, builtin BuiltinFont, size float64) (font.Face, vertical) {
	t.Helper()
	typeface, err := Builtin(builtin)
	require.NoError(t, err)
	face, err := typeface.face(size)
	require.NoError(t, err)
	metrics := face.Metrics()
	return face, vertical{ascent: metrics.Ascent.Ceil(), descent: metrics.Descent.Ceil(), lineHeight: metrics.Height.Ceil()}
}

func TestTextIsAnchoredHorizontally(t *testing.T) {
	face, _ := faceOf(t, FontRegular, 20)
	width := widthOf(face, "HH")
	require.Greater(t, width, 20)
	canvas, anchor := image.Pt(200, 40), image.Pt(100, 5)

	left := inkBounds(render(t, canvas, false, label("HH", anchor, HAlignLeft, VAlignTop)))
	center := inkBounds(render(t, canvas, false, label("HH", anchor, HAlignCenter, VAlignTop)))
	right := inkBounds(render(t, canvas, false, label("HH", anchor, HAlignRight, VAlignTop)))

	require.Equal(t, left.Size(), center.Size())
	require.Equal(t, left.Size(), right.Size())
	require.Equal(t, width/2, left.Min.X-center.Min.X)
	require.Equal(t, width, left.Min.X-right.Min.X)
	require.GreaterOrEqual(t, left.Min.X, anchor.X)
	require.Less(t, left.Min.X, anchor.X+4)
	require.LessOrEqual(t, right.Max.X, anchor.X)
	require.Greater(t, right.Max.X, anchor.X-4)
	require.Less(t, center.Min.X, anchor.X)
	require.Greater(t, center.Max.X, anchor.X)
	require.Equal(t, left.Min.Y, center.Min.Y)
	require.Equal(t, left.Min.Y, right.Min.Y)
}

func TestTextIsAnchoredVertically(t *testing.T) {
	_, metrics := faceOf(t, FontRegular, 20)
	height := metrics.ascent + metrics.descent
	canvas, anchor := image.Pt(80, 100), image.Pt(10, 50)

	top := inkBounds(render(t, canvas, false, label("Hg", anchor, HAlignLeft, VAlignTop)))
	middle := inkBounds(render(t, canvas, false, label("Hg", anchor, HAlignLeft, VAlignMiddle)))
	bottom := inkBounds(render(t, canvas, false, label("Hg", anchor, HAlignLeft, VAlignBottom)))

	require.Equal(t, top.Size(), middle.Size())
	require.Equal(t, top.Size(), bottom.Size())
	require.Equal(t, height/2, top.Min.Y-middle.Min.Y)
	require.Equal(t, height, top.Min.Y-bottom.Min.Y)
	require.GreaterOrEqual(t, top.Min.Y, anchor.Y)
	require.LessOrEqual(t, top.Max.Y, anchor.Y+height)
	require.LessOrEqual(t, bottom.Max.Y, anchor.Y)
	require.GreaterOrEqual(t, bottom.Min.Y, anchor.Y-height)
	require.Less(t, middle.Min.Y, anchor.Y)
	require.Greater(t, middle.Max.Y, anchor.Y)
}

func TestTextSitsOnItsBaseline(t *testing.T) {
	_, metrics := faceOf(t, FontRegular, 20)
	anchor := image.Pt(10, 30)

	flat := inkBounds(render(t, image.Pt(80, 100), false, label("H", anchor, HAlignLeft, VAlignTop)))
	hanging := inkBounds(render(t, image.Pt(80, 100), false, label("g", anchor, HAlignLeft, VAlignTop)))

	require.Equal(t, anchor.Y+metrics.ascent, flat.Max.Y)
	require.Greater(t, hanging.Max.Y, flat.Max.Y)
	require.LessOrEqual(t, hanging.Max.Y, anchor.Y+metrics.ascent+metrics.descent)
}

func TestTextSizeIsInPixels(t *testing.T) {
	for _, size := range []float64{12, 20, 48, 96} {
		op := label("H", image.Pt(10, 10), HAlignLeft, VAlignTop)
		op.Size = size

		ink := inkBounds(render(t, image.Pt(140, 160), false, op))

		require.InDelta(t, 0.72*size, ink.Dy(), 0.08*size+1, "size %v", size)
	}
}

func TestNewlinesStartNewLines(t *testing.T) {
	_, metrics := faceOf(t, FontRegular, 20)
	canvas, anchor := image.Pt(60, 200), image.Pt(10, 10)
	first := inkBounds(render(t, canvas, false, label("H", anchor, HAlignLeft, VAlignTop)))

	tests := []struct {
		name    string
		text    string
		spacing float64
		want    int
	}{
		{"second line", "\nH", 1, metrics.lineHeight},
		{"third line", "\n\nH", 1, 2 * metrics.lineHeight},
		{"double spacing", "\nH", 2, 2 * metrics.lineHeight},
		{"fractional spacing", "\n\nH", 1.5, 2 * int(math.Round(1.5*float64(metrics.lineHeight)))},
		{"tight spacing", "\nH", 0.5, int(math.Round(0.5 * float64(metrics.lineHeight)))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, maxWidth := range []float64{0, 50} {
				op := label(tt.text, anchor, HAlignLeft, VAlignTop)
				op.LineSpacing, op.MaxWidth = tt.spacing, maxWidth

				ink := inkBounds(render(t, canvas, false, op))

				require.Equal(t, first.Add(image.Pt(0, tt.want)), ink)
			}
		})
	}

	both := inkBounds(render(t, canvas, false, label("H\nH", anchor, HAlignLeft, VAlignTop)))
	require.Equal(t, first.Union(first.Add(image.Pt(0, metrics.lineHeight))), both)
}

func TestMultilineTextIsAnchoredAsABlock(t *testing.T) {
	_, metrics := faceOf(t, FontRegular, 20)
	canvas, anchor := image.Pt(60, 200), image.Pt(10, 100)
	height := metrics.ascent + metrics.descent + 2*metrics.lineHeight

	top := inkBounds(render(t, canvas, false, label("H\nH\nH", anchor, HAlignLeft, VAlignTop)))
	middle := inkBounds(render(t, canvas, false, label("H\nH\nH", anchor, HAlignLeft, VAlignMiddle)))
	bottom := inkBounds(render(t, canvas, false, label("H\nH\nH", anchor, HAlignLeft, VAlignBottom)))

	require.Equal(t, anchor.Y+metrics.ascent+2*metrics.lineHeight, top.Max.Y)
	require.Equal(t, top.Add(image.Pt(0, -height/2)), middle)
	require.Equal(t, top.Add(image.Pt(0, -height)), bottom)
	require.Equal(t, anchor.Y-metrics.descent, bottom.Max.Y)
}

func TestEachLineIsAlignedOnItsOwn(t *testing.T) {
	face, metrics := faceOf(t, FontRegular, 20)
	canvas, anchor := image.Pt(240, 80), image.Pt(120, 5)
	long, short := widthOf(face, "HHHHHH"), widthOf(face, "HH")
	band := func(img *image.RGBA, line int) image.Rectangle {
		rows := image.Rect(0, anchor.Y+line*metrics.lineHeight, canvas.X, anchor.Y+(line+1)*metrics.lineHeight)
		return inkBounds(img.SubImage(rows).(*image.RGBA))
	}

	left := render(t, canvas, false, label("HHHHHH\nHH", anchor, HAlignLeft, VAlignTop))
	center := render(t, canvas, false, label("HHHHHH\nHH", anchor, HAlignCenter, VAlignTop))
	right := render(t, canvas, false, label("HHHHHH\nHH", anchor, HAlignRight, VAlignTop))

	require.Equal(t, band(left, 0).Min.X, band(left, 1).Min.X)
	require.Equal(t, band(right, 0).Max.X, band(right, 1).Max.X)
	require.Equal(t, long/2, band(left, 0).Min.X-band(center, 0).Min.X)
	require.Equal(t, short/2, band(left, 1).Min.X-band(center, 1).Min.X)
	require.Equal(t, long, band(left, 0).Min.X-band(right, 0).Min.X)
	require.Equal(t, short, band(left, 1).Min.X-band(right, 1).Min.X)
}

func TestWrapping(t *testing.T) {
	face, _ := faceOf(t, FontMono, 10)
	cell := widthOf(face, "a")
	require.Equal(t, 10*cell, widthOf(face, "aaaaaaaaaa"))
	columns := func(n int) float64 { return float64(n * cell) }

	tests := []struct {
		name     string
		text     string
		maxWidth float64
		want     []string
	}{
		{"no limit keeps the text as written", "aaa bbb ccc ddd eee fff", 0, []string{"aaa bbb ccc ddd eee fff"}},
		{"no limit keeps spaces and blank lines", "  a  \n\n b", 0, []string{"  a  ", "", " b"}},
		{"breaks between words", "aaa bbb ccc ddd", columns(10), []string{"aaa bbb", "ccc ddd"}},
		{"fills each line greedily", "a bb ccc dddd eeeee ffffff", columns(10), []string{"a bb ccc", "dddd eeeee", "ffffff"}},
		{"exact fit stays on the line", "aaaa bbbbb", columns(10), []string{"aaaa bbbbb"}},
		{"one pixel short breaks the line", "aaaa bbbbb", columns(10) - 1, []string{"aaaa", "bbbbb"}},
		{"a word wider than the limit gets its own line", "a bbbbbbbbbbbbbbb c", columns(10), []string{"a", "bbbbbbbbbbbbbbb", "c"}},
		{"a single long word is not broken", "bbbbbbbbbbbbbbb", columns(4), []string{"bbbbbbbbbbbbbbb"}},
		{"runs of whitespace collapse", "  aaa \t  bbb  ", columns(10), []string{"aaa bbb"}},
		{"newlines always break", "aaa\nbbb", columns(10), []string{"aaa", "bbb"}},
		{"blank lines survive", "aaa\n\nbbb\n", columns(10), []string{"aaa", "", "bbb", ""}},
		{"whitespace only", "   ", columns(10), []string{""}},
		{"empty text", "", columns(10), []string{""}},
		{"every word on its own line", "aa bb cc", 1, []string{"aa", "bb", "cc"}},
		{"wide characters", "ééé ééé ééé", columns(7), []string{"ééé ééé", "ééé"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, textLines(face, tt.text, tt.maxWidth))
		})
	}
}

func TestWrappedLinesNeverExceedTheLimit(t *testing.T) {
	text := "The quick brown fox jumps over the lazy dog, while AVAST Type Wave kerning pairs (To, Ya, LT) stay measured exactly; 0123456789 antidisestablishmentarianism."
	for _, builtin := range []BuiltinFont{FontRegular, FontBoldItalic, FontMono} {
		for _, size := range []float64{9, 14, 31.5} {
			face, _ := faceOf(t, builtin, size)
			for maxWidth := 20.0; maxWidth < 600; maxWidth += 37 {
				lines := textLines(face, text, maxWidth)

				require.Equal(t, strings.Fields(text), strings.Fields(strings.Join(lines, " ")))
				for i, line := range lines {
					if strings.Contains(line, " ") {
						require.LessOrEqual(t, float64(widthOf(face, line)), maxWidth, "line %q", line)
					}
					if i > 0 {
						first := strings.Fields(line)[0]
						require.Greater(t, float64(widthOf(face, lines[i-1]+" "+first)), maxWidth, "%q fits on the line before", first)
					}
				}
			}
		}
	}
}

func TestWrappedTextStaysInsideItsColumn(t *testing.T) {
	text := "Wrapped text breaks across several lines when it meets the width limit."
	_, metrics := faceOf(t, FontRegular, 14)
	canvas := image.Pt(300, 200)
	wrapped := func(h HAlign) Text {
		op := label(text, image.Pt(150, 10), h, VAlignTop)
		op.Size, op.MaxWidth = 14, 100
		return op
	}

	left := inkBounds(render(t, canvas, false, wrapped(HAlignLeft)))
	center := inkBounds(render(t, canvas, false, wrapped(HAlignCenter)))
	right := inkBounds(render(t, canvas, false, wrapped(HAlignRight)))

	require.True(t, left.In(image.Rect(150, 10, 250, 200)), "left column %v", left)
	require.True(t, center.In(image.Rect(100, 10, 200, 200)), "centre column %v", center)
	require.True(t, right.In(image.Rect(50, 10, 150, 200)), "right column %v", right)
	require.Greater(t, left.Dy(), 4*metrics.lineHeight)
	require.Greater(t, left.Dx(), 70)
}

func TestTextOutsideTheCanvasIsClippedNotRejected(t *testing.T) {
	canvas := image.Pt(40, 30)
	for _, antialias := range []bool{false, true} {
		for _, at := range []image.Point{{-1000, 10}, {1000, 10}, {10, -1000}, {10, 1000}, {-coordinateLimit, -coordinateLimit}, {coordinateLimit, coordinateLimit}} {
			img := render(t, canvas, antialias, label("Hidden\ntext", at, HAlignLeft, VAlignTop))

			requireSolid(t, img, img.Rect, white)
		}

		straddling := inkBounds(render(t, canvas, antialias, label("HHHHHHHHHHHH", image.Pt(20, 15), HAlignCenter, VAlignMiddle)))
		require.Equal(t, 0, straddling.Min.X)
		require.Equal(t, 40, straddling.Max.X)
	}
}

func TestOnlyVisibleGlyphsAreRasterised(t *testing.T) {
	const size = 2048
	face, metrics := faceOf(t, FontRegular, size)
	stem, _, _ := face.GlyphBounds('I')
	canvas := image.Pt(48, 48)
	inside := image.Pt((stem.Min.X+stem.Max.X).Round()/2, (stem.Min.Y+stem.Max.Y).Round()/2+metrics.ascent)
	huge := func(text string) Text {
		op := label(text, canvas.Div(2).Sub(inside), HAlignLeft, VAlignTop)
		op.Size, op.LineSpacing = size, maxLineSpacing
		return op
	}

	for _, text := range []string{"I" + strings.Repeat("W", 8000), strings.Repeat("I\n", 8192)} {
		img := render(t, canvas, false, huge(text))

		requireSolid(t, img, img.Rect, black)
	}
}

func TestOverlongLinesAreRejected(t *testing.T) {
	for _, align := range []HAlign{HAlignLeft, HAlignCenter, HAlignRight} {
		for _, maxWidth := range []float64{0, 400} {
			op := label("fits\n"+strings.Repeat("W", 16384), image.Pt(16, 4), align, VAlignTop)
			op.Size, op.MaxWidth = maxTextSize, maxWidth
			c := NewCanvas(image.Pt(32, 32))

			err := c.Draw(context.Background(), []Op{Fill{Paint: paint(blue)}, op}, false, &resolver{})

			require.ErrorIs(t, err, errs.ErrInvalidArgument)
			require.ErrorContains(t, err, "text line 1")
			requireSolid(t, c.Snapshot(), image.Rect(0, 0, 32, 32), white)
		}
	}
}

func TestTextWhoseGlyphsCoverTooMuchIsRejected(t *testing.T) {
	op := label(strings.Repeat("W\n", 8191), image.Pt(-300, -4000), HAlignLeft, VAlignTop)
	op.Size, op.LineSpacing = maxTextSize, 0.0005
	c := NewCanvas(image.Pt(800, 480))

	err := c.Draw(context.Background(), []Op{Fill{Paint: paint(blue)}, op}, false, &resolver{})

	require.ErrorIs(t, err, errs.ErrInvalidArgument)
	require.ErrorContains(t, err, "glyphs of the text span more than")
	requireSolid(t, c.Snapshot(), image.Rect(0, 0, 800, 480), white)
}

func TestACanvasFullOfTextStaysWithinTheGlyphBudget(t *testing.T) {
	for _, size := range []float64{6, 40, 400, maxTextSize} {
		op := label(strings.Repeat(strings.Repeat("W", 63)+"\n", 256), image.Pt(0, 0), HAlignLeft, VAlignTop)
		op.Size = size
		c := NewCanvas(image.Pt(1600, 1200))

		require.NoError(t, c.Draw(context.Background(), []Op{op}, true, &resolver{}), "size %v", size)
	}
}

func TestOversizedGlyphsAreRejected(t *testing.T) {
	const size = 100
	inflated, err := ParseFont(withUnitsPerEm(t, goregular.TTF, 16))
	require.NoError(t, err)
	face, err := inflated.face(size)
	require.NoError(t, err)
	bounds, _, _ := face.GlyphBounds('H')
	require.Greater(t, int64(pixelBounds(bounds).Dx())*int64(pixelBounds(bounds).Dy()), int64(maxGlyphPixels))
	canvas := image.Pt(32, 32)
	fonts := map[string]*Font{"inflated": inflated}
	at := func(glyphX int) Text {
		op := label("H", image.Pt(glyphX-pixelBounds(bounds).Min.X, 0), HAlignLeft, VAlignMiddle)
		op.Font, op.Size = FontRef{AssetID: "inflated"}, size
		return op
	}

	c := NewCanvas(canvas)
	err = c.Draw(context.Background(), []Op{Fill{Paint: paint(blue)}, at(-100)}, true, &resolver{fonts: fonts})
	require.ErrorIs(t, err, errs.ErrInvalidArgument)
	require.ErrorContains(t, err, "glyph 'H'")
	requireSolid(t, c.Snapshot(), image.Rect(0, 0, 32, 32), white)

	require.NoError(t, c.Draw(context.Background(), []Op{at(canvas.X)}, true, &resolver{fonts: fonts}))
	requireSolid(t, c.Snapshot(), image.Rect(0, 0, 32, 32), white)
}

func TestTextWithoutAntialiasingUsesOnlyThePaintColour(t *testing.T) {
	op := label("Sphinx of black quartz, judge my vow", image.Pt(4, 4), HAlignLeft, VAlignTop)
	op.Paint = paint(blue)

	crisp := colours(render(t, image.Pt(360, 32), false, Fill{Paint: paint(yellow)}, op))
	require.Len(t, crisp, 2)
	require.Contains(t, crisp, yellow)
	require.Contains(t, crisp, blue)

	smooth := colours(render(t, image.Pt(360, 32), true, Fill{Paint: paint(yellow)}, op))
	require.Greater(t, len(smooth), 8)
	require.Contains(t, smooth, yellow)
	require.Contains(t, smooth, blue)
	for c := range smooth {
		require.Equal(t, uint8(0xFF), c.A)
		require.InDelta(t, 0xFF, int(c.R)+int(c.B), 1)
		require.Equal(t, c.R, c.G)
	}
}

func TestSmallGlyphsSurviveThresholding(t *testing.T) {
	for builtin := FontRegular; builtin <= FontMonoBold; builtin++ {
		for _, size := range []float64{12, 13, 14, 15, 16} {
			for glyph := '!'; glyph <= '~'; glyph++ {
				op := label(string(glyph), image.Pt(8, 4), HAlignLeft, VAlignTop)
				op.Font, op.Size = FontRef{Builtin: builtin}, size

				ink := inkBounds(render(t, image.Pt(40, 32), false, op))

				require.False(t, ink.Empty(), "font %d size %v glyph %q", builtin, size, glyph)
			}
		}
	}
}

func TestSmallTextKeepsItsStems(t *testing.T) {
	for builtin := FontRegular; builtin <= FontMonoBold; builtin++ {
		for _, size := range []float64{12, 14, 16} {
			op := label("lllll", image.Pt(4, 4), HAlignLeft, VAlignTop)
			op.Font, op.Size = FontRef{Builtin: builtin}, size
			face, metrics := faceOf(t, builtin, size)
			advance := widthOf(face, "l")

			img := render(t, image.Pt(80, 32), false, op)

			for stem := range 5 {
				cell := image.Rect(4+stem*advance, 4, 4+(stem+1)*advance, 4+metrics.ascent+metrics.descent)
				ink := inkBounds(img.SubImage(cell).(*image.RGBA))
				require.GreaterOrEqual(t, ink.Dy(), int(0.6*size), "font %d size %v stem %d", builtin, size, stem)
			}
		}
	}
}

func TestTextUsesTheResolvedFont(t *testing.T) {
	mono, err := Builtin(FontMono)
	require.NoError(t, err)
	r := &resolver{fonts: map[string]*Font{"mono.ttf": mono}}
	draw := func(ref FontRef) *image.RGBA {
		op := label("Wide iii", image.Pt(4, 4), HAlignLeft, VAlignTop)
		op.Font = ref
		c := NewCanvas(image.Pt(160, 32))
		require.NoError(t, c.Draw(context.Background(), []Op{op}, false, r))
		return c.Snapshot()
	}

	regular := draw(FontRef{Builtin: FontRegular})
	bold := draw(FontRef{Builtin: FontBold})
	asset := draw(FontRef{AssetID: "mono.ttf"})
	builtinMono := draw(FontRef{Builtin: FontMono})

	require.Equal(t, []FontRef{{Builtin: FontRegular}, {Builtin: FontBold}, {AssetID: "mono.ttf"}, {Builtin: FontMono}}, r.fontRefs)
	require.NotEqual(t, regular.Pix, bold.Pix)
	require.NotEqual(t, regular.Pix, asset.Pix)
	require.Equal(t, builtinMono.Pix, asset.Pix)
}
