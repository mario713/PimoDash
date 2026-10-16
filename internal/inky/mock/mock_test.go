package mock

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/inky"
)

func spec(t *testing.T) inky.Spec {
	t.Helper()
	s, ok := inky.SpecByModel(inky.ModelImpression73Spectra)
	require.True(t, ok)
	return s
}

func solid(s inky.Spec, ink inky.Ink) *image.Paletted {
	frame := image.NewPaletted(s.Bounds(), s.NominalPalette())
	idx, _ := s.InkIndex(ink)
	for i := range frame.Pix {
		frame.Pix[i] = idx
	}
	return frame
}

func TestShowWritesLatestFrame(t *testing.T) {
	s := spec(t)
	dir := filepath.Join(t.TempDir(), "frames")
	d, err := NewDriver(s, dir)
	require.NoError(t, err)

	opts := inky.ShowOptions{Speed: inky.SpeedNormal, Border: inky.InkWhite}
	require.NoError(t, d.Show(context.Background(), solid(s, inky.InkRed), opts))
	require.Equal(t, 1, d.Shows())

	f, err := os.Open(filepath.Join(dir, FrameFile))
	require.NoError(t, err)
	defer f.Close()
	img, err := png.Decode(f)
	require.NoError(t, err)
	require.Equal(t, s.Bounds(), img.Bounds())
	r, g, b, _ := img.At(400, 240).RGBA()
	require.Equal(t, [3]uint32{0xFFFF, 0, 0}, [3]uint32{r, g, b})

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

func TestPartialShowOnlyChangesTheRegion(t *testing.T) {
	s := spec(t)
	d, err := NewDriver(s, "")
	require.NoError(t, err)
	region := image.Rect(100, 50, 200, 150)

	opts := inky.ShowOptions{Speed: inky.SpeedFast, Border: inky.InkBlack, Region: &region}
	require.NoError(t, d.Show(context.Background(), solid(s, inky.InkBlue), opts))

	screen := d.Screen()
	blue, _ := s.InkIndex(inky.InkBlue)
	white, _ := s.InkIndex(inky.InkWhite)
	require.Equal(t, blue, screen.ColorIndexAt(100, 50))
	require.Equal(t, blue, screen.ColorIndexAt(199, 149))
	require.Equal(t, white, screen.ColorIndexAt(99, 50))
	require.Equal(t, white, screen.ColorIndexAt(200, 149))
}

func TestShowKeepsInkIndicesWhateverPaletteTheFrameCarries(t *testing.T) {
	s := spec(t)
	d, err := NewDriver(s, "")
	require.NoError(t, err)
	opts := inky.ShowOptions{Speed: inky.SpeedNormal, Border: inky.InkWhite}

	for _, palette := range []color.Palette{s.BlendedPalette(1), s.BlendedPalette(0.5), nil} {
		frame := image.NewPaletted(s.Bounds(), palette)
		for i := range frame.Pix {
			frame.Pix[i] = uint8(i % len(s.Palette))
		}
		require.NoError(t, d.Show(context.Background(), frame, opts))
		screen := d.Screen()
		require.Equal(t, frame.Pix, screen.Pix)
		require.Equal(t, s.NominalPalette(), screen.Palette)
	}
}

func TestShowRejectsBadInput(t *testing.T) {
	s := spec(t)
	d, err := NewDriver(s, "")
	require.NoError(t, err)
	ok := inky.ShowOptions{Speed: inky.SpeedNormal, Border: inky.InkWhite}

	wrong := image.NewPaletted(image.Rect(0, 0, 10, 10), s.NominalPalette())
	require.Error(t, d.Show(context.Background(), wrong, ok))
	require.Error(t, d.Show(context.Background(), solid(s, inky.InkRed), inky.ShowOptions{Speed: inky.SpeedNormal, Border: inky.InkOrange}))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, d.Show(ctx, solid(s, inky.InkRed), ok), context.Canceled)
	require.Zero(t, d.Shows())
}

func TestLEDAndButton(t *testing.T) {
	led := NewLED(slog.New(slog.DiscardHandler))
	require.NoError(t, led.Set(true))
	require.True(t, led.On())
	require.NoError(t, led.Set(false))
	require.False(t, led.On())

	var b Button
	level, err := b.Read()
	require.NoError(t, err)
	require.True(t, level)
	start := time.Now()
	require.False(t, b.WaitForEdge(20*time.Millisecond))
	require.GreaterOrEqual(t, time.Since(start), 20*time.Millisecond)
}
