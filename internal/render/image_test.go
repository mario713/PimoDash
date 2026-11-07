package render

import (
	"context"
	"image"
	"image/color"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/imaging"
)

var tileLegend = map[color.RGBA]byte{white: '.', red: 'r', blue: 'b', yellow: 'y', black: '#'}

func TestImageCoversTheWholeCanvasByDefault(t *testing.T) {
	r := &resolver{images: map[string]imaging.Source{"tile": tile(t)}}
	c := NewCanvas(image.Pt(4, 4))

	require.NoError(t, c.Draw(context.Background(), []Op{
		Fill{Paint: paint(black)},
		Image{Source: ImageRef{AssetID: "tile"}, Fit: imaging.FitStretch},
	}, false, r))

	require.Equal(t, []ImageRef{{AssetID: "tile"}}, r.imageRefs)
	require.Equal(t, []string{
		"rrbb",
		"rrbb",
		"yy##",
		"yy##",
	}, picture(c.Snapshot(), tileLegend))
}

func TestImageIsPlacedInsideItsDestination(t *testing.T) {
	r := &resolver{images: map[string]imaging.Source{"tile": tile(t)}}
	tests := []struct {
		name string
		dest image.Rectangle
		fit  imaging.Fit
		want []string
	}{
		{"exact destination", image.Rect(2, 1, 6, 5), imaging.FitStretch, []string{
			"........",
			"..rrbb..",
			"..rrbb..",
			"..yy....",
			"..yy....",
			"........",
		}},
		{"natural size is centred", image.Rect(0, 0, 8, 6), imaging.FitNone, []string{
			"........",
			"..rrbb..",
			"..rrbb..",
			"..yy....",
			"..yy....",
			"........",
		}},
		{"contained in a wide destination", image.Rect(0, 1, 8, 5), imaging.FitContain, []string{
			"........",
			"..rrbb..",
			"..rrbb..",
			"..yy....",
			"..yy....",
			"........",
		}},
		{"clipped by the destination", image.Rect(3, 2, 5, 4), imaging.FitNone, []string{
			"........",
			"........",
			"...rb...",
			"...y....",
			"........",
			"........",
		}},
		{"clipped by the canvas", image.Rect(6, 4, 10, 8), imaging.FitStretch, []string{
			"........",
			"........",
			"........",
			"........",
			"......rr",
			"......rr",
		}},
		{"outside the canvas", image.Rect(20, 20, 24, 24), imaging.FitStretch, []string{
			"........",
			"........",
			"........",
			"........",
			"........",
			"........",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, antialias := range []bool{false, true} {
				c := NewCanvas(image.Pt(8, 6))

				require.NoError(t, c.Draw(context.Background(), []Op{Image{Source: ImageRef{AssetID: "tile"}, Dest: &tt.dest, Fit: tt.fit}}, antialias, r))

				require.Equal(t, tt.want, picture(c.Snapshot(), tileLegend))
			}
		})
	}
}

func TestImageReferenceReachesTheResolverUnchanged(t *testing.T) {
	r := &resolver{images: map[string]imaging.Source{"": tile(t)}}
	ref := ImageRef{Data: []byte{1, 2, 3}}
	c := NewCanvas(image.Pt(4, 4))

	require.NoError(t, c.Draw(context.Background(), []Op{Image{Source: ref, Fit: imaging.FitCover}}, false, r))

	require.Equal(t, []ImageRef{ref}, r.imageRefs)
}

func TestImageScalesToItsDestination(t *testing.T) {
	solid := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i := range solid.Pix {
		solid.Pix[i] = []uint8{0, 0, 0xFF, 0xFF}[i%4]
	}
	r := &resolver{images: map[string]imaging.Source{"blue": source(t, solid)}}
	tests := []struct {
		name string
		fit  imaging.Fit
		want image.Rectangle
	}{
		{"contain", imaging.FitContain, image.Rect(0, 5, 30, 25)},
		{"cover", imaging.FitCover, image.Rect(0, 0, 30, 30)},
		{"stretch", imaging.FitStretch, image.Rect(0, 0, 30, 30)},
		{"none", imaging.FitNone, image.Rect(13, 14, 16, 16)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewCanvas(image.Pt(30, 30))

			require.NoError(t, c.Draw(context.Background(), []Op{Image{Source: ImageRef{AssetID: "blue"}, Fit: tt.fit}}, false, r))

			img := c.Snapshot()
			require.Equal(t, tt.want, inkBounds(img))
			requireSolid(t, img, tt.want, blue)
		})
	}
}
