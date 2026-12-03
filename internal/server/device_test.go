package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
	"github.com/mario713/pimodash/internal/host"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/server"
)

func pbRGB(red, green, blue uint32) *pimodashv1.Rgb {
	return &pimodashv1.Rgb{Red: red, Green: green, Blue: blue}
}

func TestGetDeviceInfoReportsEverything(t *testing.T) {
	temperature := 48.25
	f := newFixture()
	f.host.info = host.Info{
		Model:                 "Raspberry Pi Zero 2 W Rev 1.0",
		Revision:              "902120",
		SoC:                   "BCM2710A1",
		Serial:                "00000000abcdef01",
		MemoryTotalBytes:      448 << 20,
		OS:                    "Debian GNU/Linux 13 (trixie)",
		Kernel:                "6.12.47+rpt-rpi-v8",
		Architecture:          "arm64",
		Hostname:              "frame",
		CPUTemperatureCelsius: &temperature,
	}
	f.deps.Detection = inky.Detection{
		Source: inky.DetectedByEEPROM,
		EEPROM: &inky.EEPROM{Width: 800, Height: 480, Colour: 6, PCBVariant: 12, DisplayVariant: 22, WriteTime: "2025-03-01 10:11:12.5"},
	}

	got, err := pimodashv1.NewDeviceServiceClient(f.connect(t)).GetDeviceInfo(testContext(t), &pimodashv1.GetDeviceInfoRequest{})
	require.NoError(t, err)

	requireProto(t, &pimodashv1.GetDeviceInfoResponse{
		Host: &pimodashv1.HostInfo{
			Model:                 "Raspberry Pi Zero 2 W Rev 1.0",
			Revision:              "902120",
			Soc:                   "BCM2710A1",
			Serial:                "00000000abcdef01",
			MemoryTotalBytes:      448 << 20,
			Os:                    "Debian GNU/Linux 13 (trixie)",
			Kernel:                "6.12.47+rpt-rpi-v8",
			Architecture:          "arm64",
			Hostname:              "frame",
			CpuTemperatureCelsius: proto.Float64(48.25),
		},
		Display: &pimodashv1.DisplayInfo{
			Model:      "test-panel",
			Name:       "Test Panel",
			Controller: "E673",
			Width:      800,
			Height:     480,
			Palette: []*pimodashv1.PaletteEntry{
				{Ink: pimodashv1.Ink_INK_BLACK, Nominal: pbRGB(0, 0, 0), Measured: pbRGB(10, 20, 30)},
				{Ink: pimodashv1.Ink_INK_WHITE, Nominal: pbRGB(255, 255, 255), Measured: pbRGB(161, 164, 165)},
				{Ink: pimodashv1.Ink_INK_RED, Nominal: pbRGB(255, 0, 0), Measured: pbRGB(156, 72, 75)},
			},
			DetectionSource:   pimodashv1.DetectionSource_DETECTION_SOURCE_EEPROM,
			EepromVariant:     proto.Uint32(22),
			EepromVariantName: "Spectra 6 7.3 800 x 480 (E673)",
			PcbRevision:       "1.2",
			EepromWrittenAt:   "2025-03-01 10:11:12.5",
		},
		Capabilities: &pimodashv1.Capabilities{
			Led: true,
			Buttons: []pimodashv1.Button{
				pimodashv1.Button_BUTTON_A,
				pimodashv1.Button_BUTTON_B,
				pimodashv1.Button_BUTTON_C,
				pimodashv1.Button_BUTTON_D,
			},
			PartialRefresh: true,
			Speeds: []pimodashv1.Speed{
				pimodashv1.Speed_SPEED_NORMAL,
				pimodashv1.Speed_SPEED_MEDIUM,
				pimodashv1.Speed_SPEED_FAST,
			},
			BorderInks: []pimodashv1.Ink{pimodashv1.Ink_INK_BLACK, pimodashv1.Ink_INK_WHITE, pimodashv1.Ink_INK_RED},
		},
		Service: &pimodashv1.ServiceInfo{
			Version:    "1.2.3",
			ApiVersion: "pimodash.v1",
			Commit:     "abc1234",
			GoVersion:  "go1.27.0",
		},
	}, got)
	require.Equal(t, "pimodash.v1", server.APIVersion)
}

func TestGetDeviceInfoOmitsWhatIsUnknown(t *testing.T) {
	f := newFixture()
	f.deps.Spec.LED = inky.NoPin
	f.deps.Spec.PartialRefresh = false
	f.deps.Spec.Speeds = []inky.Speed{inky.SpeedNormal}
	f.deps.Spec.Buttons = nil
	f.deps.Detection = inky.Detection{Source: inky.DetectedByConfig}

	got, err := pimodashv1.NewDeviceServiceClient(f.connect(t)).GetDeviceInfo(testContext(t), &pimodashv1.GetDeviceInfoRequest{})
	require.NoError(t, err)

	require.Nil(t, got.GetHost().CpuTemperatureCelsius)
	require.Equal(t, pimodashv1.DetectionSource_DETECTION_SOURCE_CONFIG, got.GetDisplay().GetDetectionSource())
	require.Nil(t, got.GetDisplay().EepromVariant)
	require.Empty(t, got.GetDisplay().GetEepromVariantName())
	require.Empty(t, got.GetDisplay().GetPcbRevision())
	require.Empty(t, got.GetDisplay().GetEepromWrittenAt())
	requireProto(t, &pimodashv1.Capabilities{
		Speeds:     []pimodashv1.Speed{pimodashv1.Speed_SPEED_NORMAL},
		BorderInks: []pimodashv1.Ink{pimodashv1.Ink_INK_BLACK, pimodashv1.Ink_INK_WHITE, pimodashv1.Ink_INK_RED},
	}, got.GetCapabilities())
}

func TestGetDeviceInfoMapsEveryInkAndDetectionSource(t *testing.T) {
	inks := map[inky.Ink]pimodashv1.Ink{
		inky.InkBlack:  pimodashv1.Ink_INK_BLACK,
		inky.InkWhite:  pimodashv1.Ink_INK_WHITE,
		inky.InkYellow: pimodashv1.Ink_INK_YELLOW,
		inky.InkRed:    pimodashv1.Ink_INK_RED,
		inky.InkBlue:   pimodashv1.Ink_INK_BLUE,
		inky.InkGreen:  pimodashv1.Ink_INK_GREEN,
		inky.InkOrange: pimodashv1.Ink_INK_ORANGE,
	}
	sources := map[inky.DetectionSource]pimodashv1.DetectionSource{
		inky.DetectedByEEPROM: pimodashv1.DetectionSource_DETECTION_SOURCE_EEPROM,
		inky.DetectedByConfig: pimodashv1.DetectionSource_DETECTION_SOURCE_CONFIG,
		inky.DetectedMock:     pimodashv1.DetectionSource_DETECTION_SOURCE_MOCK,
	}
	for source, wantSource := range sources {
		f := newFixture()
		f.deps.Detection = inky.Detection{Source: source}
		f.deps.Spec.Palette = nil
		var wantInks []pimodashv1.Ink
		for ink, want := range inks {
			f.deps.Spec.Palette = append(f.deps.Spec.Palette, inky.InkColor{Ink: ink})
			wantInks = append(wantInks, want)
		}

		got, err := pimodashv1.NewDeviceServiceClient(f.connect(t)).GetDeviceInfo(testContext(t), &pimodashv1.GetDeviceInfoRequest{})
		require.NoError(t, err)

		require.Equal(t, wantSource, got.GetDisplay().GetDetectionSource())
		require.Equal(t, wantInks, got.GetCapabilities().GetBorderInks())
		var paletteInks []pimodashv1.Ink
		for _, entry := range got.GetDisplay().GetPalette() {
			paletteInks = append(paletteInks, entry.GetInk())
		}
		require.Equal(t, wantInks, paletteInks)
	}
}

func TestGetDeviceInfoSurvivesGarbageEEPROMText(t *testing.T) {
	f := newFixture()
	f.deps.Detection = inky.Detection{
		Source: inky.DetectedByConfig,
		EEPROM: &inky.EEPROM{DisplayVariant: 200, WriteTime: "2025\xff\xfe"},
	}

	got, err := pimodashv1.NewDeviceServiceClient(f.connect(t)).GetDeviceInfo(testContext(t), &pimodashv1.GetDeviceInfoRequest{})
	require.NoError(t, err)

	require.Equal(t, uint32(200), got.GetDisplay().GetEepromVariant())
	require.Empty(t, got.GetDisplay().GetEepromVariantName())
	require.Equal(t, "2025�", got.GetDisplay().GetEepromWrittenAt())
}
