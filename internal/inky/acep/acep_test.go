package acep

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

var sevenColourModels = []string{inky.ModelImpression57, inky.ModelImpression40, inky.ModelImpression73}

func specFor(t *testing.T, model string) inky.Spec {
	t.Helper()
	spec, ok := inky.SpecByModel(model)
	require.True(t, ok)
	return spec
}

func standardOptions() inky.ShowOptions {
	return inky.ShowOptions{Speed: inky.SpeedNormal, Border: inky.InkWhite}
}

func lines(entries ...string) string {
	return strings.Join(entries, "\n") + "\n"
}

type capturingBus struct {
	*inkytest.Bus
	transfers [][]byte
}

func (b *capturingBus) Tx(data []byte) error {
	b.transfers = append(b.transfers, append([]byte(nil), data...))
	return b.Bus.Tx(data)
}

func TestShowReproducesReferenceTraces(t *testing.T) {
	for _, controller := range []inky.Controller{inky.ControllerUC8159, inky.ControllerAC073TC1A} {
		for _, sc := range inkytest.Scenarios(t, controller) {
			t.Run(sc.Name, func(t *testing.T) { sc.Run(t, New) })
		}
	}
}

func TestUC8159OpensWithResetAndPanelGeometry(t *testing.T) {
	cases := []struct {
		model      string
		resolution string
		panel      string
	}{
		{inky.ModelImpression57, "tx 025801c0", "tx ef08"},
		{inky.ModelImpression40, "tx 02800190", "tx af08"},
	}
	for _, c := range cases {
		t.Run(c.model, func(t *testing.T) {
			spec := specFor(t, c.model)
			bus := inkytest.NewBus(spec, inkytest.BusyScript{})
			driver, err := New(spec, bus)
			require.NoError(t, err)
			require.NoError(t, driver.Show(context.Background(), inkytest.Frame(spec), standardOptions()))

			opening := lines(
				"set reset 0",
				"sleep 100000000",
				"set reset 1",
				"sleep 1100000000",
				"set cs0 0",
				"tx 61",
				"set cs0 1",
				"set cs0 0",
				"set dc 1",
				c.resolution,
				"set cs0 1",
				"set cs0 0",
				"set dc 0",
				"tx 00",
				"set cs0 1",
				"set cs0 0",
				"set dc 1",
				c.panel,
				"set cs0 1",
			)
			closing := lines(
				"set cs0 0",
				"set dc 0",
				"tx 04",
				"set cs0 1",
				"sleep 200000000",
				"set cs0 0",
				"tx 12",
				"set cs0 1",
				"sleep 32000000000",
				"set cs0 0",
				"tx 02",
				"set cs0 1",
				"sleep 200000000",
			)
			trace := bus.Trace()
			require.True(t, strings.HasPrefix(trace, opening), trace[:min(len(trace), 2*len(opening))])
			require.True(t, strings.HasSuffix(trace, closing), trace[max(0, len(trace)-2*len(closing)):])
			require.Equal(t, 33600*time.Millisecond, bus.Elapsed())
		})
	}
}

func TestAC073TC1AResetsTwiceAndSendsPhaseArguments(t *testing.T) {
	spec := specFor(t, inky.ModelImpression73)
	bus := inkytest.NewBus(spec, inkytest.BusyScript{})
	driver, err := New(spec, bus)
	require.NoError(t, err)
	require.NoError(t, driver.Show(context.Background(), inkytest.Frame(spec), standardOptions()))

	opening := lines(
		"set reset 0",
		"sleep 100000000",
		"set reset 1",
		"sleep 100000000",
		"set reset 0",
		"sleep 100000000",
		"set reset 1",
		"sleep 1000000000",
		"set cs0 0",
		"tx aa",
		"set cs0 1",
		"set cs0 0",
		"set dc 1",
		"tx 495520080918",
		"set cs0 1",
	)
	closing := lines(
		"set cs0 0",
		"set dc 0",
		"tx 04",
		"set cs0 1",
		"sleep 400000000",
		"set cs0 0",
		"tx 12",
		"set cs0 1",
		"set cs0 0",
		"set dc 1",
		"tx 00",
		"set cs0 1",
		"sleep 45000000000",
		"set cs0 0",
		"set dc 0",
		"tx 02",
		"set cs0 1",
		"set cs0 0",
		"set dc 1",
		"tx 00",
		"set cs0 1",
		"sleep 400000000",
	)
	trace := bus.Trace()
	require.True(t, strings.HasPrefix(trace, opening), trace[:min(len(trace), 2*len(opening))])
	require.True(t, strings.HasSuffix(trace, closing), trace[max(0, len(trace)-2*len(closing)):])
	require.Equal(t, 47100*time.Millisecond, bus.Elapsed())
}

func TestBorderInkSetsTheBorderBitsOfCDI(t *testing.T) {
	cases := map[inky.Ink]string{
		inky.InkBlack:  "tx 17",
		inky.InkWhite:  "tx 37",
		inky.InkGreen:  "tx 57",
		inky.InkBlue:   "tx 77",
		inky.InkRed:    "tx 97",
		inky.InkYellow: "tx b7",
		inky.InkOrange: "tx d7",
	}
	for _, model := range sevenColourModels {
		spec := specFor(t, model)
		frame := inkytest.Frame(spec)
		for border, cdi := range cases {
			bus := inkytest.NewBus(spec, inkytest.BusyScript{})
			driver, err := New(spec, bus)
			require.NoError(t, err)
			require.NoError(t, driver.Show(context.Background(), frame, inky.ShowOptions{Speed: inky.SpeedNormal, Border: border}))
			require.Contains(t, bus.Trace(), lines("tx 50", "set cs0 1", "set cs0 0", "set dc 1", cdi, "set cs0 1"), "%s %s", model, border)
		}
	}
}

func TestFrameIsPackedTwoPixelsPerByteHighNibbleFirst(t *testing.T) {
	for _, model := range sevenColourModels {
		t.Run(model, func(t *testing.T) {
			spec := specFor(t, model)
			white, ok := spec.InkIndex(inky.InkWhite)
			require.True(t, ok)
			require.Equal(t, uint8(1), white)

			frame := image.NewPaletted(spec.Bounds(), spec.NominalPalette())
			for i := range frame.Pix {
				frame.Pix[i] = white
			}
			last := len(frame.Pix) - 1
			frame.Pix[0], frame.Pix[1] = 4, 5
			frame.Pix[2], frame.Pix[3] = 0, 6
			frame.Pix[spec.Width], frame.Pix[spec.Width+1] = 6, 0
			frame.Pix[last-1], frame.Pix[last] = 2, 3
			before := append([]uint8(nil), frame.Pix...)

			bus := &capturingBus{Bus: inkytest.NewBus(spec, inkytest.BusyScript{})}
			driver, err := New(spec, bus)
			require.NoError(t, err)
			require.NoError(t, driver.Show(context.Background(), frame, standardOptions()))
			require.Equal(t, before, frame.Pix)

			var packed []byte
			for i, transfer := range bus.transfers {
				if len(transfer) == 1 && transfer[0] == cmdDTM {
					packed = bus.transfers[i+1]
				}
			}
			require.Len(t, packed, spec.Width*spec.Height/2)
			require.Equal(t, []byte{0x45, 0x06, 0x11}, packed[:3])
			require.Equal(t, []byte{0x60, 0x11}, packed[spec.Width/2:spec.Width/2+2])
			require.Equal(t, []byte{0x11, 0x23}, packed[len(packed)-2:])
		})
	}
}

func TestReferenceFrameIsLeftUntouched(t *testing.T) {
	for _, model := range sevenColourModels {
		spec := specFor(t, model)
		frame := inkytest.Frame(spec)
		before := append([]uint8(nil), frame.Pix...)
		driver, err := New(spec, inkytest.NewBus(spec, inkytest.BusyScript{}))
		require.NoError(t, err)
		require.NoError(t, driver.Show(context.Background(), frame, standardOptions()))
		require.Equal(t, before, frame.Pix, model)
	}
}

func TestNewRejectsUnsupportedPanels(t *testing.T) {
	wrongUC8159 := specFor(t, inky.ModelImpression57)
	wrongUC8159.Width, wrongUC8159.Height = 800, 480
	swappedUC8159 := specFor(t, inky.ModelImpression57)
	swappedUC8159.Width, swappedUC8159.Height = 448, 600
	wrongAC073TC1A := specFor(t, inky.ModelImpression73)
	wrongAC073TC1A.Width, wrongAC073TC1A.Height = 600, 448

	cases := map[string]inky.Spec{
		"spectra 7.3":            specFor(t, inky.ModelImpression73Spectra),
		"spectra 4.0":            specFor(t, inky.ModelImpression40Spectra),
		"spectra 13.3":           specFor(t, inky.ModelImpression133Spectra),
		"empty spec":             {},
		"uc8159 at 800x480":      wrongUC8159,
		"uc8159 turned sideways": swappedUC8159,
		"ac073tc1a at 600x448":   wrongAC073TC1A,
	}
	for name, spec := range cases {
		t.Run(name, func(t *testing.T) {
			driver, err := New(spec, inkytest.NewBus(spec, inkytest.BusyScript{}))
			require.Error(t, err)
			require.Nil(t, driver)
		})
	}
}

func TestNewAcceptsEverySevenColourModel(t *testing.T) {
	for _, model := range sevenColourModels {
		spec := specFor(t, model)
		driver, err := New(spec, inkytest.NewBus(spec, inkytest.BusyScript{}))
		require.NoError(t, err, model)
		require.NotNil(t, driver, model)
	}
}

func TestShowRejectsInvalidRequestsBeforeTouchingTheBus(t *testing.T) {
	for _, model := range sevenColourModels {
		spec := specFor(t, model)
		good := inkytest.Frame(spec)

		small := image.NewPaletted(image.Rect(0, 0, spec.Width-2, spec.Height), spec.NominalPalette())
		shifted := image.NewPaletted(spec.Bounds().Add(image.Pt(1, 0)), spec.NominalPalette())
		eighthInk := inkytest.Frame(spec)
		eighthInk.Pix[len(eighthInk.Pix)-1] = 7
		region := image.Rect(0, 0, 16, 16)

		cases := []struct {
			name  string
			frame *image.Paletted
			opts  inky.ShowOptions
		}{
			{"nil frame", nil, standardOptions()},
			{"narrow frame", small, standardOptions()},
			{"offset frame", shifted, standardOptions()},
			{"ink index past the palette", eighthInk, standardOptions()},
			{"fast speed", good, inky.ShowOptions{Speed: inky.SpeedFast, Border: inky.InkWhite}},
			{"medium speed", good, inky.ShowOptions{Speed: inky.SpeedMedium, Border: inky.InkWhite}},
			{"unset speed", good, inky.ShowOptions{Border: inky.InkWhite}},
			{"partial region", good, inky.ShowOptions{Speed: inky.SpeedNormal, Border: inky.InkWhite, Region: &region}},
			{"unset border", good, inky.ShowOptions{Speed: inky.SpeedNormal}},
			{"unknown border", good, inky.ShowOptions{Speed: inky.SpeedNormal, Border: inky.Ink(42)}},
		}
		for _, c := range cases {
			t.Run(model+"/"+c.name, func(t *testing.T) {
				bus := inkytest.NewBus(spec, inkytest.BusyScript{})
				driver, err := New(spec, bus)
				require.NoError(t, err)

				err = driver.Show(context.Background(), c.frame, c.opts)
				require.Error(t, err)
				require.True(t, strings.HasPrefix(err.Error(), "acep: "), err.Error())
				require.NotErrorIs(t, err, inky.ErrRefreshTimeout)
				require.Zero(t, bus.Operations())
				require.Empty(t, bus.Trace())
			})
		}
	}
}

func TestShowStopsAtTheFirstBusError(t *testing.T) {
	failure := errors.New("bus fault")
	script := inkytest.BusyScript{
		Reset: 120 * time.Millisecond,
		After: map[byte]time.Duration{
			cmdPON: 20 * time.Millisecond,
			cmdDRF: 30 * time.Millisecond,
			cmdPOF: 20 * time.Millisecond,
		},
	}
	for _, model := range []string{inky.ModelImpression57, inky.ModelImpression73} {
		t.Run(model, func(t *testing.T) {
			t.Parallel()
			spec := specFor(t, model)
			frame := inkytest.Frame(spec)

			clean := inkytest.NewBus(spec, script)
			driver, err := New(spec, clean)
			require.NoError(t, err)
			require.NoError(t, driver.Show(context.Background(), frame, standardOptions()))
			total := clean.Operations()
			require.Greater(t, total, 100)

			for n := 1; n <= total; n++ {
				bus := inkytest.NewBus(spec, script)
				bus.FailAt(n, failure)
				driver, err := New(spec, bus)
				require.NoError(t, err)

				err = driver.Show(context.Background(), frame, standardOptions())
				require.ErrorIs(t, err, failure, "operation %d", n)
				require.NotErrorIs(t, err, inky.ErrRefreshTimeout, "operation %d", n)
				require.Equal(t, n, bus.Operations(), "operation %d", n)
			}
		})
	}
}

func TestShowFinishesARefreshThatIsCancelledAfterItStarted(t *testing.T) {
	moments := map[string]time.Duration{"during the reset": 0, "during the refresh": 2 * time.Second}
	for _, model := range sevenColourModels {
		for moment, cancelAt := range moments {
			t.Run(model+"/"+moment, func(t *testing.T) {
				spec := specFor(t, model)
				script := inkytest.BusyScript{After: map[byte]time.Duration{cmdDRF: 10 * time.Second}}

				uninterrupted := inkytest.NewBus(spec, script)
				driver, err := New(spec, uninterrupted)
				require.NoError(t, err)
				require.NoError(t, driver.Show(context.Background(), inkytest.Frame(spec), standardOptions()))

				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				bus := inkytest.NewBus(spec, script)
				bus.OnSleep = func(elapsed time.Duration) {
					if elapsed >= cancelAt {
						cancel()
					}
				}
				driver, err = New(spec, bus)
				require.NoError(t, err)
				require.NoError(t, driver.Show(ctx, inkytest.Frame(spec), standardOptions()))
				require.ErrorIs(t, ctx.Err(), context.Canceled)
				require.Equal(t, uninterrupted.Trace(), bus.Trace())
				require.Contains(t, bus.Trace(), "tx 02")
			})
		}
	}
}

func TestShowWithCancelledContextTouchesNothing(t *testing.T) {
	for _, model := range sevenColourModels {
		spec := specFor(t, model)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		bus := inkytest.NewBus(spec, inkytest.BusyScript{})
		driver, err := New(spec, bus)
		require.NoError(t, err)

		require.ErrorIs(t, driver.Show(ctx, inkytest.Frame(spec), standardOptions()), context.Canceled, model)
		require.Zero(t, bus.Operations(), model)
		require.Empty(t, bus.Trace(), model)
	}
}

func TestRefreshThatOutlastsItsTimeoutIsReportedAfterPowerOff(t *testing.T) {
	uc8159PowerOff := lines("sleep 32000000000", "set cs0 0", "tx 02", "set cs0 1", "sleep 10000000")
	ac073tc1aPowerOff := lines("sleep 45000000000", "set cs0 0", "set dc 0", "tx 02", "set cs0 1", "set cs0 0", "set dc 1", "tx 00", "set cs0 1", "sleep 10000000")
	cases := []struct {
		name    string
		model   string
		release time.Duration
		timeout bool
		ending  string
	}{
		{"uc8159 5.7 released on the final poll", inky.ModelImpression57, 32 * time.Second, false, lines("sleep 32000000000", "set cs0 0", "tx 02", "set cs0 1", "sleep 200000000")},
		{"uc8159 5.7 released one poll late", inky.ModelImpression57, 32*time.Second + 10*time.Millisecond, true, uc8159PowerOff},
		{"uc8159 4.0 released one poll late", inky.ModelImpression40, 32*time.Second + 10*time.Millisecond, true, uc8159PowerOff},
		{"ac073tc1a released on the final poll", inky.ModelImpression73, 45 * time.Second, false, lines("sleep 45000000000", "set cs0 0", "set dc 0", "tx 02", "set cs0 1", "set cs0 0", "set dc 1", "tx 00", "set cs0 1", "sleep 400000000")},
		{"ac073tc1a released one poll late", inky.ModelImpression73, 45*time.Second + 10*time.Millisecond, true, ac073tc1aPowerOff},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			spec := specFor(t, c.model)
			bus := inkytest.NewBus(spec, inkytest.BusyScript{After: map[byte]time.Duration{cmdDRF: c.release}})
			driver, err := New(spec, bus)
			require.NoError(t, err)

			err = driver.Show(context.Background(), inkytest.Frame(spec), standardOptions())
			if c.timeout {
				require.ErrorIs(t, err, inky.ErrRefreshTimeout)
				require.True(t, strings.HasPrefix(err.Error(), "acep: "), err.Error())
			} else {
				require.NoError(t, err)
			}
			require.True(t, strings.HasSuffix(bus.Trace(), c.ending), bus.Trace()[max(0, len(bus.Trace())-300):])
		})
	}
}

func TestTimeoutsOutsideTheRefreshAreNotErrors(t *testing.T) {
	cases := []struct {
		model   string
		elapsed time.Duration
	}{
		{inky.ModelImpression57, 1800 * time.Millisecond},
		{inky.ModelImpression40, 1800 * time.Millisecond},
		{inky.ModelImpression73, 2200 * time.Millisecond},
	}
	for _, c := range cases {
		t.Run(c.model, func(t *testing.T) {
			spec := specFor(t, c.model)
			bus := inkytest.NewBus(spec, inkytest.BusyScript{Reset: 1500 * time.Millisecond})
			driver, err := New(spec, bus)
			require.NoError(t, err)

			require.NoError(t, driver.Show(context.Background(), inkytest.Frame(spec), standardOptions()))
			require.Equal(t, c.elapsed, bus.Elapsed())
		})
	}
}

func TestDriverKeepsNoStateBetweenShows(t *testing.T) {
	for _, model := range sevenColourModels {
		spec := specFor(t, model)
		frame := inkytest.Frame(spec)

		first := inkytest.NewBus(spec, inkytest.BusyScript{})
		driver, err := New(spec, first)
		require.NoError(t, err)
		require.NoError(t, driver.Show(context.Background(), frame, standardOptions()))
		operations := first.Operations()
		elapsed := first.Elapsed()

		require.NoError(t, driver.Show(context.Background(), frame, inky.ShowOptions{Speed: inky.SpeedNormal, Border: inky.InkBlack}))
		require.Equal(t, 2*operations, first.Operations(), model)
		require.Equal(t, 2*elapsed, first.Elapsed(), model)
	}
}
