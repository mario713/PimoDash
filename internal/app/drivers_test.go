package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/inky/inkytest"
)

func TestNewDriverCoversEveryModel(t *testing.T) {
	specs := inky.Models()
	require.Len(t, specs, 6)
	for _, spec := range specs {
		driver, err := NewDriver(spec, inkytest.NewBus(spec, inkytest.BusyScript{}))
		require.NoError(t, err, spec.Model)
		require.NotNil(t, driver, spec.Model)
	}
}

func TestNewDriverRejectsAnUnknownController(t *testing.T) {
	spec, ok := inky.SpecByModel(inky.ModelImpression73Spectra)
	require.True(t, ok)
	spec.Controller = "SSD1680"
	_, err := NewDriver(spec, inkytest.NewBus(spec, inkytest.BusyScript{}))
	require.ErrorContains(t, err, "SSD1680")
}
