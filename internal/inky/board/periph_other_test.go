//go:build !linux

package board

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/inky/mock"
)

func TestPeriphHostReportsMissingHardware(t *testing.T) {
	h := periphHost{}

	i2c, err := h.openI2C()
	require.Error(t, err)
	require.Nil(t, i2c)

	spi, err := h.openSPI(10_000_000)
	require.Error(t, err)
	require.Nil(t, spi)

	line, err := h.line(8)
	require.ErrorContains(t, err, headerChipRP1)
	require.Nil(t, line)
}

func TestReadEEPROMReportsMissingHardware(t *testing.T) {
	_, err := ReadEEPROM()
	require.ErrorContains(t, err, "I2C bus 1")
}

func TestOpenFallsBackToTheMockPanelWithoutHardware(t *testing.T) {
	r := newRig()
	b, err := Open(r.options(DriverAuto, ""))
	require.NoError(t, err)
	require.Equal(t, inky.ModelImpression73Spectra, b.Spec.Model)
	require.Equal(t, inky.Detection{Source: inky.DetectedMock}, b.Detection)
	require.IsType(t, &mock.Driver{}, b.Driver)
	require.Len(t, r.logs.warnings(), 2)
	require.Zero(t, r.drivers.calls)
	require.NoError(t, b.Close())
}

func TestOpenReportsMissingHardwareForAConfiguredModel(t *testing.T) {
	r := newRig()
	b, err := Open(r.options(DriverAuto, inky.ModelImpression57))
	require.ErrorContains(t, err, "SPI must be enabled")
	require.Nil(t, b)
	require.Zero(t, r.drivers.calls)

	var warnings int
	for _, record := range r.logs.records {
		if record.Level == slog.LevelWarn {
			warnings++
		}
	}
	require.Equal(t, 1, warnings)
}
