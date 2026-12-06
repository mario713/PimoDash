package app

import (
	"image"
	"image/color"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/image/font/gofont/goregular"

	"github.com/mario713/pimodash/internal/assets"
	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/imaging"
)

func TestIdentifyAssetTellsImagesFromFonts(t *testing.T) {
	kind, mediaType, err := identifyAsset(solidPNG(t, image.Pt(4, 4), color.RGBA{A: 0xFF}))
	require.NoError(t, err)
	require.Equal(t, assets.KindImage, kind)
	require.Equal(t, "image/png", mediaType)

	kind, mediaType, err = identifyAsset([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 4"/>`))
	require.NoError(t, err)
	require.Equal(t, assets.KindImage, kind)
	require.Equal(t, "image/svg+xml", mediaType)

	kind, mediaType, err = identifyAsset(goregular.TTF)
	require.NoError(t, err)
	require.Equal(t, assets.KindFont, kind)
	require.Equal(t, "font/ttf", mediaType)

	for name, data := range map[string][]byte{"empty": nil, "text": []byte("plain text"), "junk": {0, 1, 2, 3, 4, 5, 6, 7}} {
		_, _, err := identifyAsset(data)
		require.ErrorIs(t, err, errs.ErrInvalidArgument, name)
	}
}

func TestAssetVerifierDecodesImagesWithinTheLimit(t *testing.T) {
	verify := assetVerifier(imaging.Limits{MaxPixels: 100})
	valid := solidPNG(t, image.Pt(10, 10), color.RGBA{A: 0xFF})

	require.NoError(t, verify(assets.KindImage, valid))
	require.ErrorIs(t, verify(assets.KindImage, valid[:len(valid)-20]), errs.ErrInvalidArgument)
	tooLarge := verify(assets.KindImage, solidPNG(t, image.Pt(11, 10), color.RGBA{A: 0xFF}))
	require.ErrorIs(t, tooLarge, errs.ErrInvalidArgument)
	require.ErrorContains(t, tooLarge, "exceeds the limit")
	require.NoError(t, verify(assets.KindFont, goregular.TTF))
}
