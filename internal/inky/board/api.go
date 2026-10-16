package board

import (
	"log/slog"

	"github.com/mario713/pimodash/internal/inky"
)

const (
	DriverAuto = "auto"
	DriverMock = "mock"
)

type DriverFactory func(spec inky.Spec, bus inky.Bus) (inky.Driver, error)

type Options struct {
	Driver    string
	Model     string
	MockDir   string
	NewDriver DriverFactory
	Logger    *slog.Logger
}

type Board struct {
	Spec      inky.Spec
	Detection inky.Detection
	Driver    inky.Driver
	LED       inky.OutputPin
	Buttons   []inky.ButtonPin

	hardware *hardware
}

func Open(opts Options) (*Board, error) {
	return open(opts, periphHost{})
}

func (b *Board) Close() error {
	if b.hardware == nil {
		return nil
	}
	return b.hardware.close()
}

func ReadEEPROM() (inky.EEPROM, error) {
	return readEEPROM(periphHost{})
}
