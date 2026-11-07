package imaging

import (
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/image/font/gofont/goregular"

	"github.com/mario713/pimodash/internal/errs"
)

func TestIdentifyRecognisesEveryLoadableFormat(t *testing.T) {
	img := solidImage(6, 4, red)
	cases := map[string]struct {
		data []byte
		want string
	}{
		"png":             {encodePNG(t, img), "image/png"},
		"jpeg":            {encodeJPEG(t, img), "image/jpeg"},
		"gif":             {encodeGIF(t, img), "image/gif"},
		"bmp":             {encodeBMP(t, img), "image/bmp"},
		"tiff":            {encodeTIFF(t, img), "image/tiff"},
		"webp":            {tinyWebP, "image/webp"},
		"svg":             {[]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 4"><rect width="4" height="4"/></svg>`), "image/svg+xml"},
		"svg with prolog": {[]byte("<?xml version=\"1.0\"?>\n<!-- drawing -->\n<svg viewBox=\"0 0 4 4\"/>"), "image/svg+xml"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			mediaType, err := Identify(tc.data)
			require.NoError(t, err)
			require.Equal(t, tc.want, mediaType)

			src, err := Load(tc.data, testLimits)
			require.NoError(t, err)
			require.Equal(t, mediaType, src.MediaType())
		})
	}
}

func TestIdentifyReadsOnlyTheHeader(t *testing.T) {
	valid := encodePNG(t, solidImage(8, 8, red))
	cases := map[string][]byte{
		"png without its last bytes":  valid[:len(valid)-20],
		"png larger than any limit":   pngHeaderOnly(65535, 65535),
		"svg with a body that is cut": []byte(`<svg viewBox="0 0 4 4"><rect>`),
		"svg without a size":          []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Identify(data)
			require.NoError(t, err)
		})
	}
}

func TestIdentifyRejectsWhatIsNotAnImage(t *testing.T) {
	valid := encodePNG(t, solidImage(8, 8, red))
	cases := map[string][]byte{
		"nil":                 nil,
		"empty":               {},
		"text":                []byte("just some text"),
		"binary junk":         {0x00, 0x01, 0x02, 0xFF, 0xFE, 0x10, 0x80},
		"png signature only":  valid[:8],
		"html":                []byte(`<html><body><p>hello</p></body></html>`),
		"svg not at the root": []byte(`<doc><svg viewBox="0 0 4 4"/></doc>`),
		"font":                goregular.TTF,
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			mediaType, err := Identify(data)
			require.ErrorIs(t, err, errs.ErrInvalidArgument)
			require.Empty(t, mediaType)
		})
	}
}
