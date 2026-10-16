package spectra6

import (
	"context"
	"errors"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/inky/inkytest"
)

var models = []string{
	inky.ModelImpression73Spectra,
	inky.ModelImpression40Spectra,
	inky.ModelImpression133Spectra,
}

func specFor(t *testing.T, model string) inky.Spec {
	t.Helper()
	spec, ok := inky.SpecByModel(model)
	require.True(t, ok)
	return spec
}

func newDriver(t *testing.T, spec inky.Spec, bus inky.Bus) inky.Driver {
	t.Helper()
	driver, err := New(spec, bus)
	require.NoError(t, err)
	return driver
}

func options(region *image.Rectangle) inky.ShowOptions {
	return inky.ShowOptions{Region: region, Speed: inky.SpeedNormal, Border: inky.InkWhite}
}

type sent struct {
	register string
	data     string
}

func commands(trace string) []sent {
	lines := strings.Split(strings.TrimSuffix(trace, "\n"), "\n")
	var out []sent
	for i, line := range lines {
		if !strings.HasPrefix(line, "tx ") || (i > 0 && lines[i-1] == "set dc 1") {
			continue
		}
		c := sent{register: strings.TrimPrefix(line, "tx ")}
		if i+2 < len(lines) && lines[i+1] == "set dc 1" {
			c.data = strings.TrimPrefix(lines[i+2], "tx ")
		}
		out = append(out, c)
	}
	return out
}

func payloads(trace, register string) []string {
	var out []string
	for _, c := range commands(trace) {
		if c.register == register {
			out = append(out, c.data)
		}
	}
	return out
}

func TestShowReproducesReferenceTraces(t *testing.T) {
	controllers := []inky.Controller{inky.ControllerE673, inky.ControllerE640, inky.ControllerEL133UF1}
	for _, controller := range controllers {
		for _, sc := range inkytest.Scenarios(t, controller) {
			t.Run(sc.Name, func(t *testing.T) {
				sc.Run(t, New)
			})
		}
	}
}

func TestNewRejectsSpecsItCannotDrive(t *testing.T) {
	bus := inkytest.NewBus(specFor(t, inky.ModelImpression73Spectra), inkytest.BusyScript{})

	for _, model := range []string{inky.ModelImpression57, inky.ModelImpression40, inky.ModelImpression73} {
		_, err := New(specFor(t, model), bus)
		require.ErrorContains(t, err, "not a Spectra 6 controller", model)
	}

	resized := specFor(t, inky.ModelImpression73Spectra)
	resized.Width = 640
	_, err := New(resized, bus)
	require.ErrorContains(t, err, "800x480")

	swapped := specFor(t, inky.ModelImpression40Spectra)
	swapped.Width, swapped.Height = swapped.Height, swapped.Width
	_, err = New(swapped, bus)
	require.ErrorContains(t, err, "600x400")

	recoloured := specFor(t, inky.ModelImpression73Spectra)
	recoloured.Palette = specFor(t, inky.ModelImpression73).Palette
	_, err = New(recoloured, bus)
	require.ErrorContains(t, err, "orange")

	stretched := specFor(t, inky.ModelImpression133Spectra)
	stretched.Height = 1600
	_, err = New(stretched, bus)
	require.ErrorContains(t, err, "1600x1200")

	oneChip := specFor(t, inky.ModelImpression133Spectra)
	oneChip.Pins.CS = oneChip.Pins.CS[:1]
	_, err = New(oneChip, bus)
	require.ErrorContains(t, err, "two chip-select lines")

	for _, model := range models {
		driver, err := New(specFor(t, model), bus)
		require.NoError(t, err, model)
		require.NotNil(t, driver, model)
	}
}

func TestShowRejectsInvalidInputBeforeTouchingTheBus(t *testing.T) {
	for _, model := range models {
		spec := specFor(t, model)
		good := inkytest.Frame(spec)

		small := image.NewPaletted(image.Rect(0, 0, 16, 16), spec.NominalPalette())
		foreignInk := inkytest.Frame(spec)
		foreignInk.Pix[len(foreignInk.Pix)-1] = uint8(len(spec.Palette))
		outside := image.Rect(spec.Width-4, 0, spec.Width+4, 8)
		negative := image.Rect(-1, 0, 8, 8)
		empty := image.Rect(8, 8, 8, 16)

		cases := []struct {
			name  string
			frame *image.Paletted
			opts  inky.ShowOptions
		}{
			{"missing frame", nil, options(nil)},
			{"frame of the wrong size", small, options(nil)},
			{"pixel outside the palette", foreignInk, options(nil)},
			{"speed left unset", good, inky.ShowOptions{Border: inky.InkWhite}},
			{"unknown speed", good, inky.ShowOptions{Speed: inky.Speed(9), Border: inky.InkWhite}},
			{"border left unset", good, inky.ShowOptions{Speed: inky.SpeedNormal}},
			{"border ink the panel lacks", good, inky.ShowOptions{Speed: inky.SpeedNormal, Border: inky.InkOrange}},
			{"region past the right edge", good, options(&outside)},
			{"region with a negative origin", good, options(&negative)},
			{"empty region", good, options(&empty)},
		}
		for _, c := range cases {
			t.Run(model+"/"+c.name, func(t *testing.T) {
				bus := inkytest.NewBus(spec, inkytest.BusyScript{})
				err := newDriver(t, spec, bus).Show(context.Background(), c.frame, c.opts)
				require.ErrorContains(t, err, "spectra6: ")
				require.Zero(t, bus.Operations())
			})
		}

		t.Run(model+"/cancelled context", func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			bus := inkytest.NewBus(spec, inkytest.BusyScript{})
			err := newDriver(t, spec, bus).Show(ctx, good, options(nil))
			require.ErrorIs(t, err, context.Canceled)
			require.Zero(t, bus.Operations())
		})
	}
}

func TestShowRejectsASpeedTheControllerCannotSet(t *testing.T) {
	for _, model := range models {
		t.Run(model, func(t *testing.T) {
			spec := specFor(t, model)
			spec.Speeds = append(spec.Speeds, inky.Speed(9))
			bus := inkytest.NewBus(spec, inkytest.BusyScript{})
			opts := inky.ShowOptions{Speed: inky.Speed(9), Border: inky.InkWhite}
			err := newDriver(t, spec, bus).Show(context.Background(), inkytest.Frame(spec), opts)
			require.ErrorContains(t, err, "no frame rate setting")
			require.Zero(t, bus.Operations())
		})
	}
}

func TestShowSendsHandDerivedWindowsAndPixels(t *testing.T) {
	disabled := "000000000000000000"
	cases := []struct {
		name    string
		model   string
		region  image.Rectangle
		windows []string
		data    []string
	}{
		{
			name:    "upright pixel",
			model:   inky.ModelImpression73Spectra,
			region:  image.Rect(5, 7, 6, 8),
			windows: []string{"000400070007000701", disabled},
			data:    []string{"6262"},
		},
		{
			name:    "turned pixel",
			model:   inky.ModelImpression40Spectra,
			region:  image.Rect(5, 7, 6, 8),
			windows: []string{"0188018b0005000501", disabled},
			data:    []string{"2356"},
		},
		{
			name:    "split panel pixel",
			model:   inky.ModelImpression133Spectra,
			region:  image.Rect(3, 601, 4, 602),
			windows: []string{"049004af0001000101", "0000001f0000000001", disabled},
			data:    []string{"35601235601235600123560123560123", "12356012356012355601235601235601"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			spec := specFor(t, c.model)
			bus := inkytest.NewBus(spec, inkytest.BusyScript{})
			require.NoError(t, newDriver(t, spec, bus).Show(context.Background(), inkytest.Frame(spec), options(&c.region)))
			require.Equal(t, c.windows, payloads(bus.Trace(), "83"))
			require.Equal(t, c.data, payloads(bus.Trace(), "10"))
		})
	}
}

func TestShowMapsSpeedAndBorderToRegisters(t *testing.T) {
	cases := []struct {
		model  string
		speed  inky.Speed
		border inky.Ink
		pll    string
		cdi    string
	}{
		{inky.ModelImpression73Spectra, inky.SpeedNormal, inky.InkBlack, "08", "1f"},
		{inky.ModelImpression73Spectra, inky.SpeedMedium, inky.InkYellow, "04", "5f"},
		{inky.ModelImpression40Spectra, inky.SpeedFast, inky.InkBlue, "07", "bf"},
		{inky.ModelImpression40Spectra, inky.SpeedNormal, inky.InkGreen, "08", "df"},
		{inky.ModelImpression133Spectra, inky.SpeedMedium, inky.InkRed, "04", "77"},
		{inky.ModelImpression133Spectra, inky.SpeedFast, inky.InkGreen, "07", "d7"},
	}
	for _, c := range cases {
		t.Run(c.model+"/"+c.speed.String()+"/"+c.border.String(), func(t *testing.T) {
			spec := specFor(t, c.model)
			region := image.Rect(0, 0, 8, 8)
			bus := inkytest.NewBus(spec, inkytest.BusyScript{})
			opts := inky.ShowOptions{Region: &region, Speed: c.speed, Border: c.border}
			require.NoError(t, newDriver(t, spec, bus).Show(context.Background(), inkytest.Frame(spec), opts))
			require.Equal(t, []string{c.pll}, payloads(bus.Trace(), "30"))
			require.Equal(t, c.cdi, payloads(bus.Trace(), "50")[0])
		})
	}
}

type probe struct {
	*inkytest.Bus
	dataMode bool
	marks    []int
}

func (p *probe) mark() {
	p.marks = append(p.marks, p.Bus.Operations()+1)
}

func (p *probe) Set(line inky.Line, high bool) error {
	if line == inky.LineReset {
		p.mark()
	}
	if line == inky.LineDC {
		p.dataMode = high
	}
	return p.Bus.Set(line, high)
}

func (p *probe) Ready() (bool, error) {
	p.mark()
	return p.Bus.Ready()
}

func (p *probe) Tx(data []byte) error {
	if !p.dataMode {
		p.mark()
	}
	return p.Bus.Tx(data)
}

func (p *probe) Sleep(ctx context.Context, d time.Duration) error {
	p.mark()
	return p.Bus.Sleep(ctx, d)
}

func TestShowStopsAtTheFirstBusError(t *testing.T) {
	failure := errors.New("bus fault")
	region := image.Rect(8, 16, 40, 48)

	failAt := func(t *testing.T, spec inky.Spec, script inkytest.BusyScript, frame *image.Paletted, operation int) {
		t.Helper()
		bus := inkytest.NewBus(spec, script)
		bus.FailAt(operation, failure)
		err := newDriver(t, spec, bus).Show(context.Background(), frame, options(&region))
		require.ErrorIs(t, err, failure, "operation %d", operation)
		require.ErrorContains(t, err, "spectra6: ", "operation %d", operation)
		require.Equal(t, operation, bus.Operations(), "operation %d", operation)
	}

	t.Run("every operation on the small panel", func(t *testing.T) {
		spec := specFor(t, inky.ModelImpression40Spectra)
		frame := inkytest.Frame(spec)
		script := inkytest.BusyScript{
			Reset: 100 * time.Millisecond,
			After: map[byte]time.Duration{regPON: 100 * time.Millisecond, regDRF: 300 * time.Millisecond, regPOF: 100 * time.Millisecond},
		}
		clean := inkytest.NewBus(spec, script)
		require.NoError(t, newDriver(t, spec, clean).Show(context.Background(), frame, options(&region)))
		require.Greater(t, clean.Operations(), 100)

		for operation := 1; operation <= clean.Operations(); operation++ {
			failAt(t, spec, script, frame, operation)
		}
	})

	for _, model := range []string{inky.ModelImpression73Spectra, inky.ModelImpression133Spectra} {
		t.Run("every command and wait on "+model, func(t *testing.T) {
			spec := specFor(t, model)
			frame := inkytest.Frame(spec)
			script := inkytest.BusyScript{After: map[byte]time.Duration{regDRF: 100 * time.Millisecond}}
			clean := &probe{Bus: inkytest.NewBus(spec, script)}
			require.NoError(t, newDriver(t, spec, clean).Show(context.Background(), frame, options(&region)))
			require.Greater(t, len(clean.marks), 30)
			require.Less(t, len(clean.marks), 60)

			for _, operation := range append(clean.marks, clean.Operations()-1, clean.Operations()) {
				failAt(t, spec, script, frame, operation)
			}
		})
	}
}

func TestShowFinishesARefreshThatIsCancelledAfterItStarted(t *testing.T) {
	moments := map[string]time.Duration{"during the reset pulse": 0, "during the refresh": 5 * time.Second}
	for _, model := range models {
		for moment, cancelAt := range moments {
			t.Run(model+"/"+moment, func(t *testing.T) {
				spec := specFor(t, model)
				region := image.Rect(0, 0, 32, 32)
				script := inkytest.BusyScript{After: map[byte]time.Duration{regDRF: 20 * time.Second}}

				uninterrupted := inkytest.NewBus(spec, script)
				require.NoError(t, newDriver(t, spec, uninterrupted).Show(context.Background(), inkytest.Frame(spec), options(&region)))

				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				bus := inkytest.NewBus(spec, script)
				bus.OnSleep = func(elapsed time.Duration) {
					if elapsed >= cancelAt {
						cancel()
					}
				}
				require.NoError(t, newDriver(t, spec, bus).Show(ctx, inkytest.Frame(spec), options(&region)))
				require.ErrorIs(t, ctx.Err(), context.Canceled)
				require.Equal(t, uninterrupted.Trace(), bus.Trace())

				sentCommands := commands(bus.Trace())
				require.Contains(t, sentCommands, sent{register: "02", data: "00"})
			})
		}
	}
}

func TestShowReportsARefreshThatOutlastsItsTimeout(t *testing.T) {
	cases := []struct {
		model   string
		timeout time.Duration
	}{
		{inky.ModelImpression73Spectra, 40 * time.Second},
		{inky.ModelImpression40Spectra, 40 * time.Second},
		{inky.ModelImpression133Spectra, 65 * time.Second},
	}
	for _, c := range cases {
		spec := specFor(t, c.model)
		frame := inkytest.Frame(spec)
		region := image.Rect(0, 0, 32, 32)

		t.Run(c.model+"/released exactly at the timeout", func(t *testing.T) {
			bus := inkytest.NewBus(spec, inkytest.BusyScript{After: map[byte]time.Duration{regDRF: c.timeout}})
			require.NoError(t, newDriver(t, spec, bus).Show(context.Background(), frame, options(&region)))
		})

		t.Run(c.model+"/still busy at the timeout", func(t *testing.T) {
			bus := inkytest.NewBus(spec, inkytest.BusyScript{After: map[byte]time.Duration{regDRF: c.timeout + time.Millisecond}})
			err := newDriver(t, spec, bus).Show(context.Background(), frame, options(&region))
			require.ErrorIs(t, err, inky.ErrRefreshTimeout)
			require.ErrorContains(t, err, c.timeout.String())

			sentCommands := commands(bus.Trace())
			require.Equal(t, sent{register: "83", data: "000000000000000000"}, sentCommands[len(sentCommands)-1])
			require.Equal(t, []string{"00"}, payloads(bus.Trace(), "02"))
		})
	}
}

func TestShowToleratesTimeoutsOutsideTheRefreshWait(t *testing.T) {
	for _, model := range models {
		t.Run(model, func(t *testing.T) {
			spec := specFor(t, model)
			region := image.Rect(0, 0, 32, 32)
			script := inkytest.BusyScript{
				Reset: 3 * time.Second,
				After: map[byte]time.Duration{regPON: 3 * time.Second, regPOF: 3 * time.Second},
			}
			bus := inkytest.NewBus(spec, script)
			require.NoError(t, newDriver(t, spec, bus).Show(context.Background(), inkytest.Frame(spec), options(&region)))
		})
	}
}

func TestShowKeepsNoStateBetweenRefreshes(t *testing.T) {
	cases := []struct {
		name   string
		model  string
		region *image.Rectangle
	}{
		{"upright full", inky.ModelImpression73Spectra, nil},
		{"turned full", inky.ModelImpression40Spectra, nil},
		{"turned region", inky.ModelImpression40Spectra, &image.Rectangle{Min: image.Pt(40, 40), Max: image.Pt(90, 70)}},
		{"split panel region", inky.ModelImpression133Spectra, &image.Rectangle{Min: image.Pt(700, 580), Max: image.Pt(760, 640)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			spec := specFor(t, c.model)
			frame := inkytest.Frame(spec)
			untouched := inkytest.Frame(spec)
			script := inkytest.BusyScript{
				Reset: 50 * time.Millisecond,
				After: map[byte]time.Duration{regPON: 50 * time.Millisecond, regDRF: 2 * time.Second, regPOF: 50 * time.Millisecond},
			}
			bus := inkytest.NewBus(spec, script)
			driver := newDriver(t, spec, bus)

			require.NoError(t, driver.Show(context.Background(), frame, options(c.region)))
			first := bus.Trace()
			require.NoError(t, driver.Show(context.Background(), frame, options(c.region)))

			require.Equal(t, first+first, bus.Trace())
			require.Equal(t, untouched.Pix, frame.Pix)
		})
	}
}
