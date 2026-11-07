package imaging

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"math/rand/v2"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/errs"
)

const svgOpen = `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 10 10">`

func svg(body ...string) []byte {
	return []byte(svgOpen + strings.Join(body, "") + `</svg>`)
}

func measured(run func()) (allocated uint64, took time.Duration) {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	run()
	took = time.Since(start)
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc, took
}

func requireRejectedCheaply(t *testing.T, data []byte, message string) {
	t.Helper()
	var err error
	allocated, took := measured(func() { _, err = Load(data, testLimits) })
	require.ErrorIs(t, err, errs.ErrInvalidArgument)
	require.ErrorContains(t, err, message)
	require.Less(t, allocated, uint64(64<<20), "bytes allocated")
	require.Less(t, took, 5*time.Second)
}

func requireTooComplex(t *testing.T, data []byte, size image.Point) {
	t.Helper()
	src, err := Load(data, testLimits)
	require.NoError(t, err)
	var img image.Image
	allocated, took := measured(func() { img, err = src.Render(size) })
	require.ErrorIs(t, err, errs.ErrInvalidArgument)
	require.ErrorContains(t, err, fmt.Sprintf("too complex to draw at %dx%d", size.X, size.Y))
	require.Nil(t, img)
	require.Less(t, allocated, uint64(256<<20), "bytes allocated")
	require.Less(t, took, 10*time.Second)
}

func renderUnguarded(t *testing.T, data []byte, size image.Point) *image.RGBA {
	t.Helper()
	icon, err := oksvg.ReadIconStream(bytes.NewReader(data))
	require.NoError(t, err)
	img := image.NewRGBA(image.Rectangle{Max: size})
	box := icon.ViewBox
	icon.Transform = strokeScalingTransform(float64(size.X)/box.W, float64(size.Y)/box.H).Translate(-box.X, -box.Y)
	icon.Draw(rasterx.NewDasher(size.X, size.Y, rasterx.NewScannerGV(size.X, size.Y, img, img.Bounds())), 1)
	return img
}

func requireSamePixels(t *testing.T, want, got image.Image, msgAndArgs ...any) {
	t.Helper()
	require.Equal(t, want.Bounds(), got.Bounds(), msgAndArgs...)
	painted := false
	for y := want.Bounds().Min.Y; y < want.Bounds().Max.Y; y++ {
		for x := want.Bounds().Min.X; x < want.Bounds().Max.X; x++ {
			expected := rgbaAt(want, x, y)
			painted = painted || expected != color.RGBA{}
			if expected != rgbaAt(got, x, y) {
				require.Equal(t, expected, rgbaAt(got, x, y), append([]any{fmt.Sprintf("pixel (%d,%d)", x, y)}, msgAndArgs...)...)
			}
		}
	}
	require.True(t, painted, msgAndArgs...)
}

func TestOrdinarySVGsAreDrawnAsTheLibraryDrawsThem(t *testing.T) {
	documents := map[string][]byte{
		"shapes": []byte(svgOpen + `
			<!-- a comment -->
			<title>Shapes &amp; more</title><desc>with a description</desc>
			<metadata><creator xmlns="http://example.invalid/dc">someone</creator></metadata>
			<rect x="1" y="1" width="4" height="3" rx="0.5" fill="#0a0" stroke="navy" stroke-width="0.4"/>
			<circle cx="7" cy="3" r="2" fill="rgb(200,30,30)" opacity="0.6"/>
			<ellipse cx="3" cy="7" rx="2" ry="1" style="fill:#fc0;stroke:#000;stroke-width:0.2"/>
			<line x1="0" y1="10" x2="10" y2="0" stroke="purple" stroke-width="0.5" stroke-linecap="round"/>
			<polyline points="5,5 6,9 9,6" fill="none" stroke="teal" stroke-width="0.3" stroke-linejoin="round"/>
			<polygon points="8,8 9.5,8 9.5,9.5" fill="#333"/>
			<path d="M1 9 Q3 5 5 9 T9 9 C9 7 7 7 7 5 A2 2 0 0 1 3 5 Z" fill="none" stroke="#f0f" stroke-width="0.25" transform="translate(0.2 -0.5) rotate(3)"/>
		</svg>`),
		"dashes": svg(
			`<path d="M0 2H10" stroke="#000" stroke-width="0.5" stroke-dasharray="1 0.5"/>`,
			`<path d="M0 4H10" stroke="#000" stroke-width="0.5" stroke-dasharray="1.5" stroke-dashoffset="0.75"/>`,
			`<path d="M0 6H10M0 8H10" stroke="#00f" stroke-width="0.5" stroke-dasharray="2,1,0.5" stroke-dashoffset="1"/>`,
			`<circle cx="5" cy="5" r="4" fill="none" stroke="#f00" stroke-width="0.3" stroke-dasharray="0.7 0.3" stroke-linecap="round"/>`,
		),
		"gradients": svg(
			`<defs>`,
			`<linearGradient id="fade" x1="0" y1="0" x2="1" y2="0"><stop offset="0" stop-color="#f00"/><stop offset="0.5" stop-color="#0f0" stop-opacity="0.5"/><stop offset="1" stop-color="#00f"/><animate attributeName="x1" values="0;1"/></linearGradient>`,
			`<linearGradient id="longer" xlink:href="#fade" gradientTransform="rotate(90)"><stop offset="1" style="stop-color:#fff"/></linearGradient>`,
			`<radialGradient id="glow" cx="0.5" cy="0.5" r="0.5" spreadMethod="reflect"><stop offset="0" stop-color="white"/><stop offset="1" stop-color="black"/></radialGradient>`,
			`</defs>`,
			`<rect width="10" height="4" fill="url(#fade)"/>`,
			`<rect y="4" width="5" height="6" fill="url(#longer)" stroke="url(#glow)" stroke-width="0.6"/>`,
			`<circle cx="7.5" cy="7" r="2.4" fill="url(#glow)"/>`,
		),
		"style rules": svg(
			`<defs><style type="text/css"><![CDATA[`,
			`.st0{fill:#FF0000;stroke:#000000;stroke-width:0.3;}`,
			` .st1, .st2 { fill: none; stroke: #0000ff; stroke-width: 0.5; stroke-dasharray: 1 0.5 }`,
			`]]></style></defs>`,
			`<rect class="st0" x="1" y="1" width="4" height="4"/>`,
			`<circle class="st1" cx="7" cy="7" r="2"/>`,
			`<path class="st2" d="M0 9L9 0"/>`,
			`<rect class="unknown" x="6" y="1" width="3" height="2"/>`,
		),
		"repeated shapes": svg(
			`<defs>`,
			`<path id="glyph-a" d="M0 0L1 0L0.5 1Z"/>`,
			`<path id="glyph-b" d="M0 0H1V1H0Z" transform="scale(0.5)"/>`,
			`<g id="pair"><use xlink:href="#glyph-a"/><use href="#glyph-b" x="1.5"/></g>`,
			`<circle id="dot" r="0.4"/>`,
			`</defs>`,
			`<use xlink:href="#glyph-a" x="1" y="1" fill="#c00"/>`,
			`<use href="#glyph-b" x="4" y="1" fill="#0c0" transform="rotate(5)"/>`,
			`<g fill="#00c" transform="translate(1 4)"><use href="#pair"/><use href="#pair" x="4"/></g>`,
			`<use href="#dot" x="8" y="8"/><use href="#missing"/>`,
		),
		"prefixed names": []byte(`<?xml version="1.0" encoding="UTF-8"?>
			<s:svg xmlns:s="http://www.w3.org/2000/svg" xmlns:ink="http://example.invalid/ink" viewBox="0 0 10 10" ink:version="1">
			<s:g ink:label="layer &quot;one&quot;" fill="#080"><s:rect x="2" y="2" width="6" height="6" ink:note="a &lt; b"/></s:g>
			<s:path d="M0 0L10 10" stroke="#000" stroke-width="0.4"/>
			</s:svg>`),
		"unsupported content": svg(
			`<a xlink:href="http://example.invalid/"><rect width="3" height="3" fill="#a00"/></a>`,
			`<switch><g><rect x="4" width="3" height="3" fill="#0a0"/></g></switch>`,
			`<text x="1" y="9" font-size="3">not drawn <tspan dy="1">at all</tspan></text>`,
			`<image href="file:///etc/hosts" width="10" height="10"/>`,
			`<foreignObject width="10" height="10"><p>ignored</p></foreignObject>`,
			`<rect y="5" width="10" height="2" fill="#00a"/>`,
		),
	}
	for name, document := range documents {
		t.Run(name, func(t *testing.T) {
			src, err := Load(document, testLimits)
			require.NoError(t, err)
			for _, size := range []image.Point{{10, 10}, {64, 64}, {200, 120}} {
				got, err := src.Render(size)
				require.NoError(t, err)
				requireSamePixels(t, renderUnguarded(t, document, size), got, "size %v", size)
			}
		})
	}
}

func TestSVGTextIsLeftOutBeforeParsing(t *testing.T) {
	const depth = 20000
	nested := svg(`<text>`, strings.Repeat(`<tspan a="">`, depth), strings.Repeat(`</tspan>`, depth), `</text>`, `<rect width="10" height="10" fill="blue"/>`)
	var (
		src Source
		err error
	)
	allocated, _ := measured(func() { src, err = Load(nested, testLimits) })
	require.NoError(t, err)
	require.Less(t, allocated, uint64(64<<20))
	require.Equal(t, blue, rgbaAt(naturalRender(t, src), 5, 5))

	src, err = Load(svg(`<text x="0" y="8" font-size="8" fill="red">MMMM<tspan>MMMM</tspan></text><tspan>MMMM</tspan><textPath>MMMM</textPath>`), testLimits)
	require.NoError(t, err)
	img := naturalRender(t, src)
	for y := range 10 {
		for x := range 10 {
			require.Equal(t, color.RGBA{}, rgbaAt(img, x, y))
		}
	}
}

func TestSVGWhitespaceBetweenElementsCostsNothing(t *testing.T) {
	data := svg(`<g>`, strings.Repeat("\n\t<rect width=\"1\" height=\"1\"/>", 30000), "\n</g>")
	var err error
	allocated, took := measured(func() { _, err = Load(data, testLimits) })
	require.NoError(t, err)
	require.Less(t, allocated, uint64(256<<20))
	require.Less(t, took, 5*time.Second)
}

func TestSVGRepetitionByUseElementsIsWeighed(t *testing.T) {
	const copies = 1000
	wide := svg(`<defs><g id="a">`, strings.Repeat(`<path d="M0 0h1"/>`, copies), `</g></defs>`, strings.Repeat(`<use href="#a"/>`, copies))
	requireRejectedCheaply(t, wide, "svg is too large")

	var deep strings.Builder
	deep.WriteString(`<defs><path id="d0" d="M0 0h1"/>`)
	for level := 1; level <= 30; level++ {
		fmt.Fprintf(&deep, `<g id="d%d"><use href="#d%d"/><use xlink:href="#d%d"/></g>`, level, level-1, level-1)
	}
	deep.WriteString(`</defs><use href="#d30"/>`)
	requireRejectedCheaply(t, svg(deep.String()), "svg is too large")

	anonymous := svg(`<defs>`, strings.Repeat(`<path d="M0 0h1"/>`, copies), `</defs>`, strings.Repeat(`<use href="#"/>`, copies))
	requireRejectedCheaply(t, anonymous, "svg is too large")

	circular := svg(`<defs><g id="a"><use href="#b"/></g><g id="b"><use href="#a"/></g></defs><use href="#a"/>`)
	requireRejectedCheaply(t, circular, "refer to each other in a circle")

	unused := svg(`<defs><g id="a"><use href="#a"/></g></defs><rect width="10" height="10" fill="blue"/>`)
	src, err := Load(unused, testLimits)
	require.NoError(t, err)
	require.Equal(t, blue, rgbaAt(naturalRender(t, src), 5, 5))
}

func TestSVGWithManyRepeatedGlyphsIsAccepted(t *testing.T) {
	var body strings.Builder
	body.WriteString(`<defs>`)
	for glyph := range 80 {
		fmt.Fprintf(&body, `<path id="glyph-%d" d="M0 0 Q0.5 1 1 0 T2 0 L2 1 L0 1 Z" transform="scale(0.1)"/>`, glyph)
	}
	body.WriteString(`</defs>`)
	for i := range 5000 {
		fmt.Fprintf(&body, `<use xlink:href="#glyph-%d" x="%d.5" y="%d"/>`, i%80, i%10, i%9)
	}
	data := svg(body.String())
	src, err := Load(data, testLimits)
	require.NoError(t, err)
	img, err := src.Render(image.Pt(100, 100))
	require.NoError(t, err)
	requireSamePixels(t, renderUnguarded(t, data, image.Pt(100, 100)), img)
}

func TestSVGStyleRulesAreWeighed(t *testing.T) {
	const count = 3000
	pattern := strings.Repeat("1 ", count)
	applied := svg(`<style>.a{stroke-dasharray:`, pattern, `}</style>`, strings.Repeat(`<path class="a" d="M0 0h1"/>`, count))
	requireRejectedCheaply(t, applied, "svg is too large")

	repeated := svg(`<style>.a{stroke-dasharray:`, pattern, `}</style><defs><path id="p" class="a" d="M0 0h1"/></defs>`, strings.Repeat(`<use href="#p"/>`, count))
	requireRejectedCheaply(t, repeated, "svg is too large")

	var selectors, declarations strings.Builder
	for i := range count {
		fmt.Fprintf(&selectors, ".c%d,", i)
		fmt.Fprintf(&declarations, "k%d:v;", i)
	}
	table := svg(`<style>`, selectors.String(), `.z{`, declarations.String(), `}</style>`)
	requireRejectedCheaply(t, table, "svg is too large")
}

func TestSVGGradientStopsAreWeighed(t *testing.T) {
	const count = 3000
	copied := svg(`<linearGradient id="g">`, strings.Repeat(`<stop/>`, count), `</linearGradient>`, strings.Repeat(`<path fill="url(#g)" d="M0 0h1"/>`, count))
	requireRejectedCheaply(t, copied, "svg is too large")

	var chain strings.Builder
	chain.WriteString(`<linearGradient id="g0"><stop offset="0" stop-color="#000"/></linearGradient>`)
	for link := 1; link < count; link++ {
		fmt.Fprintf(&chain, `<linearGradient id="g%d" xlink:href="#g%d"><stop offset="0" stop-color="#fff"/></linearGradient>`, link, link-1)
	}
	inherited := svg(chain.String(), fmt.Sprintf(`<g fill="url(#g%d)">`, count-1), strings.Repeat(`<rect width="10" height="10"/>`, count), `</g>`)
	requireTooComplex(t, inherited, image.Pt(100, 100))
}

func TestSVGThatTheLibraryCannotReadIsRejected(t *testing.T) {
	data := svg(`<defs><g id="a"><path id="b" d="M0 0h1"/></g></defs>`, strings.Repeat(`<use href="#b"/>`, 3))

	src, err := Load(data, testLimits)

	require.ErrorIs(t, err, errs.ErrInvalidArgument)
	require.ErrorContains(t, err, "svg cannot be read")
	require.Nil(t, src)
}

func TestSVGDashPatternsAreBounded(t *testing.T) {
	rejected := map[string]string{
		`<path d="M0 5H10" stroke="#000" stroke-dasharray="` + strings.Repeat("1 ", maxDashes+1) + `"/>`:  "dash pattern has 33 lengths",
		`<path d="M0 5H10" stroke="#000" stroke-dasharray="1 -1"/>`:                                       "dash length -1 is outside",
		`<path d="M0 5H10" stroke="#000" stroke-dasharray="1 NaN"/>`:                                      "dash length NaN is outside",
		`<path d="M0 5H10" stroke="#000" stroke-dasharray="2 262145"/>`:                                   "dash length 262145 is outside",
		`<path d="M0 5H10" stroke="#000" stroke-dasharray="2 1" stroke-dashoffset="NaN"/>`:                "dash offset NaN is not a usable number",
		`<path d="M0 5H10" stroke="#000" stroke-dasharray="2 1" stroke-dashoffset="Inf"/>`:                "dash offset +Inf is not a usable number",
		`<g stroke-dasharray="1 -3"><path d="M0 5H10" stroke="#000"/></g>`:                                "dash length -3 is outside",
		`<style>.d{stroke-dasharray:5 -2}</style><path class="d" d="M0 5H10" stroke="#000"/>`:             "dash length -2 is outside",
		`<defs><path id="p" d="M0 5H10" stroke="#000" stroke-dasharray="-7"/></defs><use href="#p"/>`:     "dash length -7 is outside",
		`<path d="M0 5H10" stroke="#000" stroke-dasharray="` + strings.Repeat("0 ", maxDashes) + `1 1"/>`: "dash pattern has 34 lengths",
	}
	for body, message := range rejected {
		_, err := Load(svg(body), testLimits)
		require.ErrorIs(t, err, errs.ErrInvalidArgument, body)
		require.ErrorContains(t, err, message, body)
	}

	accepted := []string{
		`<path d="M0 5H10" stroke="#000" stroke-width="2" stroke-dasharray="` + strings.Repeat("1 ", maxDashes) + `"/>`,
		`<path d="M0 5H10" stroke="#000" stroke-width="2" stroke-dasharray="` + strings.Repeat("262144 ", maxDashes-1) + `" stroke-dashoffset="-16252927"/>`,
		`<path d="M0 5H10" stroke="#000" stroke-width="2" stroke-dasharray="0 0" stroke-dashoffset="NaN"/>`,
		`<path d="M0 5H10" stroke="#000" stroke-width="2" stroke-dasharray="none" stroke-dashoffset="5"/>`,
		`<path d="M0 5H10" stroke="#000" stroke-width="2" stroke-dashoffset="1e300"/>`,
	}
	for _, body := range accepted {
		src, err := Load(svg(body), testLimits)
		require.NoError(t, err, body)
		require.Equal(t, black, rgbaAt(naturalRender(t, src), 0, 5), body)
	}
}

func TestSVGDashOffsetIsTakenWithinOnePeriod(t *testing.T) {
	dashed := func(pattern, offset string) image.Image {
		src, err := Load(svg(`<path d="M0 5H10M0 8H10" fill="none" stroke="#000" stroke-width="2" stroke-dasharray="`+pattern+`" stroke-dashoffset="`+offset+`"/>`), testLimits)
		require.NoError(t, err)
		img, err := src.Render(image.Pt(100, 100))
		require.NoError(t, err)
		return img
	}
	for _, same := range []struct{ pattern, offset, as string }{
		{"4 2", "1000000000", "4"},
		{"4 2", "-2", "4"},
		{"4 2", "6", "0"},
		{"3", "1000000001", "5"},
		{"3", "-1", "5"},
		{"1 2 3", "13", "1"},
		{"1 2 3", "-600000011", "1"},
	} {
		requireSamePixels(t, dashed(same.pattern, same.as), dashed(same.pattern, same.offset), "pattern %q offset %s", same.pattern, same.offset)
	}

	src, err := Load(svg(`<path d="`, strings.Repeat(`M0 5h1`, 100000), `" stroke="#000" stroke-dasharray="0.016 5" stroke-dashoffset="30000000"/>`), testLimits)
	require.NoError(t, err)
	_, took := measured(func() { _, err = src.Render(image.Pt(10, 10)) })
	require.NoError(t, err)
	require.Less(t, took, 5*time.Second)
}

func TestSVGDrawingWorkIsBounded(t *testing.T) {
	documents := map[string][]byte{
		"tiny dashes on a long line":   svg(`<path d="M0 5H1000000" stroke="#000" stroke-dasharray="0.02"/>`),
		"shapes far above the picture": svg(strings.Repeat(`<path d="M0 -30000000L5 5L9 -30000000Z"/>`, 1000)),
		"shapes far beside it":         svg(strings.Repeat(`<path d="M-30000000 0L30000000 5L-30000000 9Z"/>`, 100)),
		"wild curves":                  svg(`<path d="M0 0`, strings.Repeat(`C9999999 -9999999 -9999999 9999999 5 5`, 100000), `" fill="none" stroke="#000"/>`),
		"round joins without end":      svg(`<path d="M0 0`, strings.Repeat(`l1 1l-1 -1`, 400000), `" fill="none" stroke="#000" stroke-width="3" stroke-linejoin="round"/>`),
		"paint over paint":             svg(strings.Repeat(`<rect width="10" height="10" fill="#123"/>`, 4*svgPaintsPerPixel)),
	}
	for name, data := range documents {
		t.Run(name, func(t *testing.T) {
			for _, size := range []image.Point{{64, 64}, {160, 100}} {
				requireTooComplex(t, data, size)
			}
		})
	}
}

func TestSVGDrawingBudgetGrowsWithThePicture(t *testing.T) {
	src, err := Load(svg(strings.Repeat(`<rect width="10" height="10" fill="#00f"/>`, svgPaintsPerPixel)), testLimits)
	require.NoError(t, err)
	for _, size := range []image.Point{{1, 1}, {16, 16}, {120, 80}} {
		img, err := src.Render(size)
		require.NoError(t, err, "size %v", size)
		require.Equal(t, blue, rgbaAt(img, size.X-1, size.Y-1))
	}
}

func TestSVGSourceStaysUsableAfterAFailedRender(t *testing.T) {
	src, err := Load(svg(strings.Repeat(`<rect width="10" height="10" fill="#00f"/>`, 2*svgPaintsPerPixel)), testLimits)
	require.NoError(t, err)

	for range 2 {
		img, err := src.Render(image.Pt(8, 8))
		require.NoError(t, err)
		require.Equal(t, blue, rgbaAt(img, 4, 4))
		_, err = src.Render(image.Pt(128, 128))
		require.ErrorIs(t, err, errs.ErrInvalidArgument)
	}
}

type svgWriter struct {
	strings.Builder
	random *rand.Rand
}

func (w *svgWriter) id() string {
	return fmt.Sprintf("i%d", w.random.IntN(8))
}

func (w *svgWriter) attributes() string {
	switch w.random.IntN(8) {
	case 0, 1, 2:
		return ` id="` + w.id() + `"`
	case 3:
		return ` id=""`
	}
	return ""
}

func (w *svgWriter) use() {
	target := w.id()
	if w.random.IntN(8) == 0 {
		target = ""
	}
	fmt.Fprintf(w, `<use%s href="#%s"/>`, w.attributes(), target)
}

func (w *svgWriter) element(depth int) {
	switch kind := w.random.IntN(14); {
	case kind < 4:
		fmt.Fprintf(w, `<path%s d="M0 0h1"/>`, w.attributes())
	case kind < 6 && depth < 4:
		fmt.Fprintf(w, `<g%s>`, w.attributes())
		w.elements(depth + 1)
		w.WriteString(`</g>`)
	case kind < 7 && depth < 4:
		fmt.Fprintf(w, `<defs%s>`, w.attributes())
		w.elements(depth + 1)
		w.WriteString(`</defs>`)
	case kind < 10:
		w.use()
	case kind < 11:
		fmt.Fprintf(w, `<linearGradient%s href="#%s">%s</linearGradient>`, w.attributes(), w.id(), strings.Repeat(`<stop/>`, w.random.IntN(4)))
	case kind < 12:
		fmt.Fprintf(w, `<unknown%s><rect width="1" height="1"/></unknown>`, w.attributes())
	default:
		fmt.Fprintf(w, `<rect%s width="1" height="1"/>`, w.attributes())
	}
}

func (w *svgWriter) elements(depth int) {
	for range w.random.IntN(6) {
		w.element(depth)
	}
}

func TestSVGWeightCoversWhatTheLibraryBuilds(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 13))
	read, repeated, circular, unreadable := 0, 0, 0, 0
	for range 6000 {
		w := &svgWriter{random: random}
		w.WriteString(`<defs>`)
		w.elements(1)
		w.elements(1)
		w.WriteString(`</defs>`)
		w.elements(0)
		for range random.IntN(3) {
			fmt.Fprintf(w, `<g>%s</g>`, strings.Repeat(fmt.Sprintf(`<use href="#%s"/>`, w.id()), 40))
		}
		clean, err := sanitizeSVG(svg(w.String()))
		require.NoError(t, err)
		weight, stops, err := weighSVG(clean)
		if err != nil {
			require.ErrorIs(t, err, errSVGCycle)
			circular++
			continue
		}
		icon, err := readSVG(clean)
		if err != nil {
			require.ErrorContains(t, err, "svg cannot be read")
			unreadable++
			continue
		}
		read++
		if len(icon.SVGPaths) > 4*(strings.Count(string(clean), "<path")+strings.Count(string(clean), "<rect")) {
			repeated++
		}
		require.LessOrEqual(t, int64(len(icon.SVGPaths))*elementWeight, weight, w.String())
		for id, gradient := range icon.Grads {
			require.LessOrEqual(t, int64(len(gradient.Stops)), stops, "gradient %q in %s", id, w.String())
		}
	}
	t.Logf("read %d, of which %d are mostly repetition; %d circular, %d unreadable", read, repeated, circular, unreadable)
	require.Greater(t, read, 4000)
	require.Greater(t, repeated, 400)
}
