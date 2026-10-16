package board

import (
	"context"
	"errors"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/inky/mock"
)

func TestOpenRejectsInvalidOptions(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Options)
	}{
		{"missing logger", func(o *Options) { o.Logger = nil }},
		{"missing driver factory", func(o *Options) { o.NewDriver = nil }},
		{"empty driver", func(o *Options) { o.Driver = "" }},
		{"unknown driver", func(o *Options) { o.Driver = "spidev" }},
		{"driver name in the wrong case", func(o *Options) { o.Driver = "Mock" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig()
			opts := r.options(DriverAuto, inky.ModelImpression73Spectra)
			tt.mutate(&opts)

			b, err := open(opts, r.host)
			require.ErrorIs(t, err, errs.ErrInvalidArgument)
			require.Nil(t, b)
			require.Empty(t, r.host.journal.list())
			require.Zero(t, r.drivers.calls)
		})
	}
}

func TestOpenMockDriver(t *testing.T) {
	tests := []struct {
		name      string
		model     string
		wantModel string
		wantLED   bool
	}{
		{"defaults to the 7.3 inch spectra panel", "", inky.ModelImpression73Spectra, true},
		{"uses the configured spectra model", inky.ModelImpression133Spectra, inky.ModelImpression133Spectra, true},
		{"has no led on a seven colour panel", inky.ModelImpression57, inky.ModelImpression57, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig()
			b, err := r.open(DriverMock, tt.model)
			require.NoError(t, err)

			spec := mustSpec(t, tt.wantModel)
			require.Equal(t, spec, b.Spec)
			require.Equal(t, inky.Detection{Source: inky.DetectedMock}, b.Detection)
			require.IsType(t, &mock.Driver{}, b.Driver)
			if tt.wantLED {
				require.IsType(t, &mock.LED{}, b.LED)
			} else {
				require.Nil(t, b.LED)
			}
			require.Len(t, b.Buttons, len(spec.Buttons))
			for i, button := range spec.Buttons {
				require.Equal(t, button.Name, b.Buttons[i].Name)
				require.IsType(t, mock.Button{}, b.Buttons[i].Pin)
			}

			require.Empty(t, r.host.journal.list())
			require.Zero(t, r.drivers.calls)
			require.Empty(t, r.logs.warnings())
			require.NoError(t, b.Close())
			require.NoError(t, b.Close())
		})
	}
}

func TestOpenWithTheMockDriverNeedsNoHardware(t *testing.T) {
	r := newRig()
	b, err := Open(r.options(DriverMock, inky.ModelImpression40Spectra))
	require.NoError(t, err)
	require.Equal(t, inky.ModelImpression40Spectra, b.Spec.Model)
	require.Equal(t, inky.Detection{Source: inky.DetectedMock}, b.Detection)
	require.IsType(t, &mock.Driver{}, b.Driver)
	require.Empty(t, r.logs.warnings())
	require.NoError(t, b.Close())
}

func TestOpenMockDriverRejectsAnUnknownModel(t *testing.T) {
	r := newRig()
	b, err := r.open(DriverMock, "impression-9.9")
	require.ErrorIs(t, err, errs.ErrInvalidArgument)
	require.ErrorContains(t, err, "impression-9.9")
	require.Nil(t, b)
}

func TestOpenMockDriverWritesFramesToTheMockDirectory(t *testing.T) {
	r := newRig()
	opts := r.options(DriverMock, "")
	opts.MockDir = filepath.Join(t.TempDir(), "frames")
	b, err := open(opts, r.host)
	require.NoError(t, err)

	frame := image.NewPaletted(b.Spec.Bounds(), b.Spec.NominalPalette())
	show := inky.ShowOptions{Speed: inky.SpeedNormal, Border: inky.InkWhite}
	require.NoError(t, b.Driver.Show(context.Background(), frame, show))
	require.FileExists(t, filepath.Join(opts.MockDir, mock.FrameFile))
}

func TestOpenMockDriverReportsAnUnusableMockDirectory(t *testing.T) {
	r := newRig()
	opts := r.options(DriverMock, "")
	file := filepath.Join(t.TempDir(), "occupied")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	opts.MockDir = filepath.Join(file, "frames")

	b, err := open(opts, r.host)
	require.Error(t, err)
	require.Nil(t, b)
}

func TestOpenAutoDetection(t *testing.T) {
	const unsupportedVariant = 1

	tests := []struct {
		name       string
		prepare    func(*fakeHost)
		model      string
		wantModel  string
		wantSource inky.DetectionSource
		wantEEPROM bool
		wantWarns  int
		wantErr    bool
	}{
		{
			name:       "eeprom names a supported display",
			prepare:    func(h *fakeHost) { h.i2c.answer(eepromBytes(22)) },
			wantModel:  inky.ModelImpression73Spectra,
			wantSource: inky.DetectedByEEPROM,
			wantEEPROM: true,
		},
		{
			name:       "eeprom wins over a different configured model and says so",
			prepare:    func(h *fakeHost) { h.i2c.answer(eepromBytes(14)) },
			model:      inky.ModelImpression133Spectra,
			wantModel:  inky.ModelImpression57,
			wantSource: inky.DetectedByEEPROM,
			wantEEPROM: true,
			wantWarns:  1,
		},
		{
			name:       "eeprom agrees with the configured model",
			prepare:    func(h *fakeHost) { h.i2c.answer(eepromBytes(14)) },
			model:      inky.ModelImpression57,
			wantModel:  inky.ModelImpression57,
			wantSource: inky.DetectedByEEPROM,
			wantEEPROM: true,
		},
		{
			name:    "supported display with an unknown model",
			prepare: func(h *fakeHost) { h.i2c.answer(eepromBytes(27)) },
			model:   "impression-9.9",
			wantErr: true,
		},
		{
			name:       "unsupported display with a configured model",
			prepare:    func(h *fakeHost) { h.i2c.answer(eepromBytes(unsupportedVariant)) },
			model:      inky.ModelImpression40,
			wantModel:  inky.ModelImpression40,
			wantSource: inky.DetectedByConfig,
			wantEEPROM: true,
			wantWarns:  1,
		},
		{
			name:       "unsupported display without a model",
			prepare:    func(h *fakeHost) { h.i2c.answer(eepromBytes(unsupportedVariant)) },
			wantModel:  inky.ModelImpression73Spectra,
			wantSource: inky.DetectedMock,
			wantWarns:  2,
		},
		{
			name:    "unsupported display with an unknown model",
			prepare: func(h *fakeHost) { h.i2c.answer(eepromBytes(unsupportedVariant)) },
			model:   "impression-9.9",
			wantErr: true,
		},
		{
			name:       "blank eeprom with a configured model",
			prepare:    func(h *fakeHost) { h.i2c.answer(make([]byte, inky.EEPROMSize)) },
			model:      inky.ModelImpression73,
			wantModel:  inky.ModelImpression73,
			wantSource: inky.DetectedByConfig,
			wantEEPROM: true,
			wantWarns:  1,
		},
		{
			name:       "unreadable eeprom with a configured model",
			prepare:    func(*fakeHost) {},
			model:      inky.ModelImpression40Spectra,
			wantModel:  inky.ModelImpression40Spectra,
			wantSource: inky.DetectedByConfig,
			wantWarns:  1,
		},
		{
			name:       "unreadable eeprom without a model",
			prepare:    func(*fakeHost) {},
			wantModel:  inky.ModelImpression73Spectra,
			wantSource: inky.DetectedMock,
			wantWarns:  2,
		},
		{
			name:    "unreadable eeprom with an unknown model",
			prepare: func(*fakeHost) {},
			model:   "impression-9.9",
			wantErr: true,
		},
		{
			name:       "missing i2c bus with a configured model",
			prepare:    func(h *fakeHost) { h.i2cErr = errors.New("fake i2c: bus is not configured") },
			model:      inky.ModelImpression57,
			wantModel:  inky.ModelImpression57,
			wantSource: inky.DetectedByConfig,
			wantWarns:  1,
		},
		{
			name:       "missing i2c bus without a model",
			prepare:    func(h *fakeHost) { h.i2cErr = errors.New("fake i2c: bus is not configured") },
			wantModel:  inky.ModelImpression73Spectra,
			wantSource: inky.DetectedMock,
			wantWarns:  2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig()
			tt.prepare(r.host)

			b, err := r.open(DriverAuto, tt.model)
			require.Len(t, r.logs.warnings(), tt.wantWarns)
			require.Equal(t, r.host.i2c.opens, r.host.i2c.closes)
			if tt.wantErr {
				require.ErrorIs(t, err, errs.ErrInvalidArgument)
				require.ErrorContains(t, err, tt.model)
				require.Nil(t, b)
				require.Zero(t, r.host.i2c.opens)
				require.Zero(t, r.host.spi.opens)
				require.Empty(t, r.host.claimed())
				require.Zero(t, r.drivers.calls)
				return
			}
			require.NoError(t, err)
			require.Equal(t, mustSpec(t, tt.wantModel), b.Spec)
			require.Equal(t, tt.wantSource, b.Detection.Source)
			if tt.wantEEPROM {
				require.NotNil(t, b.Detection.EEPROM)
				require.Equal(t, r.host.i2c.data[6], b.Detection.EEPROM.DisplayVariant)
			} else {
				require.Nil(t, b.Detection.EEPROM)
			}

			if tt.wantSource == inky.DetectedMock {
				require.IsType(t, &mock.Driver{}, b.Driver)
				require.Zero(t, r.drivers.calls)
				require.Zero(t, r.host.spi.opens)
				require.Empty(t, r.host.claimed())
			} else {
				require.IsType(t, stubDriver{}, b.Driver)
				require.Equal(t, 1, r.drivers.calls)
				require.Equal(t, b.Spec, r.drivers.spec)
				require.NotNil(t, r.drivers.bus)
				require.Equal(t, 1, r.host.spi.opens)
			}
			require.NoError(t, b.Close())
			r.host.requireReleased(t)
		})
	}
}

func TestOpenAutoMapsEveryKnownVariant(t *testing.T) {
	for _, spec := range inky.Models() {
		for _, variant := range spec.Variants {
			r := newRig()
			r.host.i2c.answer(eepromBytes(variant))

			b, err := r.open(DriverAuto, "")
			require.NoError(t, err)
			require.Equal(t, spec.Model, b.Spec.Model, "variant %d", variant)
			require.Equal(t, inky.DetectedByEEPROM, b.Detection.Source)
			require.Equal(t, inky.EEPROM{
				Width:          800,
				Height:         480,
				Colour:         6,
				PCBVariant:     12,
				DisplayVariant: variant,
				WriteTime:      eepromWriteTime,
			}, *b.Detection.EEPROM)
			require.Empty(t, r.logs.warnings())
			require.NoError(t, b.Close())
		}
	}
}

func TestOpenAutoExplainsTheMockFallback(t *testing.T) {
	r := newRig()
	b, err := r.open(DriverAuto, "")
	require.NoError(t, err)
	require.Equal(t, inky.DetectedMock, b.Detection.Source)

	var warnings []slog.Record
	for _, record := range r.logs.records {
		if record.Level == slog.LevelWarn {
			warnings = append(warnings, record)
		}
	}
	require.Len(t, warnings, 2)
	require.Contains(t, warnings[0].Message, "eeprom could not be read")
	var cause string
	warnings[0].Attrs(func(attr slog.Attr) bool {
		if attr.Key == "error" {
			cause = attr.Value.String()
		}
		return true
	})
	require.Contains(t, cause, errNoEEPROM.Error())
	require.Contains(t, warnings[1].Message, "mock panel")
}

func TestReadEEPROM(t *testing.T) {
	t.Run("reads the identity block in one transaction", func(t *testing.T) {
		h := newFakeHost()
		h.i2c.answer(eepromBytes(22))

		eeprom, err := readEEPROM(h)
		require.NoError(t, err)
		require.Equal(t, uint8(22), eeprom.DisplayVariant)
		require.Equal(t, uint16(800), eeprom.Width)
		require.Equal(t, uint16(480), eeprom.Height)
		require.Equal(t, eepromWriteTime, eeprom.WriteTime)
		require.Equal(t, uint16(0x50), h.i2c.addr)
		require.Equal(t, []byte{0x00, 0x00}, h.i2c.written)
		require.Equal(t, 29, h.i2c.readLen)
		require.Equal(t, []string{"i2c open", "i2c tx", "i2c close"}, h.journal.list())
	})

	t.Run("reports a missing bus", func(t *testing.T) {
		h := newFakeHost()
		h.i2cErr = errors.New("fake i2c: bus is not configured")

		_, err := readEEPROM(h)
		require.ErrorIs(t, err, h.i2cErr)
		require.ErrorContains(t, err, "I2C bus 1")
		require.Empty(t, h.journal.list())
	})

	t.Run("reports a silent device and closes the bus", func(t *testing.T) {
		h := newFakeHost()

		_, err := readEEPROM(h)
		require.ErrorIs(t, err, errNoEEPROM)
		require.ErrorContains(t, err, "0x50")
		require.Equal(t, 1, h.i2c.closes)
	})

	t.Run("reports a bus that fails to close", func(t *testing.T) {
		h := newFakeHost()
		h.i2c.answer(eepromBytes(22))
		h.i2c.closeErr = errors.New("fake i2c: close failed")

		_, err := readEEPROM(h)
		require.ErrorIs(t, err, h.i2c.closeErr)
		require.Equal(t, 1, h.i2c.closes)
	})
}
