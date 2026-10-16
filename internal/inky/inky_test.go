package inky

import (
	"image"
	"image/color"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestModelsAreConsistent(t *testing.T) {
	models := map[string]bool{}
	variants := map[uint8]string{}
	for _, s := range Models() {
		require.False(t, models[s.Model], s.Model)
		models[s.Model] = true
		require.NotEmpty(t, s.Name)
		require.Positive(t, s.Width)
		require.Positive(t, s.Height)
		require.Zero(t, s.Width*s.Height%2, s.Model)
		require.Positive(t, s.SPIHz)
		require.True(t, s.SupportsSpeed(SpeedNormal), s.Model)
		require.Len(t, s.Buttons, 4)
		require.NotEmpty(t, s.Pins.CS)
		for _, v := range s.Variants {
			require.Empty(t, variants[v], "variant %d", v)
			variants[v] = s.Model
			require.NotEmpty(t, EEPROM{DisplayVariant: v}.VariantName())
		}
		inks := map[Ink]bool{}
		for _, c := range s.Palette {
			require.False(t, inks[c.Ink], "%s %s", s.Model, c.Ink)
			inks[c.Ink] = true
			require.Equal(t, uint8(0xFF), c.Nominal.A)
			require.Equal(t, uint8(0xFF), c.Measured.A)
		}
		used := map[int]string{}
		claim := func(pin int, role string) {
			require.Empty(t, used[pin], "%s: GPIO %d used by %s and %s", s.Model, pin, used[pin], role)
			used[pin] = role
		}
		claim(s.Pins.Reset, "reset")
		claim(s.Pins.Busy, "busy")
		claim(s.Pins.DC, "dc")
		for _, cs := range s.Pins.CS {
			claim(cs, "cs")
		}
		for _, b := range s.Buttons {
			claim(b.GPIO, "button "+b.Name)
		}
		if s.LED != NoPin {
			claim(s.LED, "led")
		}
	}
	require.Len(t, variants, 9)
}

func TestSpecLookup(t *testing.T) {
	s, ok := SpecByVariant(22)
	require.True(t, ok)
	require.Equal(t, ModelImpression73Spectra, s.Model)
	require.Equal(t, ControllerE673, s.Controller)
	require.Equal(t, image.Rect(0, 0, 800, 480), s.Bounds())

	s, ok = SpecByVariant(27)
	require.True(t, ok)
	require.Equal(t, ModelImpression133Spectra, s.Model)
	require.Equal(t, []int{26, 16}, s.Pins.CS)
	require.Equal(t, 25, s.Buttons[2].GPIO)

	_, ok = SpecByVariant(4)
	require.False(t, ok)

	s, ok = SpecByModel(ModelImpression57)
	require.True(t, ok)
	require.Equal(t, ControllerUC8159, s.Controller)
	_, ok = SpecByModel("nope")
	require.False(t, ok)
}

func TestInkIndexFollowsPaletteOrder(t *testing.T) {
	spectra, _ := SpecByModel(ModelImpression73Spectra)
	want := []Ink{InkBlack, InkWhite, InkYellow, InkRed, InkBlue, InkGreen}
	for i, ink := range want {
		idx, ok := spectra.InkIndex(ink)
		require.True(t, ok)
		require.Equal(t, uint8(i), idx)
	}
	_, ok := spectra.InkIndex(InkOrange)
	require.False(t, ok)

	seven, _ := SpecByModel(ModelImpression73)
	want = []Ink{InkBlack, InkWhite, InkGreen, InkBlue, InkRed, InkYellow, InkOrange}
	for i, ink := range want {
		idx, ok := seven.InkIndex(ink)
		require.True(t, ok)
		require.Equal(t, uint8(i), idx)
	}
}

func TestBlendedPaletteMatchesUpstreamFormula(t *testing.T) {
	spectra, _ := SpecByModel(ModelImpression73Spectra)
	require.Equal(t, color.Palette{
		color.RGBA{0, 0, 0, 255},
		color.RGBA{208, 209, 210, 255},
		color.RGBA{231, 222, 35, 255},
		color.RGBA{205, 36, 37, 255},
		color.RGBA{30, 29, 174, 255},
		color.RGBA{29, 173, 35, 255},
	}, spectra.BlendedPalette(0.5))
	require.Equal(t, spectra.NominalPalette(), spectra.BlendedPalette(0))

	uc, _ := SpecByModel(ModelImpression57)
	require.Equal(t, color.RGBA{57, 48, 57, 255}, uc.BlendedPalette(1)[0])
	require.Equal(t, color.RGBA{216, 123, 36, 255}, uc.BlendedPalette(0.5)[6])
	require.Equal(t, color.RGBA{255, 255, 255, 255}, uc.BlendedPalette(0.028)[1])
}

func TestInkNames(t *testing.T) {
	for ink := InkBlack; ink <= InkOrange; ink++ {
		got, err := ParseInk(ink.String())
		require.NoError(t, err)
		require.Equal(t, ink, got)
	}
	_, err := ParseInk("magenta")
	require.Error(t, err)
	require.Equal(t, "ink(0)", Ink(0).String())
}

func eepromBytes(width, height uint16, colour, pcb, variant uint8, written string) []byte {
	data := make([]byte, EEPROMSize)
	data[0], data[1] = byte(width), byte(width>>8)
	data[2], data[3] = byte(height), byte(height>>8)
	data[4], data[5], data[6] = colour, pcb, variant
	data[7] = byte(len(written))
	copy(data[8:], written)
	return data
}

func TestDecodeEEPROM(t *testing.T) {
	e, err := DecodeEEPROM(eepromBytes(800, 480, 6, 12, 22, "2025-03-04 10:11:12.1"))
	require.NoError(t, err)
	require.Equal(t, EEPROM{Width: 800, Height: 480, Colour: 6, PCBVariant: 12, DisplayVariant: 22, WriteTime: "2025-03-04 10:11:12.1"}, e)
	require.Equal(t, "Spectra 6 7.3 800 x 480 (E673)", e.VariantName())
	require.Equal(t, "spectra6", e.ColourName())
	require.Equal(t, "1.2", e.PCBRevision())
}

func TestDecodeEEPROMRejectsWrongLengthAndToleratesBlankChip(t *testing.T) {
	_, err := DecodeEEPROM(make([]byte, 28))
	require.Error(t, err)

	blank := make([]byte, EEPROMSize)
	for i := range blank {
		blank[i] = 0xFF
	}
	e, err := DecodeEEPROM(blank)
	require.NoError(t, err)
	require.Len(t, e.WriteTime, 21)
	require.Empty(t, e.VariantName())
	require.Empty(t, e.ColourName())
	_, ok := SpecByVariant(e.DisplayVariant)
	require.False(t, ok)
}

func TestCheckFrame(t *testing.T) {
	spec, _ := SpecByModel(ModelImpression40Spectra)
	frame := image.NewPaletted(spec.Bounds(), spec.NominalPalette())
	require.NoError(t, CheckFrame(spec, frame))

	frame.Pix[spec.Width+3] = 6
	require.ErrorContains(t, CheckFrame(spec, frame), "(3,1)")

	require.Error(t, CheckFrame(spec, nil))
	require.Error(t, CheckFrame(spec, image.NewPaletted(image.Rect(0, 0, 400, 600), spec.NominalPalette())))
	shifted := image.NewPaletted(image.Rect(1, 0, 601, 400), spec.NominalPalette())
	require.Error(t, CheckFrame(spec, shifted))

	short := image.NewPaletted(spec.Bounds(), spec.NominalPalette())
	short.Pix = short.Pix[:len(short.Pix)-1]
	require.ErrorContains(t, CheckFrame(spec, short), "holds 239999 pixels, want 240000")
}

func TestCheckShowOptions(t *testing.T) {
	spectra, _ := SpecByModel(ModelImpression73Spectra)
	seven, _ := SpecByModel(ModelImpression73)
	region := image.Rect(10, 10, 20, 20)
	outside := image.Rect(790, 470, 801, 480)
	empty := image.Rect(5, 5, 5, 9)

	require.NoError(t, CheckShowOptions(spectra, ShowOptions{Speed: SpeedFast, Border: InkRed, Region: &region}))
	require.NoError(t, CheckShowOptions(seven, ShowOptions{Speed: SpeedNormal, Border: InkOrange}))
	require.Error(t, CheckShowOptions(spectra, ShowOptions{Speed: SpeedNormal, Border: InkOrange}))
	require.Error(t, CheckShowOptions(spectra, ShowOptions{Border: InkWhite}))
	require.Error(t, CheckShowOptions(seven, ShowOptions{Speed: SpeedFast, Border: InkWhite}))
	require.Error(t, CheckShowOptions(seven, ShowOptions{Speed: SpeedNormal, Border: InkWhite, Region: &region}))
	require.Error(t, CheckShowOptions(spectra, ShowOptions{Speed: SpeedNormal, Border: InkWhite, Region: &outside}))
	require.Error(t, CheckShowOptions(spectra, ShowOptions{Speed: SpeedNormal, Border: InkWhite, Region: &empty}))
}
