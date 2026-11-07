package imaging

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"runtime"
	"sync"
	"testing"

	disintegration "github.com/disintegration/imaging"
	"github.com/stretchr/testify/require"
	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"

	"github.com/mario713/pimodash/internal/errs"
)

var testLimits = Limits{MaxPixels: 1 << 20}

var (
	red    = color.RGBA{R: 0xFF, A: 0xFF}
	green  = color.RGBA{G: 0xFF, A: 0xFF}
	blue   = color.RGBA{B: 0xFF, A: 0xFF}
	yellow = color.RGBA{R: 0xFF, G: 0xFF, A: 0xFF}
	white  = color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	black  = color.RGBA{A: 0xFF}
)

var tinyWebP = []byte{
	0x52, 0x49, 0x46, 0x46, 0x32, 0x00, 0x00, 0x00, 0x57, 0x45, 0x42, 0x50,
	0x56, 0x50, 0x38, 0x4c, 0x26, 0x00, 0x00, 0x00, 0x2f, 0x02, 0x40, 0x00,
	0x00, 0x2f, 0x20, 0x10, 0x48, 0xda, 0x1f, 0x7a, 0x8d, 0xf9, 0x17, 0x10,
	0x14, 0xf9, 0x3f, 0xda, 0xfc, 0x07, 0xb2, 0x45, 0xc2, 0x06, 0x05, 0x69,
	0x1b, 0xb0, 0xb8, 0x7b, 0x4e, 0x16, 0xd1, 0xff, 0xb8, 0x16,
}

func patternColor(x, y int) color.RGBA {
	return color.RGBA{R: uint8(40 + x*60), G: uint8(20 + y*100), B: uint8(220 - x*30 - y*20), A: 0xFF}
}

func patternImage(width, height int) *image.Paletted {
	var palette color.Palette
	for y := range height {
		for x := range width {
			palette = append(palette, patternColor(x, y))
		}
	}
	img := image.NewPaletted(image.Rect(0, 0, width, height), palette)
	for i := range img.Pix {
		img.Pix[i] = uint8(i)
	}
	return img
}

func solidImage(width, height int, c color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	return img
}

func encodePNG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func encodeJPEG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}))
	return buf.Bytes()
}

func encodeGIF(t testing.TB, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, gif.Encode(&buf, img, nil))
	return buf.Bytes()
}

func encodeBMP(t testing.TB, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, bmp.Encode(&buf, img))
	return buf.Bytes()
}

func encodeTIFF(t testing.TB, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, tiff.Encode(&buf, img, nil))
	return buf.Bytes()
}

func rgbaAt(img image.Image, x, y int) color.RGBA {
	return color.RGBAModel.Convert(img.At(img.Bounds().Min.X+x, img.Bounds().Min.Y+y)).(color.RGBA)
}

func requireNear(t testing.TB, want, got color.RGBA, tolerance int, msgAndArgs ...any) {
	t.Helper()
	for _, pair := range [][2]uint8{{want.R, got.R}, {want.G, got.G}, {want.B, got.B}, {want.A, got.A}} {
		require.InDelta(t, int(pair[0]), int(pair[1]), float64(tolerance), msgAndArgs...)
	}
}

func naturalRender(t testing.TB, src Source) image.Image {
	t.Helper()
	img, err := src.Render(src.Size())
	require.NoError(t, err)
	require.Equal(t, image.Rectangle{Max: src.Size()}, img.Bounds())
	return img
}

func TestLoadLosslessRasterFormats(t *testing.T) {
	pattern := patternImage(4, 3)
	cases := []struct {
		name      string
		data      []byte
		mediaType string
	}{
		{"png", encodePNG(t, pattern), "image/png"},
		{"gif", encodeGIF(t, pattern), "image/gif"},
		{"bmp", encodeBMP(t, pattern), "image/bmp"},
		{"tiff", encodeTIFF(t, pattern), "image/tiff"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src, err := Load(tc.data, testLimits)
			require.NoError(t, err)
			require.Equal(t, tc.mediaType, src.MediaType())
			require.Equal(t, image.Pt(4, 3), src.Size())
			img := naturalRender(t, src)
			for y := range 3 {
				for x := range 4 {
					require.Equal(t, patternColor(x, y), rgbaAt(img, x, y), "pixel (%d,%d)", x, y)
				}
			}
		})
	}
}

func TestLoadJPEG(t *testing.T) {
	fill := color.RGBA{R: 200, G: 100, B: 50, A: 0xFF}
	src, err := Load(encodeJPEG(t, solidImage(16, 8, fill)), testLimits)
	require.NoError(t, err)
	require.Equal(t, "image/jpeg", src.MediaType())
	require.Equal(t, image.Pt(16, 8), src.Size())
	img := naturalRender(t, src)
	requireNear(t, fill, rgbaAt(img, 8, 4), 6)
}

func TestLoadWebP(t *testing.T) {
	src, err := Load(tinyWebP, testLimits)
	require.NoError(t, err)
	require.Equal(t, "image/webp", src.MediaType())
	require.Equal(t, image.Pt(3, 2), src.Size())
	img := naturalRender(t, src)
	want := [][]color.RGBA{{red, green, blue}, {white, black, yellow}}
	for y, row := range want {
		for x, c := range row {
			require.Equal(t, c, rgbaAt(img, x, y), "pixel (%d,%d)", x, y)
		}
	}
}

func TestLoadGIFUsesFirstFrame(t *testing.T) {
	palette := color.Palette{red, blue}
	first := image.NewPaletted(image.Rect(0, 0, 4, 4), palette)
	second := image.NewPaletted(image.Rect(0, 0, 4, 4), palette)
	for i := range second.Pix {
		second.Pix[i] = 1
	}
	var buf bytes.Buffer
	require.NoError(t, gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{first, second}, Delay: []int{10, 10}}))

	src, err := Load(buf.Bytes(), testLimits)
	require.NoError(t, err)
	require.Equal(t, red, rgbaAt(naturalRender(t, src), 2, 2))
}

func TestLoadGIFFrameWithOffsetIsMovedToOrigin(t *testing.T) {
	frame := image.NewPaletted(image.Rect(2, 1, 6, 4), color.Palette{green, blue})
	frame.SetColorIndex(2, 1, 1)
	var buf bytes.Buffer
	require.NoError(t, gif.EncodeAll(&buf, &gif.GIF{
		Image:  []*image.Paletted{frame},
		Delay:  []int{0},
		Config: image.Config{ColorModel: frame.Palette, Width: 8, Height: 6},
	}))

	src, err := Load(buf.Bytes(), testLimits)
	require.NoError(t, err)
	require.Equal(t, image.Pt(4, 3), src.Size())
	img := naturalRender(t, src)
	require.Equal(t, blue, rgbaAt(img, 0, 0))
	require.Equal(t, green, rgbaAt(img, 3, 2))
}

func jpegWithOrientation(t testing.TB, img image.Image, orientation byte) []byte {
	t.Helper()
	exif := []byte{
		'E', 'x', 'i', 'f', 0, 0,
		'M', 'M', 0, 42, 0, 0, 0, 8,
		0, 1,
		0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, orientation, 0, 0,
		0, 0, 0, 0,
	}
	length := len(exif) + 2
	encoded := encodeJPEG(t, img)
	out := []byte{0xFF, 0xD8, 0xFF, 0xE1, byte(length >> 8), byte(length)}
	out = append(out, exif...)
	return append(out, encoded[2:]...)
}

func TestLoadHonoursJPEGExifOrientation(t *testing.T) {
	r := color.RGBA{R: 220, G: 30, B: 30, A: 0xFF}
	g := color.RGBA{R: 30, G: 200, B: 30, A: 0xFF}
	b := color.RGBA{R: 30, G: 30, B: 220, A: 0xFF}
	y := color.RGBA{R: 220, G: 220, B: 30, A: 0xFF}
	stored := image.NewRGBA(image.Rect(0, 0, 48, 32))
	draw.Draw(stored, image.Rect(0, 0, 24, 16), image.NewUniform(r), image.Point{}, draw.Src)
	draw.Draw(stored, image.Rect(24, 0, 48, 16), image.NewUniform(g), image.Point{}, draw.Src)
	draw.Draw(stored, image.Rect(0, 16, 24, 32), image.NewUniform(b), image.Point{}, draw.Src)
	draw.Draw(stored, image.Rect(24, 16, 48, 32), image.NewUniform(y), image.Point{}, draw.Src)

	cases := []struct {
		orientation                                byte
		size                                       image.Point
		topLeft, topRight, bottomLeft, bottomRight color.RGBA
	}{
		{1, image.Pt(48, 32), r, g, b, y},
		{2, image.Pt(48, 32), g, r, y, b},
		{3, image.Pt(48, 32), y, b, g, r},
		{4, image.Pt(48, 32), b, y, r, g},
		{5, image.Pt(32, 48), r, b, g, y},
		{6, image.Pt(32, 48), b, r, y, g},
		{7, image.Pt(32, 48), y, g, b, r},
		{8, image.Pt(32, 48), g, y, r, b},
	}
	for _, tc := range cases {
		src, err := Load(jpegWithOrientation(t, stored, tc.orientation), testLimits)
		require.NoError(t, err)
		require.Equal(t, "image/jpeg", src.MediaType())
		require.Equal(t, tc.size, src.Size(), "orientation %d", tc.orientation)
		img := naturalRender(t, src)
		quarter := tc.size.Div(4)
		requireNear(t, tc.topLeft, rgbaAt(img, quarter.X, quarter.Y), 40, "orientation %d top left", tc.orientation)
		requireNear(t, tc.topRight, rgbaAt(img, 3*quarter.X, quarter.Y), 40, "orientation %d top right", tc.orientation)
		requireNear(t, tc.bottomLeft, rgbaAt(img, quarter.X, 3*quarter.Y), 40, "orientation %d bottom left", tc.orientation)
		requireNear(t, tc.bottomRight, rgbaAt(img, 3*quarter.X, 3*quarter.Y), 40, "orientation %d bottom right", tc.orientation)
	}
}

func pngHeaderOnly(width, height uint32) []byte {
	header := make([]byte, 17)
	copy(header, "IHDR")
	binary.BigEndian.PutUint32(header[4:], width)
	binary.BigEndian.PutUint32(header[8:], height)
	header[12] = 8
	header[13] = 2
	out := []byte("\x89PNG\r\n\x1a\n")
	out = binary.BigEndian.AppendUint32(out, 13)
	out = append(out, header...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(header))
}

func TestLoadRejectsOversizedImagesBeforeDecoding(t *testing.T) {
	for _, size := range [][2]uint32{{50000, 50000}, {65535, 65535}, {1025, 1024}} {
		_, err := Load(pngHeaderOnly(size[0], size[1]), testLimits)
		require.ErrorIs(t, err, errs.ErrInvalidArgument)
		require.ErrorContains(t, err, "exceeds the limit")
	}
}

func TestLoadLimitsTheLengthOfASide(t *testing.T) {
	limits := Limits{MaxPixels: 1 << 30}
	for _, size := range []image.Point{{maxSide + 1, 1}, {1, maxSide + 1}} {
		_, err := Load(encodePNG(t, image.NewGray(image.Rectangle{Max: size})), limits)
		require.ErrorIs(t, err, errs.ErrInvalidArgument)
		require.ErrorContains(t, err, "pixels per side")
	}
	for _, size := range []image.Point{{maxSide, 1}, {1, maxSide}} {
		src, err := Load(encodePNG(t, image.NewGray(image.Rectangle{Max: size})), limits)
		require.NoError(t, err)
		require.Equal(t, size, src.Size())
		_, err = src.Render(size.Add(image.Pt(1, 1)))
		require.ErrorIs(t, err, errs.ErrInvalidArgument)
		require.ErrorContains(t, err, "pixels per side")
	}
}

func TestLoadPixelLimitBoundary(t *testing.T) {
	data := encodePNG(t, solidImage(10, 10, red))
	_, err := Load(data, Limits{MaxPixels: 99})
	require.ErrorIs(t, err, errs.ErrInvalidArgument)
	_, err = Load(data, Limits{MaxPixels: 100})
	require.NoError(t, err)
}

func TestLoadRequiresPositivePixelLimit(t *testing.T) {
	data := encodePNG(t, solidImage(2, 2, red))
	for _, limit := range []int{0, -1} {
		_, err := Load(data, Limits{MaxPixels: limit})
		require.Error(t, err)
	}
}

func TestLoadRejectsInvalidInput(t *testing.T) {
	valid := encodePNG(t, solidImage(8, 8, red))
	cases := map[string][]byte{
		"nil":                    nil,
		"empty":                  {},
		"text":                   []byte("just some text"),
		"binary junk":            {0x00, 0x01, 0x02, 0xFF, 0xFE, 0x10, 0x80},
		"truncated png":          valid[:len(valid)-20],
		"png signature only":     valid[:8],
		"truncated jpeg":         encodeJPEG(t, solidImage(8, 8, red))[:40],
		"html":                   []byte(`<html><body><p>hello</p></body></html>`),
		"svg not at the root":    []byte(`<doc><svg viewBox="0 0 4 4"/></doc>`),
		"malformed svg":          []byte(`<svg viewBox="0 0 4 4"><rect></svg>`),
		"svg without size":       []byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect width="4" height="4"/></svg>`),
		"svg with zero width":    []byte(`<svg viewBox="0 0 0 10"/>`),
		"svg with negative size": []byte(`<svg viewBox="0 0 -5 10"/>`),
		"svg with relative size": []byte(`<svg width="100%" height="100%"/>`),
		"svg with huge size":     []byte(`<svg viewBox="0 0 1e300 1e300"/>`),
		"svg with invalid paint": []byte(`<svg viewBox="0 0 4 4"><rect width="4" height="4" fill="#12"/></svg>`),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			src, err := Load(data, testLimits)
			require.ErrorIs(t, err, errs.ErrInvalidArgument)
			require.Nil(t, src)
		})
	}
}

func TestRasterRenderResamplesToTheRequestedSize(t *testing.T) {
	fill := color.RGBA{R: 10, G: 120, B: 230, A: 0xFF}
	src, err := Load(encodePNG(t, solidImage(4, 4, fill)), testLimits)
	require.NoError(t, err)
	for _, size := range []image.Point{{8, 8}, {2, 2}, {9, 3}, {1, 1}, {4, 5}} {
		img, err := src.Render(size)
		require.NoError(t, err)
		require.Equal(t, image.Rectangle{Max: size}, img.Bounds())
		for y := range size.Y {
			for x := range size.X {
				requireNear(t, fill, rgbaAt(img, x, y), 1, "size %v pixel (%d,%d)", size, x, y)
			}
		}
	}
}

func TestRasterRenderAveragesWhenDownscaling(t *testing.T) {
	checker := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			if (x+y)%2 == 0 {
				checker.SetRGBA(x, y, white)
			} else {
				checker.SetRGBA(x, y, black)
			}
		}
	}
	src, err := Load(encodePNG(t, checker), testLimits)
	require.NoError(t, err)
	img, err := src.Render(image.Pt(2, 2))
	require.NoError(t, err)
	requireNear(t, color.RGBA{R: 128, G: 128, B: 128, A: 0xFF}, rgbaAt(img, 0, 0), 24)
}

func TestRasterRenderOfAThinImageNeedsLittleMemory(t *testing.T) {
	fill := color.RGBA{R: 10, G: 120, B: 230, A: 0xFF}
	limits := Limits{MaxPixels: 1 << 24}
	for _, tc := range []struct{ source, target image.Point }{
		{image.Pt(1, 20000), image.Pt(800, 480)},
		{image.Pt(20000, 1), image.Pt(480, 800)},
		{image.Pt(800, 2), image.Pt(2, 20000)},
		{image.Pt(2, 800), image.Pt(20000, 2)},
	} {
		src, err := Load(encodePNG(t, solidImage(tc.source.X, tc.source.Y, fill)), limits)
		require.NoError(t, err)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)

		img, err := src.Render(tc.target)

		runtime.ReadMemStats(&after)
		require.NoError(t, err)
		require.Equal(t, image.Rectangle{Max: tc.target}, img.Bounds())
		pixels := max(tc.source.X*tc.source.Y, tc.target.X*tc.target.Y)
		side := max(tc.source.X, tc.source.Y, tc.target.X, tc.target.Y)
		require.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(32*pixels+512*side), "%v to %v", tc.source, tc.target)
		for _, at := range []image.Point{{}, {tc.target.X / 2, tc.target.Y / 2}, tc.target.Sub(image.Pt(1, 1))} {
			requireNear(t, fill, rgbaAt(img, at.X, at.Y), 1, "%v to %v at %v", tc.source, tc.target, at)
		}
	}
}

func TestRasterRenderInTwoStepsMatchesResizingAtOnce(t *testing.T) {
	pattern := image.NewRGBA(image.Rect(0, 0, 31, 17))
	for y := range 17 {
		for x := range 31 {
			pattern.SetRGBA(x, y, color.RGBA{R: uint8(8 + x*8), G: uint8(8 + y*15), B: uint8(8 + (x+y)*5), A: 0xFF})
		}
	}
	src, err := Load(encodePNG(t, pattern), testLimits)
	require.NoError(t, err)
	for _, size := range []image.Point{{64, 9}, {9, 64}, {64, 64}, {5, 5}, {31, 40}, {12, 17}} {
		want := disintegration.Resize(pattern, size.X, size.Y, disintegration.Lanczos)

		got, err := src.Render(size)

		require.NoError(t, err)
		for y := range size.Y {
			for x := range size.X {
				requireNear(t, rgbaAt(want, x, y), rgbaAt(got, x, y), 2, "size %v pixel (%d,%d)", size, x, y)
			}
		}
	}
}

func TestRenderIsRepeatable(t *testing.T) {
	sources := map[string][]byte{
		"png": encodePNG(t, patternImage(4, 3)),
		"svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 3"><circle cx="2" cy="1.5" r="1" fill="#0a0"/></svg>`),
	}
	for name, data := range sources {
		t.Run(name, func(t *testing.T) {
			src, err := Load(data, testLimits)
			require.NoError(t, err)
			for _, size := range []image.Point{src.Size(), {16, 12}} {
				first, err := src.Render(size)
				require.NoError(t, err)
				second, err := src.Render(size)
				require.NoError(t, err)
				for y := range size.Y {
					for x := range size.X {
						require.Equal(t, rgbaAt(first, x, y), rgbaAt(second, x, y))
					}
				}
			}
		})
	}
}

func TestRenderRejectsInvalidSizes(t *testing.T) {
	limits := Limits{MaxPixels: 100}
	sources := map[string][]byte{
		"png": encodePNG(t, solidImage(4, 4, red)),
		"svg": []byte(`<svg viewBox="0 0 4 4"><rect width="4" height="4"/></svg>`),
	}
	for name, data := range sources {
		t.Run(name, func(t *testing.T) {
			src, err := Load(data, limits)
			require.NoError(t, err)
			for _, size := range []image.Point{{0, 4}, {4, 0}, {-1, 4}, {4, -4}, {11, 10}, {101, 1}, {math.MaxInt32, math.MaxInt32}} {
				img, err := src.Render(size)
				require.ErrorIs(t, err, errs.ErrInvalidArgument, "size %v", size)
				require.Nil(t, img)
			}
			_, err = src.Render(image.Pt(10, 10))
			require.NoError(t, err)
		})
	}
}

func TestLoadSVGSize(t *testing.T) {
	cases := map[string]image.Point{
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 12"/>`:                       {24, 12},
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24.2 9.5"/>`:                    {25, 10},
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 0.3 0.2"/>`:                     {1, 1},
		`<svg xmlns="http://www.w3.org/2000/svg" width="30" height="20"/>`:                    {30, 20},
		`<svg xmlns="http://www.w3.org/2000/svg" width="30px" height="20px"/>`:                {30, 20},
		`<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" viewBox="5 5 16 8"/>`: {16, 8},
	}
	for data, want := range cases {
		src, err := Load([]byte(data), testLimits)
		require.NoError(t, err, data)
		require.Equal(t, "image/svg+xml", src.MediaType())
		require.Equal(t, want, src.Size(), data)
	}
}

func TestLoadSVGWithPrologAndDeclaredEncoding(t *testing.T) {
	data := "<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?>\n" +
		"<!DOCTYPE svg PUBLIC \"-//W3C//DTD SVG 1.1//EN\" \"http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd\">\n" +
		"<!-- caf\xe9 -->\n" +
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8"><rect width="8" height="8" fill="blue"/></svg>`
	src, err := Load([]byte(data), testLimits)
	require.NoError(t, err)
	require.Equal(t, image.Pt(8, 8), src.Size())
	require.Equal(t, blue, rgbaAt(naturalRender(t, src), 4, 4))
}

func TestSVGRendersAtTheRequestedSizeOnTransparentBackground(t *testing.T) {
	src, err := Load([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect x="0" y="0" width="5" height="10" fill="#ff0000"/></svg>`), testLimits)
	require.NoError(t, err)
	img, err := src.Render(image.Pt(40, 20))
	require.NoError(t, err)
	require.Equal(t, image.Rect(0, 0, 40, 20), img.Bounds())
	for y := range 20 {
		for x := range 40 {
			if x < 20 {
				require.Equal(t, red, rgbaAt(img, x, y), "pixel (%d,%d)", x, y)
			} else {
				require.Equal(t, color.RGBA{}, rgbaAt(img, x, y), "pixel (%d,%d)", x, y)
			}
		}
	}
}

func TestSVGViewBoxOriginIsMappedToTheImageOrigin(t *testing.T) {
	src, err := Load([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="10 20 10 10"><rect x="12" y="22" width="6" height="6" fill="blue"/></svg>`), testLimits)
	require.NoError(t, err)
	img, err := src.Render(image.Pt(100, 100))
	require.NoError(t, err)
	for _, inside := range []image.Point{{20, 20}, {79, 79}, {50, 50}} {
		require.Equal(t, blue, rgbaAt(img, inside.X, inside.Y), "pixel %v", inside)
	}
	for _, outside := range []image.Point{{19, 50}, {80, 50}, {50, 19}, {50, 80}, {0, 0}, {99, 99}} {
		require.Equal(t, color.RGBA{}, rgbaAt(img, outside.X, outside.Y), "pixel %v", outside)
	}
}

func TestSVGShapesReachingOutsideTheViewBoxAreClipped(t *testing.T) {
	shapes := `<circle cx="3" cy="2" r="11" fill="#000"/><path d="M-30 25 L 18 -14 L 26 31 Z" fill="none" stroke="#f00" stroke-width="3"/><rect x="-5" y="12" width="14" height="30" rx="4" fill="#00f"/>`
	clipped, err := Load([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20">`+shapes+`</svg>`), testLimits)
	require.NoError(t, err)
	whole, err := Load([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="-40 -40 80 80">`+shapes+`</svg>`), testLimits)
	require.NoError(t, err)

	part, err := clipped.Render(image.Pt(60, 60))
	require.NoError(t, err)
	full, err := whole.Render(image.Pt(240, 240))
	require.NoError(t, err)

	require.Equal(t, black, rgbaAt(part, 18, 18))
	require.Equal(t, blue, rgbaAt(part, 10, 50))
	require.Equal(t, red, rgbaAt(part, 0, 2))
	for y := range 60 {
		for x := range 60 {
			requireNear(t, rgbaAt(full, x+120, y+120), rgbaAt(part, x, y), 2, "pixel (%d,%d)", x, y)
		}
	}
}

func opaqueRowsInColumn(img image.Image, x int) int {
	count := 0
	for y := range img.Bounds().Dy() {
		if rgbaAt(img, x, y).A == 0xFF {
			count++
		}
	}
	return count
}

func TestSVGStrokeWidthScalesWithTheRenderSize(t *testing.T) {
	plain := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><line x1="0" y1="5" x2="10" y2="5" stroke="black" stroke-width="2"/></svg>`
	grouped := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><g transform="scale(2)"><line x1="0" y1="2.5" x2="5" y2="2.5" stroke="black" stroke-width="1"/></g></svg>`
	for _, data := range []string{plain, grouped} {
		src, err := Load([]byte(data), testLimits)
		require.NoError(t, err)
		for size, want := range map[image.Point]int{{10, 10}: 2, {100, 100}: 20, {200, 100}: 20, {100, 200}: 40} {
			img, err := src.Render(size)
			require.NoError(t, err)
			require.Equal(t, want, opaqueRowsInColumn(img, size.X/2), "size %v", size)
		}
	}
}

func TestSVGIgnoresExternalReferencesAndUnsupportedElements(t *testing.T) {
	data := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 10 10">
		<image href="file:///etc/hosts" width="10" height="10"/>
		<image xlink:href="http://example.invalid/picture.png" width="10" height="10"/>
		<use href="http://example.invalid/shapes.svg#shape"/>
		<use xlink:href="file:///etc/hosts#shape"/>
		<foreignObject width="10" height="10"><p>ignored</p></foreignObject>
		<text x="1" y="9">ignored</text>
		<rect x="0" y="0" width="2" height="2" fill="#00ff00"/>
	</svg>`
	src, err := Load([]byte(data), testLimits)
	require.NoError(t, err)
	img := naturalRender(t, src)
	for y := range 10 {
		for x := range 10 {
			if x < 2 && y < 2 {
				require.Equal(t, green, rgbaAt(img, x, y))
			} else {
				require.Equal(t, color.RGBA{}, rgbaAt(img, x, y), "pixel (%d,%d)", x, y)
			}
		}
	}
}

func TestSVGRenderIsSafeForConcurrentUse(t *testing.T) {
	data := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10">
		<defs><linearGradient id="fade" x1="0" y1="0" x2="1" y2="0">
			<stop offset="1" stop-color="#0000ff"/><stop offset="0" stop-color="#ff0000"/><stop offset="0.5" stop-color="#00ff00"/>
		</linearGradient></defs>
		<rect width="10" height="10" fill="url(#fade)"/>
	</svg>`
	src, err := Load([]byte(data), testLimits)
	require.NoError(t, err)
	sizes := []image.Point{{20, 20}, {40, 10}, {10, 40}, {32, 32}}
	results := make([][]image.Image, 4)
	var wg sync.WaitGroup
	for worker := range results {
		results[worker] = make([]image.Image, len(sizes))
		wg.Go(func() {
			for i, size := range sizes {
				img, err := src.Render(size)
				if err == nil {
					results[worker][i] = img
				}
			}
		})
	}
	wg.Wait()
	for i, size := range sizes {
		want := results[0][i]
		require.NotNil(t, want)
		requireNear(t, red, rgbaAt(want, 0, size.Y/2), 40)
		requireNear(t, blue, rgbaAt(want, size.X-1, size.Y/2), 40)
		for worker := 1; worker < len(results); worker++ {
			require.Equal(t, want, results[worker][i])
		}
	}
}

func FuzzLoad(f *testing.F) {
	pattern := patternImage(4, 3)
	f.Add(encodePNG(f, pattern))
	f.Add(encodeGIF(f, pattern))
	f.Add(encodeBMP(f, pattern))
	f.Add(encodeTIFF(f, pattern))
	f.Add(encodeJPEG(f, solidImage(8, 8, red)))
	f.Add(jpegWithOrientation(f, solidImage(8, 4, red), 6))
	f.Add(tinyWebP)
	f.Add([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><path d="M1 1 L9 1 Q9 9 1 9 Z" fill="#f00" stroke="blue" stroke-width="0.5" stroke-dasharray="1 2"/></svg>`))
	f.Add([]byte(`<svg width="8" height="8"><defs><radialGradient id="g"><stop offset="0" stop-color="red"/><stop offset="1" stop-color="rgb(0,0,255)"/></radialGradient><circle id="c" cx="4" cy="4" r="3"/></defs><use href="#c" fill="url(#g)" transform="rotate(10) translate(1 1)"/><text x="1" y="2">t</text></svg>`))
	f.Add([]byte(`<svg viewBox="0 0 8 8"><style>.a,.b{fill:#00f;stroke-dasharray:1 2}</style><defs><g id="a"><path id="b" class="a" d="M0 0h1"/><use href="#c"/></g><linearGradient id="g" href="#h"><stop/><g/></linearGradient></defs><use href="#a"/><use href="#b"/><use href="#"/><text><tspan a="">t</tspan></text><path class="b" fill="url(#g)" stroke="#000" stroke-dashoffset="-1e9" d="M0 -1e7C1e7 0 0 1e7 4 4"/></svg>`))
	f.Add([]byte("not an image"))
	f.Fuzz(func(t *testing.T, data []byte) {
		src, err := Load(data, Limits{MaxPixels: 1 << 16})
		if err != nil {
			require.ErrorIs(t, err, errs.ErrInvalidArgument)
			return
		}
		size := src.Size()
		require.Positive(t, size.X)
		require.Positive(t, size.Y)
		img, err := src.Render(image.Pt(16, 16))
		if err != nil {
			require.ErrorIs(t, err, errs.ErrInvalidArgument)
			return
		}
		require.Equal(t, image.Rect(0, 0, 16, 16), img.Bounds())
	})
}
