package render

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"

	"github.com/mario713/pimodash/internal/errs"
)

const (
	maxGlyphPixels = 1 << 24
	maxTextPixels  = 1 << 26
	maxLineWidth   = 1 << 24
)

func (a HAlign) shift(width int) int {
	switch a {
	case HAlignCenter:
		return width / 2
	case HAlignRight:
		return width
	}
	return 0
}

func (a VAlign) shift(height int64) int64 {
	switch a {
	case VAlignMiddle:
		return height / 2
	case VAlignBottom:
		return height
	}
	return 0
}

func advanceOf(face font.Face, text string) int64 {
	var total int64
	previous := rune(-1)
	for _, r := range text {
		if previous >= 0 {
			total += int64(face.Kern(previous, r))
		}
		advance, _ := face.GlyphAdvance(r)
		total += int64(advance)
		previous = r
	}
	return total
}

func wholePixels(advance int64) int64 {
	return (advance + 63) >> 6
}

func lineWidth(face font.Face, line string) int64 {
	return wholePixels(advanceOf(face, line))
}

func wrapParagraph(face font.Face, paragraph string, maxWidth float64) []string {
	words := strings.Fields(paragraph)
	if len(words) == 0 {
		return []string{""}
	}
	var lines []string
	first, width := 0, advanceOf(face, words[0])
	for i := 1; i < len(words); i++ {
		last, _ := utf8.DecodeLastRuneInString(words[i-1])
		extended := width + int64(face.Kern(last, ' ')) + advanceOf(face, " "+words[i])
		if float64(wholePixels(extended)) <= maxWidth {
			width = extended
			continue
		}
		lines = append(lines, strings.Join(words[first:i], " "))
		first, width = i, advanceOf(face, words[i])
	}
	return append(lines, strings.Join(words[first:], " "))
}

func textLines(face font.Face, text string, maxWidth float64) []string {
	paragraphs := strings.Split(text, "\n")
	if maxWidth == 0 {
		return paragraphs
	}
	var lines []string
	for _, paragraph := range paragraphs {
		lines = append(lines, wrapParagraph(face, paragraph, maxWidth)...)
	}
	return lines
}

func pixelBounds(bounds fixed.Rectangle26_6) image.Rectangle {
	return image.Rect(bounds.Min.X.Floor(), bounds.Min.Y.Floor(), bounds.Max.X.Ceil(), bounds.Max.Y.Ceil())
}

func drawGlyphs(coverage *image.RGBA, face font.Face, line string, dot fixed.Point26_6, budget *int64) error {
	previous := rune(-1)
	for _, r := range line {
		if previous >= 0 {
			dot.X += face.Kern(previous, r)
		}
		bounds, advance, _ := face.GlyphBounds(r)
		if extent := pixelBounds(bounds.Add(dot)); extent.Overlaps(coverage.Rect) {
			pixels := int64(extent.Dx()) * int64(extent.Dy())
			if pixels > maxGlyphPixels {
				return fmt.Errorf("%w: glyph %q spans %v pixels, which is too large to draw", errs.ErrInvalidArgument, r, extent.Size())
			}
			if *budget -= pixels; *budget < 0 {
				return fmt.Errorf("%w: the glyphs of the text span more than %d pixels in total, which is too much to draw", errs.ErrInvalidArgument, maxTextPixels)
			}
			if area, mask, at, _, ok := face.Glyph(dot, r); ok {
				draw.DrawMask(coverage, area, image.Opaque, image.Point{}, mask, at, draw.Over)
			}
		}
		dot.X += advance
		previous = r
	}
	return nil
}

func (p *painter) textLine(face font.Face, line string, left int, baseline int64, c color.RGBA, budget *int64) error {
	bounds, _ := font.BoundString(face, line)
	ink := pixelBounds(bounds)
	if baseline+int64(ink.Max.Y) <= 0 || baseline+int64(ink.Min.Y) >= int64(p.target.Rect.Max.Y) {
		return nil
	}
	origin := image.Pt(left, int(baseline))
	area := ink.Add(origin).Intersect(p.target.Rect)
	if area.Empty() {
		return nil
	}
	coverage := image.NewRGBA(area)
	if err := drawGlyphs(coverage, face, line, fixed.P(origin.X, origin.Y), budget); err != nil {
		return err
	}
	p.apply(coverage, c)
	return nil
}

func (p *painter) text(op Text) error {
	c, err := p.resolver.Color(op.Paint)
	if err != nil {
		return err
	}
	typeface, err := p.resolver.Font(op.Font)
	if err != nil {
		return err
	}
	face, err := typeface.face(op.Size)
	if err != nil {
		return err
	}
	metrics := face.Metrics()
	ascent := int64(metrics.Ascent.Ceil())
	advance := max(1, int64(math.Round(float64(metrics.Height.Ceil())*op.LineSpacing)))
	lines := textLines(face, op.Text, op.MaxWidth)
	height := ascent + int64(metrics.Descent.Ceil()) + int64(len(lines)-1)*advance
	baseline := int64(op.Position.Y) - op.VAlign.shift(height) + ascent
	budget := int64(maxTextPixels)
	for i, line := range lines {
		width := lineWidth(face, line)
		if width > maxLineWidth {
			return fmt.Errorf("%w: text line %d is %d pixels wide, which is too wide to draw", errs.ErrInvalidArgument, i, width)
		}
		left := op.Position.X - op.HAlign.shift(int(width))
		if err := p.textLine(face, line, left, baseline, c, &budget); err != nil {
			return err
		}
		baseline += advance
	}
	return nil
}
