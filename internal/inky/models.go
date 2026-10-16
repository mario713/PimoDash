package inky

import "image/color"

const (
	ModelImpression57         = "impression-5.7"
	ModelImpression40         = "impression-4.0"
	ModelImpression73         = "impression-7.3"
	ModelImpression73Spectra  = "impression-7.3-spectra6"
	ModelImpression40Spectra  = "impression-4.0-spectra6"
	ModelImpression133Spectra = "impression-13.3-spectra6"
)

const (
	pinReset = 27
	pinBusy  = 17
	pinDC    = 22
	pinLED   = 13
)

func rgb(r, g, b uint8) color.RGBA {
	return color.RGBA{R: r, G: g, B: b, A: 0xFF}
}

func sevenColourPalette(measured [7]color.RGBA) []InkColor {
	return []InkColor{
		{Ink: InkBlack, Nominal: rgb(0, 0, 0), Measured: measured[0]},
		{Ink: InkWhite, Nominal: rgb(255, 255, 255), Measured: measured[1]},
		{Ink: InkGreen, Nominal: rgb(0, 255, 0), Measured: measured[2]},
		{Ink: InkBlue, Nominal: rgb(0, 0, 255), Measured: measured[3]},
		{Ink: InkRed, Nominal: rgb(255, 0, 0), Measured: measured[4]},
		{Ink: InkYellow, Nominal: rgb(255, 255, 0), Measured: measured[5]},
		{Ink: InkOrange, Nominal: rgb(255, 140, 0), Measured: measured[6]},
	}
}

func uc8159Palette() []InkColor {
	return sevenColourPalette([7]color.RGBA{
		rgb(57, 48, 57),
		rgb(255, 255, 255),
		rgb(58, 91, 70),
		rgb(61, 59, 94),
		rgb(156, 72, 75),
		rgb(208, 190, 71),
		rgb(177, 106, 73),
	})
}

func ac073tc1aPalette() []InkColor {
	return sevenColourPalette([7]color.RGBA{
		rgb(0, 0, 0),
		rgb(217, 242, 255),
		rgb(3, 124, 76),
		rgb(27, 46, 198),
		rgb(245, 80, 34),
		rgb(255, 255, 68),
		rgb(239, 121, 44),
	})
}

func spectra6Palette() []InkColor {
	return []InkColor{
		{Ink: InkBlack, Nominal: rgb(0, 0, 0), Measured: rgb(0, 0, 0)},
		{Ink: InkWhite, Nominal: rgb(255, 255, 255), Measured: rgb(161, 164, 165)},
		{Ink: InkYellow, Nominal: rgb(255, 255, 0), Measured: rgb(208, 190, 71)},
		{Ink: InkRed, Nominal: rgb(255, 0, 0), Measured: rgb(156, 72, 75)},
		{Ink: InkBlue, Nominal: rgb(0, 0, 255), Measured: rgb(61, 59, 94)},
		{Ink: InkGreen, Nominal: rgb(0, 255, 0), Measured: rgb(58, 91, 70)},
	}
}

func buttons(c int) []Button {
	return []Button{
		{Name: "A", GPIO: 5},
		{Name: "B", GPIO: 6},
		{Name: "C", GPIO: c},
		{Name: "D", GPIO: 24},
	}
}

func singleChipPins(busyPullUp bool) Pins {
	return Pins{Reset: pinReset, Busy: pinBusy, BusyPullUp: busyPullUp, DC: pinDC, CS: []int{8}}
}

func Models() []Spec {
	spectraSpeeds := []Speed{SpeedNormal, SpeedMedium, SpeedFast}
	return []Spec{
		{
			Model:      ModelImpression57,
			Name:       `Inky Impression 5.7" (7 colour)`,
			Controller: ControllerUC8159,
			Variants:   []uint8{14},
			Width:      600,
			Height:     448,
			Palette:    uc8159Palette(),
			Speeds:     []Speed{SpeedNormal},
			SPIHz:      3_000_000,
			Pins:       singleChipPins(false),
			LED:        NoPin,
			Buttons:    buttons(16),
		},
		{
			Model:      ModelImpression40,
			Name:       `Inky Impression 4.0" (7 colour)`,
			Controller: ControllerUC8159,
			Variants:   []uint8{15, 16},
			Width:      640,
			Height:     400,
			Palette:    uc8159Palette(),
			Speeds:     []Speed{SpeedNormal},
			SPIHz:      3_000_000,
			Pins:       singleChipPins(false),
			LED:        NoPin,
			Buttons:    buttons(16),
		},
		{
			Model:      ModelImpression73,
			Name:       `Inky Impression 7.3" (7 colour)`,
			Controller: ControllerAC073TC1A,
			Variants:   []uint8{20},
			Width:      800,
			Height:     480,
			Palette:    ac073tc1aPalette(),
			Speeds:     []Speed{SpeedNormal},
			SPIHz:      5_000_000,
			Pins:       singleChipPins(false),
			LED:        NoPin,
			Buttons:    buttons(16),
		},
		{
			Model:          ModelImpression73Spectra,
			Name:           `Inky Impression 7.3" (Spectra 6)`,
			Controller:     ControllerE673,
			Variants:       []uint8{22, 26},
			Width:          800,
			Height:         480,
			Palette:        spectra6Palette(),
			PartialRefresh: true,
			Speeds:         spectraSpeeds,
			SPIHz:          10_000_000,
			Pins:           singleChipPins(true),
			LED:            pinLED,
			Buttons:        buttons(16),
		},
		{
			Model:          ModelImpression40Spectra,
			Name:           `Inky Impression 4.0" (Spectra 6)`,
			Controller:     ControllerE640,
			Variants:       []uint8{25},
			Width:          600,
			Height:         400,
			Palette:        spectra6Palette(),
			PartialRefresh: true,
			Speeds:         spectraSpeeds,
			SPIHz:          10_000_000,
			Pins:           singleChipPins(true),
			LED:            pinLED,
			Buttons:        buttons(16),
		},
		{
			Model:          ModelImpression133Spectra,
			Name:           `Inky Impression 13.3" (Spectra 6)`,
			Controller:     ControllerEL133UF1,
			Variants:       []uint8{21, 27},
			Width:          1600,
			Height:         1200,
			Palette:        spectra6Palette(),
			PartialRefresh: true,
			Speeds:         spectraSpeeds,
			SPIHz:          10_000_000,
			Pins:           Pins{Reset: pinReset, Busy: pinBusy, BusyPullUp: true, DC: pinDC, CS: []int{26, 16}},
			LED:            pinLED,
			Buttons:        buttons(25),
		},
	}
}

func SpecByModel(model string) (Spec, bool) {
	for _, s := range Models() {
		if s.Model == model {
			return s, true
		}
	}
	return Spec{}, false
}

func SpecByVariant(variant uint8) (Spec, bool) {
	for _, s := range Models() {
		for _, v := range s.Variants {
			if v == variant {
				return s, true
			}
		}
	}
	return Spec{}, false
}
