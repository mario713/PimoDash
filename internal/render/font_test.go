package render

import (
	"context"
	"image"
	"os"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"

	"github.com/mario713/pimodash/internal/errs"
)

func TestBuiltinFontsLoadAndRender(t *testing.T) {
	seen := map[string]BuiltinFont{}
	for builtin := FontRegular; builtin <= FontMonoBold; builtin++ {
		typeface, err := Builtin(builtin)
		require.NoError(t, err)
		require.Equal(t, "font/ttf", typeface.MediaType())

		op := label("Hamburgefonstiv 123", image.Pt(4, 4), HAlignLeft, VAlignTop)
		op.Font = FontRef{Builtin: builtin}
		img := render(t, image.Pt(260, 32), false, op)

		require.Greater(t, colours(img)[black], 200)
		previous, duplicate := seen[string(img.Pix)]
		require.False(t, duplicate, "font %d renders like font %d", builtin, previous)
		seen[string(img.Pix)] = builtin
	}
}

func TestBuiltinRejectsUnknownFonts(t *testing.T) {
	for _, builtin := range []BuiltinFont{0, FontMonoBold + 1, 255} {
		typeface, err := Builtin(builtin)

		require.ErrorIs(t, err, errs.ErrInvalidArgument)
		require.Nil(t, typeface)
	}
}

func TestParseFontAcceptsTrueTypeAndOpenType(t *testing.T) {
	trueType, err := ParseFont(goregular.TTF)
	require.NoError(t, err)
	require.Equal(t, "font/ttf", trueType.MediaType())

	data, err := os.ReadFile("testdata/cff.otf")
	require.NoError(t, err)
	openType, err := ParseFont(data)
	require.NoError(t, err)
	require.Equal(t, "font/otf", openType.MediaType())

	op := label("01Q", image.Pt(4, 4), HAlignLeft, VAlignTop)
	op.Font, op.Size = FontRef{AssetID: "cff.otf"}, 40
	for _, antialias := range []bool{false, true} {
		c := NewCanvas(image.Pt(120, 60))
		require.NoError(t, c.Draw(context.Background(), []Op{op}, antialias, &resolver{fonts: map[string]*Font{"cff.otf": openType}}))

		ink := inkBounds(c.Snapshot())
		require.Greater(t, ink.Dx(), 40)
		require.Greater(t, ink.Dy(), 15)
	}
}

func TestParseFontRejectsInvalidData(t *testing.T) {
	collection := append([]byte("ttcf\x00\x01\x00\x00\x00\x00\x00\x01\x00\x00\x00\x10"), goregular.TTF...)
	tests := map[string][]byte{
		"nil":        nil,
		"empty":      {},
		"junk":       []byte("this is not a font file at all, just some text"),
		"truncated":  goregular.TTF[:200],
		"header":     goregular.TTF[:12],
		"collection": collection,
		"png":        {0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n', 0, 0, 0, 13},
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			typeface, err := ParseFont(data)

			require.ErrorIs(t, err, errs.ErrInvalidArgument)
			require.Nil(t, typeface)
		})
	}
}

func TestParseFontCopiesItsInput(t *testing.T) {
	data := append([]byte(nil), gobold.TTF...)
	typeface, err := ParseFont(data)
	require.NoError(t, err)
	op := label("Stable", image.Pt(4, 4), HAlignLeft, VAlignTop)
	op.Font = FontRef{AssetID: "bold"}
	draw := func() *image.RGBA {
		c := NewCanvas(image.Pt(120, 32))
		require.NoError(t, c.Draw(context.Background(), []Op{op}, true, &resolver{fonts: map[string]*Font{"bold": typeface}}))
		return c.Snapshot()
	}
	before := draw()

	clear(data)

	require.Equal(t, before.Pix, draw().Pix)
}

func TestFontIsSafeForConcurrentUse(t *testing.T) {
	typeface, err := ParseFont(goregular.TTF)
	require.NoError(t, err)
	op := label("Concurrent glyphs\nacross goroutines", image.Pt(100, 30), HAlignCenter, VAlignMiddle)
	op.Font = FontRef{AssetID: "shared"}
	draw := func() ([]uint8, error) {
		c := NewCanvas(image.Pt(200, 60))
		err := c.Draw(context.Background(), []Op{op}, true, &resolver{fonts: map[string]*Font{"shared": typeface}})
		return c.Snapshot().Pix, err
	}
	want, err := draw()
	require.NoError(t, err)

	const workers = 8
	results := make([][]uint8, workers)
	failures := make([]error, workers)
	var wg sync.WaitGroup
	for worker := range workers {
		wg.Go(func() {
			for range 20 {
				results[worker], failures[worker] = draw()
			}
		})
	}
	wg.Wait()

	for worker := range workers {
		require.NoError(t, failures[worker])
		require.Equal(t, want, results[worker])
	}
}
