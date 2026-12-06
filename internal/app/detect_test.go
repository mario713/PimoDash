package app

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/host"
	"github.com/mario713/pimodash/internal/inky"
)

func TestWriteHostListsWhatIsKnown(t *testing.T) {
	temperature := 48.25
	var out bytes.Buffer
	require.NoError(t, writeHost(&out, host.Info{
		Model:                 "Raspberry Pi Zero 2 W Rev 1.0",
		SoC:                   "BCM2710A1",
		Revision:              "902120",
		MemoryTotalBytes:      512 * mebibyte,
		Kernel:                "6.12.47+rpt-rpi-v8",
		Architecture:          "arm64",
		Hostname:              "frame",
		CPUTemperatureCelsius: &temperature,
	}))
	text := out.String()
	require.Contains(t, text, "Model            Raspberry Pi Zero 2 W Rev 1.0")
	require.Contains(t, text, "Memory           512 MiB")
	require.Contains(t, text, "OS               unknown")
	require.Contains(t, text, "CPU temperature  48.2 °C")

	out.Reset()
	require.NoError(t, writeHost(&out, host.Info{Architecture: "arm64"}))
	require.NotContains(t, out.String(), "CPU temperature")
}

func TestWriteBoardNamesTheDriverOfAKnownDisplay(t *testing.T) {
	var out bytes.Buffer
	require.NoError(t, writeBoard(&out, inky.EEPROM{Width: 800, Height: 480, Colour: 0, PCBVariant: 12, DisplayVariant: 22, WriteTime: "2025-01-06 13:04:27.5"}))
	text := out.String()
	require.Contains(t, text, "Display variant  22 (")
	require.Contains(t, text, "Resolution       800 x 480")
	require.Contains(t, text, "PCB revision     1.2")
	require.Contains(t, text, "Model            "+inky.ModelImpression73Spectra)
	require.Contains(t, text, "Controller       E673")
	require.Contains(t, text, "Panel            800 x 480, 6 inks")
	require.Contains(t, text, "Partial refresh  true")
	require.Contains(t, text, "LED              true")
}

func TestWriteBoardReportsAnUnsupportedDisplay(t *testing.T) {
	var out bytes.Buffer
	err := writeBoard(&out, inky.EEPROM{Width: 212, Height: 104, DisplayVariant: 1})
	require.ErrorContains(t, err, "display variant 1 is not a supported")
	require.Contains(t, out.String(), "not supported (display variant 1)")
}
