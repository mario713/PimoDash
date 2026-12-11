package imaging

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"os"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/inky"
)

var ditherMethods = map[string]Dither{
	"floyd-steinberg": DitherFloydSteinberg,
	"atkinson":        DitherAtkinson,
	"bayer":           DitherBayer,
	"none":            DitherNone,
}

func specFor(t testing.TB, model string) inky.Spec {
	t.Helper()
	spec, ok := inky.SpecByModel(model)
	require.True(t, ok)
	return spec
}

func inkIndex(t testing.TB, spec inky.Spec, ink inky.Ink) uint8 {
	t.Helper()
	index, ok := spec.InkIndex(ink)
	require.True(t, ok)
	return index
}

func noisyGradient(width, height int) *image.RGBA {
	random := rand.New(rand.NewPCG(1, 2))
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x*255/width + random.IntN(64)) % 256),
				G: uint8((y*255/height + random.IntN(64)) % 256),
				B: uint8(random.IntN(256)),
				A: 0xFF,
			})
		}
	}
	return img
}

func fillRect(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

func indexCounts(frame *image.Paletted) map[uint8]int {
	counts := map[uint8]int{}
	for _, index := range frame.Pix {
		counts[index]++
	}
	return counts
}

func mostUsedInk(counts map[uint8]int) uint8 {
	var best uint8
	for index, count := range counts {
		if count > counts[best] {
			best = index
		}
	}
	return best
}

func TestQuantizeFrameShape(t *testing.T) {
	for _, model := range []string{inky.ModelImpression73Spectra, inky.ModelImpression73} {
		spec := specFor(t, model)
		for name, method := range ditherMethods {
			t.Run(model+"/"+name, func(t *testing.T) {
				frame, err := Quantize(noisyGradient(48, 32), spec, QuantizeOptions{Dither: method, Saturation: 0.5})
				require.NoError(t, err)
				require.Equal(t, image.Rect(0, 0, 48, 32), frame.Rect)
				require.Equal(t, 48, frame.Stride)
				require.Len(t, frame.Pix, 48*32)
				require.Equal(t, spec.NominalPalette(), frame.Palette)
				for _, index := range frame.Pix {
					require.Less(t, int(index), len(spec.Palette))
				}
			})
		}
	}
}

func TestQuantizeKeepsExactInkColours(t *testing.T) {
	for _, model := range []string{inky.ModelImpression73Spectra, inky.ModelImpression73, inky.ModelImpression57} {
		spec := specFor(t, model)
		src := noisyGradient(len(spec.Palette)*8, 24)
		for i, ink := range spec.Palette {
			fillRect(src, image.Rect(i*8+1, 4, i*8+7, 20), ink.Nominal)
		}
		for name, method := range ditherMethods {
			for _, saturation := range []float64{0, 0.5, 1} {
				t.Run(fmt.Sprintf("%s/%s/%v", model, name, saturation), func(t *testing.T) {
					frame, err := Quantize(src, spec, QuantizeOptions{Dither: method, Saturation: saturation})
					require.NoError(t, err)
					for i := range spec.Palette {
						for y := 4; y < 20; y++ {
							for x := i*8 + 1; x < i*8+7; x++ {
								require.Equal(t, uint8(i), frame.ColorIndexAt(x, y), "ink %d pixel (%d,%d)", i, x, y)
							}
						}
					}
				})
			}
		}
	}
}

func TestQuantizeSolidBlockInsideNoiseStaysSolidAndDeterministic(t *testing.T) {
	for _, model := range []string{inky.ModelImpression73Spectra, inky.ModelImpression73} {
		spec := specFor(t, model)
		redIndex := inkIndex(t, spec, inky.InkRed)
		block := image.Rect(20, 12, 60, 36)
		src := noisyGradient(80, 48)
		fillRect(src, block, red)
		for name, method := range ditherMethods {
			t.Run(model+"/"+name, func(t *testing.T) {
				opts := QuantizeOptions{Dither: method, Saturation: 0.5}
				first, err := Quantize(src, spec, opts)
				require.NoError(t, err)
				second, err := Quantize(src, spec, opts)
				require.NoError(t, err)
				require.Equal(t, first.Pix, second.Pix)
				for y := block.Min.Y; y < block.Max.Y; y++ {
					for x := block.Min.X; x < block.Max.X; x++ {
						require.Equal(t, redIndex, first.ColorIndexAt(x, y), "pixel (%d,%d)", x, y)
					}
				}
				require.Greater(t, len(indexCounts(first)), 2)
			})
		}
	}
}

func TestQuantizeSolidBlockAddsNoErrorOfItsOwn(t *testing.T) {
	spec := specFor(t, inky.ModelImpression73Spectra)
	whiteIndex := inkIndex(t, spec, inky.InkWhite)
	redIndex := inkIndex(t, spec, inky.InkRed)
	src := solidImage(40, 40, white)
	fillRect(src, image.Rect(10, 10, 30, 30), red)
	for _, method := range []Dither{DitherFloydSteinberg, DitherAtkinson} {
		for _, saturation := range []float64{0, 0.5, 1} {
			frame, err := Quantize(src, spec, QuantizeOptions{Dither: method, Saturation: saturation})
			require.NoError(t, err)
			require.Equal(t, map[uint8]int{whiteIndex: 1200, redIndex: 400}, indexCounts(frame))
		}
	}
}

func TestQuantizeSolidWhiteAndBlackOnEveryPanel(t *testing.T) {
	for _, spec := range inky.Models() {
		for name, method := range ditherMethods {
			for _, saturation := range []float64{0, 0.5, 1} {
				t.Run(fmt.Sprintf("%s/%s/%v", spec.Model, name, saturation), func(t *testing.T) {
					opts := QuantizeOptions{Dither: method, Saturation: saturation}
					for ink, fill := range map[inky.Ink]color.RGBA{inky.InkWhite: white, inky.InkBlack: black} {
						frame, err := Quantize(solidImage(24, 16, fill), spec, opts)
						require.NoError(t, err)
						require.Equal(t, map[uint8]int{inkIndex(t, spec, ink): 24 * 16}, indexCounts(frame))
					}
				})
			}
		}
	}
}

func TestQuantizeMidGreyDithersToAMix(t *testing.T) {
	grey := color.RGBA{R: 128, G: 128, B: 128, A: 0xFF}
	for _, model := range []string{inky.ModelImpression73Spectra, inky.ModelImpression133Spectra, inky.ModelImpression73} {
		spec := specFor(t, model)
		for _, name := range []string{"floyd-steinberg", "atkinson", "bayer"} {
			t.Run(model+"/"+name, func(t *testing.T) {
				frame, err := Quantize(solidImage(64, 64, grey), spec, QuantizeOptions{Dither: ditherMethods[name], Saturation: 0.5})
				require.NoError(t, err)
				counts := indexCounts(frame)
				require.GreaterOrEqual(t, len(counts), 2)
				for _, count := range counts {
					require.Less(t, count, 64*64*9/10)
				}
			})
		}
		frame, err := Quantize(solidImage(64, 64, grey), spec, QuantizeOptions{Dither: DitherNone, Saturation: 0.5})
		require.NoError(t, err)
		require.Len(t, indexCounts(frame), 1)
	}
}

func TestQuantizeErrorDiffusionPreservesAverageLightness(t *testing.T) {
	spec := specFor(t, inky.ModelImpression73Spectra)
	whiteIndex := inkIndex(t, spec, inky.InkWhite)
	blackIndex := inkIndex(t, spec, inky.InkBlack)
	light := color.RGBA{R: 230, G: 230, B: 230, A: 0xFF}
	dark := color.RGBA{R: 40, G: 40, B: 40, A: 0xFF}
	for _, saturation := range []float64{0, 0.5, 1} {
		opts := QuantizeOptions{Dither: DitherFloydSteinberg, Saturation: saturation}
		lightFrame, err := Quantize(solidImage(64, 64, light), spec, opts)
		require.NoError(t, err)
		darkFrame, err := Quantize(solidImage(64, 64, dark), spec, opts)
		require.NoError(t, err)
		require.Equal(t, whiteIndex, mostUsedInk(indexCounts(lightFrame)), "saturation %v", saturation)
		require.Equal(t, blackIndex, mostUsedInk(indexCounts(darkFrame)), "saturation %v", saturation)
	}
}

func TestQuantizeNearWhiteStaysPredominantlyWhite(t *testing.T) {
	nearWhite := color.RGBA{R: 250, G: 250, B: 250, A: 0xFF}
	for _, spec := range inky.Models() {
		whiteIndex := inkIndex(t, spec, inky.InkWhite)
		for name, method := range ditherMethods {
			for _, saturation := range []float64{0, 0.25, 0.5, 0.75, 1} {
				frame, err := Quantize(solidImage(48, 48, nearWhite), spec, QuantizeOptions{Dither: method, Saturation: saturation})
				require.NoError(t, err)
				require.Greater(t, indexCounts(frame)[whiteIndex], 48*48*3/4, "%s %s %v", spec.Model, name, saturation)
			}
		}
	}
}

func TestQuantizeMatchesNearestInkWithoutDithering(t *testing.T) {
	cases := []struct {
		fill color.RGBA
		ink  inky.Ink
	}{
		{color.RGBA{R: 240, G: 20, B: 10, A: 0xFF}, inky.InkRed},
		{color.RGBA{R: 10, G: 20, B: 230, A: 0xFF}, inky.InkBlue},
		{color.RGBA{R: 20, G: 230, B: 30, A: 0xFF}, inky.InkGreen},
		{color.RGBA{R: 250, G: 240, B: 10, A: 0xFF}, inky.InkYellow},
		{color.RGBA{R: 12, G: 9, B: 14, A: 0xFF}, inky.InkBlack},
		{color.RGBA{R: 245, G: 250, B: 243, A: 0xFF}, inky.InkWhite},
	}
	for _, model := range []string{inky.ModelImpression73Spectra, inky.ModelImpression73, inky.ModelImpression57} {
		spec := specFor(t, model)
		for _, tc := range cases {
			for _, saturation := range []float64{0, 0.5} {
				frame, err := Quantize(solidImage(8, 8, tc.fill), spec, QuantizeOptions{Dither: DitherNone, Saturation: saturation})
				require.NoError(t, err)
				require.Equal(t, map[uint8]int{inkIndex(t, spec, tc.ink): 64}, indexCounts(frame), "%s %v %v", model, tc.fill, saturation)
			}
		}
	}
	sevenColour := specFor(t, inky.ModelImpression73)
	frame, err := Quantize(solidImage(8, 8, color.RGBA{R: 250, G: 135, B: 10, A: 0xFF}), sevenColour, QuantizeOptions{Dither: DitherNone, Saturation: 0})
	require.NoError(t, err)
	require.Equal(t, map[uint8]int{inkIndex(t, sevenColour, inky.InkOrange): 64}, indexCounts(frame))
}

func TestQuantizeSaturationChangesColourMatching(t *testing.T) {
	spec := specFor(t, inky.ModelImpression73Spectra)
	dullBlue := color.RGBA{R: 61, G: 59, B: 94, A: 0xFF}
	matched := map[float64]uint8{}
	for _, saturation := range []float64{0, 1} {
		frame, err := Quantize(solidImage(8, 8, dullBlue), spec, QuantizeOptions{Dither: DitherNone, Saturation: saturation})
		require.NoError(t, err)
		counts := indexCounts(frame)
		require.Len(t, counts, 1)
		for index := range counts {
			matched[saturation] = index
		}
	}
	require.Equal(t, inkIndex(t, spec, inky.InkBlue), matched[1])
	require.NotEqual(t, matched[0], matched[1])
}

func TestQuantizeRejectsInvalidOptions(t *testing.T) {
	spec := specFor(t, inky.ModelImpression73Spectra)
	src := solidImage(4, 4, white)
	for _, saturation := range []float64{-0.01, 1.01, 2, math.NaN(), math.Inf(1), math.Inf(-1)} {
		frame, err := Quantize(src, spec, QuantizeOptions{Dither: DitherFloydSteinberg, Saturation: saturation})
		require.ErrorIs(t, err, errs.ErrInvalidArgument, "saturation %v", saturation)
		require.Nil(t, frame)
	}
	for _, method := range []Dither{0, 5, 200} {
		frame, err := Quantize(src, spec, QuantizeOptions{Dither: method, Saturation: 0.5})
		require.ErrorIs(t, err, errs.ErrInvalidArgument, "dither %d", method)
		require.Nil(t, frame)
	}
}

func TestQuantizeLeavesTheSourceUntouched(t *testing.T) {
	spec := specFor(t, inky.ModelImpression73Spectra)
	src := noisyGradient(32, 32)
	fillRect(src, image.Rect(4, 4, 12, 12), red)
	original := append([]uint8(nil), src.Pix...)
	for _, method := range ditherMethods {
		_, err := Quantize(src, spec, QuantizeOptions{Dither: method, Saturation: 0.5})
		require.NoError(t, err)
		require.Equal(t, original, src.Pix)
	}
}

func TestQuantizeAcceptsSourceWithOffsetBounds(t *testing.T) {
	spec := specFor(t, inky.ModelImpression73Spectra)
	base := solidImage(32, 32, white)
	fillRect(base, image.Rect(8, 8, 16, 12), blue)
	sub := base.SubImage(image.Rect(8, 8, 24, 20)).(*image.RGBA)
	for _, method := range ditherMethods {
		frame, err := Quantize(sub, spec, QuantizeOptions{Dither: method, Saturation: 0.5})
		require.NoError(t, err)
		require.Equal(t, image.Rect(0, 0, 16, 12), frame.Rect)
		for y := range 12 {
			for x := range 16 {
				want := inkIndex(t, spec, inky.InkWhite)
				if x < 8 && y < 4 {
					want = inkIndex(t, spec, inky.InkBlue)
				}
				require.Equal(t, want, frame.ColorIndexAt(x, y), "pixel (%d,%d)", x, y)
			}
		}
	}
}

func TestQuantizeEmptyImage(t *testing.T) {
	spec := specFor(t, inky.ModelImpression73Spectra)
	for _, method := range ditherMethods {
		frame, err := Quantize(image.NewRGBA(image.Rectangle{}), spec, QuantizeOptions{Dither: method, Saturation: 0.5})
		require.NoError(t, err)
		require.True(t, frame.Rect.Empty())
	}
}

func TestQuantizeTreatsTransparentPixelsAsTheirStoredColour(t *testing.T) {
	spec := specFor(t, inky.ModelImpression73Spectra)
	src := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for _, method := range []Dither{DitherFloydSteinberg, DitherAtkinson, DitherNone} {
		frame, err := Quantize(src, spec, QuantizeOptions{Dither: method, Saturation: 0.5})
		require.NoError(t, err)
		require.Equal(t, map[uint8]int{inkIndex(t, spec, inky.InkBlack): 64}, indexCounts(frame))
	}
}

func BenchmarkQuantizeFloydSteinberg800x480(b *testing.B) {
	spec := specFor(b, inky.ModelImpression73Spectra)
	src := noisyGradient(800, 480)
	fillRect(src, image.Rect(100, 100, 400, 300), white)
	opts := QuantizeOptions{Dither: DitherFloydSteinberg, Saturation: 0.5}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Quantize(src, spec, opts); err != nil {
			b.Fatal(err)
		}
	}
}

type pimoroniReference struct {
	PatchSize int                                                 `json:"patch_size"`
	Patches   map[string][3]uint8                                 `json:"patches"`
	Mixes     map[string]map[string]map[string]map[string]float64 `json:"mixes"`
}

func loadPimoroniReference(t testing.TB) pimoroniReference {
	t.Helper()
	data, err := os.ReadFile("testdata/pimoroni_mix.json")
	require.NoError(t, err)
	var reference pimoroniReference
	require.NoError(t, json.Unmarshal(data, &reference))
	return reference
}

func TestQuantizeMatchesPimoroniInkMix(t *testing.T) {
	const tolerance = 0.08
	reference := loadPimoroniReference(t)
	require.Len(t, reference.Mixes, len(inky.Models()))
	for _, spec := range inky.Models() {
		bySaturation, ok := reference.Mixes[spec.Model]
		require.True(t, ok, spec.Model)
		for key, patches := range bySaturation {
			saturation, err := strconv.ParseFloat(key, 64)
			require.NoError(t, err)
			for name, want := range patches {
				t.Run(fmt.Sprintf("%s/%s/%s", spec.Model, key, name), func(t *testing.T) {
					rgb := reference.Patches[name]
					fill := color.RGBA{R: rgb[0], G: rgb[1], B: rgb[2], A: 0xFF}
					frame, err := Quantize(solidImage(reference.PatchSize, reference.PatchSize, fill), spec, QuantizeOptions{Dither: DitherFloydSteinberg, Saturation: saturation})
					require.NoError(t, err)
					counts := indexCounts(frame)
					for i, ink := range spec.Palette {
						got := float64(counts[uint8(i)]) / float64(len(frame.Pix))
						require.InDelta(t, want[ink.Ink.String()], got, tolerance, "ink %s", ink.Ink)
					}
				})
			}
		}
	}
}
