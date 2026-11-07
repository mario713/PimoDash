package imaging

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEncodePNGRoundTripsPalettedFrames(t *testing.T) {
	frame := numberedFrame(4, 3)
	data, err := EncodePNG(frame)
	require.NoError(t, err)

	decoded, err := png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	paletted, ok := decoded.(*image.Paletted)
	require.True(t, ok)
	require.Equal(t, frame.Rect, paletted.Rect)
	require.Equal(t, rows(frame), rows(paletted))
	for i, c := range frame.Palette {
		require.Equal(t, c, paletted.Palette[i])
	}
}

func TestEncodePNGRoundTripsTrueColourImages(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	for y := range 3 {
		for x := range 4 {
			img.SetRGBA(x, y, patternColor(x, y))
		}
	}
	data, err := EncodePNG(img)
	require.NoError(t, err)

	decoded, err := png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	for y := range 3 {
		for x := range 4 {
			require.Equal(t, patternColor(x, y), rgbaAt(decoded, x, y))
		}
	}
}

func TestEncodePNGRejectsEmptyImages(t *testing.T) {
	_, err := EncodePNG(image.NewRGBA(image.Rectangle{}))
	require.Error(t, err)
}
