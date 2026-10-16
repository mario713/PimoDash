package board

import (
	"errors"
	"fmt"

	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/inky/mock"
)

func open(opts Options, h host) (*Board, error) {
	if opts.Logger == nil {
		return nil, fmt.Errorf("board: %w: a logger is required", errs.ErrInvalidArgument)
	}
	if opts.NewDriver == nil {
		return nil, fmt.Errorf("board: %w: a driver factory is required", errs.ErrInvalidArgument)
	}
	if opts.Model != "" {
		if _, err := specByModel(opts.Model); err != nil {
			return nil, err
		}
	}
	switch opts.Driver {
	case DriverMock:
		return openMock(opts)
	case DriverAuto:
		return openAuto(opts, h)
	}
	return nil, fmt.Errorf("board: %w: unknown driver %q, want %q or %q", errs.ErrInvalidArgument, opts.Driver, DriverAuto, DriverMock)
}

func openMock(opts Options) (*Board, error) {
	model := opts.Model
	if model == "" {
		model = inky.ModelImpression73Spectra
	}
	spec, err := specByModel(model)
	if err != nil {
		return nil, err
	}
	driver, err := mock.NewDriver(spec, opts.MockDir)
	if err != nil {
		return nil, fmt.Errorf("board: %w", err)
	}
	b := &Board{
		Spec:      spec,
		Detection: inky.Detection{Source: inky.DetectedMock},
		Driver:    driver,
	}
	if spec.LED != inky.NoPin {
		b.LED = mock.NewLED(opts.Logger)
	}
	for _, button := range spec.Buttons {
		b.Buttons = append(b.Buttons, inky.ButtonPin{Name: button.Name, Pin: mock.Button{}})
	}
	return b, nil
}

func openAuto(opts Options, h host) (*Board, error) {
	var read *inky.EEPROM
	eeprom, err := readEEPROM(h)
	if err != nil {
		opts.Logger.Warn("inky eeprom could not be read", "error", err)
	} else {
		read = &eeprom
		if spec, ok := inky.SpecByVariant(eeprom.DisplayVariant); ok {
			if opts.Model != "" && opts.Model != spec.Model {
				opts.Logger.Warn("the board's eeprom names another display than the configured model, using the eeprom",
					"configured_model", opts.Model, "detected_model", spec.Model)
			}
			return openPanel(spec, inky.Detection{Source: inky.DetectedByEEPROM, EEPROM: read}, opts, h)
		}
		opts.Logger.Warn("inky eeprom names a display this daemon does not support",
			"display_variant", eeprom.DisplayVariant, "variant_name", eeprom.VariantName())
	}
	if opts.Model == "" {
		opts.Logger.Warn("no inky board was detected and no model is configured, using the mock panel")
		return openMock(opts)
	}
	spec, err := specByModel(opts.Model)
	if err != nil {
		return nil, err
	}
	return openPanel(spec, inky.Detection{Source: inky.DetectedByConfig, EEPROM: read}, opts, h)
}

func openPanel(spec inky.Spec, detection inky.Detection, opts Options, h host) (*Board, error) {
	hw, err := openHardware(spec, h)
	if err != nil {
		return nil, err
	}
	driver, err := opts.NewDriver(spec, hw.bus)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("board: create %s driver: %w", spec.Controller, err), hw.close())
	}
	b := &Board{
		Spec:      spec,
		Detection: detection,
		Driver:    driver,
		hardware:  hw,
	}
	if hw.led != nil {
		b.LED = hw.led
	}
	for i, button := range spec.Buttons {
		b.Buttons = append(b.Buttons, inky.ButtonPin{Name: button.Name, Pin: hw.buttons[i]})
	}
	return b, nil
}

func specByModel(model string) (inky.Spec, error) {
	spec, ok := inky.SpecByModel(model)
	if !ok {
		return inky.Spec{}, fmt.Errorf("board: %w: unknown model %q", errs.ErrInvalidArgument, model)
	}
	return spec, nil
}

func readEEPROM(h host) (inky.EEPROM, error) {
	bus, err := h.openI2C()
	if err != nil {
		return inky.EEPROM{}, fmt.Errorf("board: open I2C bus %d: %w", i2cBusNumber, err)
	}
	data := make([]byte, inky.EEPROMSize)
	txErr := bus.Tx(inky.EEPROMAddress, []byte{0x00, 0x00}, data)
	if err := errors.Join(txErr, bus.Close()); err != nil {
		return inky.EEPROM{}, fmt.Errorf("board: read inky eeprom at 0x%02x on I2C bus %d: %w", inky.EEPROMAddress, i2cBusNumber, err)
	}
	eeprom, err := inky.DecodeEEPROM(data)
	if err != nil {
		return inky.EEPROM{}, fmt.Errorf("board: %w", err)
	}
	return eeprom, nil
}
