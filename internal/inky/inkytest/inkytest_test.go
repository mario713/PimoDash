package inkytest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/inky"
)

func spectra(t *testing.T) inky.Spec {
	t.Helper()
	spec, ok := inky.SpecByModel(inky.ModelImpression73Spectra)
	require.True(t, ok)
	return spec
}

func TestScenariosCoverEveryController(t *testing.T) {
	total := 0
	for _, spec := range inky.Models() {
		if spec.Model == inky.ModelImpression40 {
			continue
		}
		scenarios := Scenarios(t, spec.Controller)
		total += len(scenarios)
		for _, s := range scenarios {
			require.Equal(t, spec.Controller, s.Spec.Controller)
			require.NotEmpty(t, s.Trace, s.Name)
			require.True(t, strings.HasSuffix(s.Trace, "\n"), s.Name)
			require.NoError(t, inky.CheckShowOptions(s.Spec, s.Options), s.Name)
		}
	}
	require.Equal(t, 56, total)
}

func TestFrameUsesEveryInkAndPassesTheFrameCheck(t *testing.T) {
	for _, spec := range inky.Models() {
		frame := Frame(spec)
		require.NoError(t, inky.CheckFrame(spec, frame), spec.Model)
		seen := map[uint8]bool{}
		for _, v := range frame.Pix {
			seen[v] = true
		}
		require.Len(t, seen, len(spec.Palette), spec.Model)
	}
	spec := spectra(t)
	frame := Frame(spec)
	require.Equal(t, uint8((3*37+5*21+(37>>4)*(21>>4))%6), frame.Pix[21*spec.Width+37])
}

func TestBusRecordsNormalisedTrace(t *testing.T) {
	bus := NewBus(spectra(t), BusyScript{})
	ctx := context.Background()

	require.NoError(t, bus.Set(inky.LineReset, true))
	require.NoError(t, bus.Set(inky.LineDC, false))
	require.NoError(t, bus.Set(inky.LineCS0, true))
	require.NoError(t, bus.Set(inky.LineCS0, false))
	require.NoError(t, bus.Tx([]byte{0x10}))
	require.NoError(t, bus.Tx([]byte{0xAB, 0xCD}))
	require.NoError(t, bus.Set(inky.LineDC, true))
	require.NoError(t, bus.Tx(make([]byte, 20)))
	require.NoError(t, bus.Tx(make([]byte, 13)))
	require.NoError(t, bus.Sleep(ctx, 10*time.Millisecond))
	_, err := bus.Ready()
	require.NoError(t, err)
	require.NoError(t, bus.Sleep(ctx, 30*time.Millisecond))
	require.NoError(t, bus.Set(inky.LineCS0, true))

	sum := sha256.Sum256(make([]byte, 33))
	require.Equal(t, strings.Join([]string{
		"set cs0 0",
		"tx 10abcd",
		"set dc 1",
		"tx 33 sha256:" + hex.EncodeToString(sum[:]),
		"sleep 40000000",
		"set cs0 1",
		"",
	}, "\n"), bus.Trace())
	require.Equal(t, 40*time.Millisecond, bus.Elapsed())
	require.Equal(t, 13, bus.Operations())
}

func TestBusInlinesTransfersUpToTheLimit(t *testing.T) {
	bus := NewBus(spectra(t), BusyScript{})
	require.NoError(t, bus.Tx(make([]byte, 32)))
	require.Equal(t, "tx "+strings.Repeat("00", 32)+"\n", bus.Trace())
}

func TestBusBusyScript(t *testing.T) {
	ctx := context.Background()
	script := BusyScript{Reset: 50 * time.Millisecond, After: map[byte]time.Duration{0x12: 200 * time.Millisecond}}
	bus := NewBus(spectra(t), script)

	ready, err := bus.Ready()
	require.NoError(t, err)
	require.True(t, ready)

	require.NoError(t, bus.Set(inky.LineReset, false))
	ready, _ = bus.Ready()
	require.True(t, ready)
	require.NoError(t, bus.Set(inky.LineReset, true))
	ready, _ = bus.Ready()
	require.False(t, ready)
	require.NoError(t, bus.Sleep(ctx, 49*time.Millisecond))
	ready, _ = bus.Ready()
	require.False(t, ready)
	require.NoError(t, bus.Sleep(ctx, time.Millisecond))
	ready, _ = bus.Ready()
	require.True(t, ready)

	require.NoError(t, bus.Set(inky.LineDC, true))
	require.NoError(t, bus.Tx([]byte{0x12}))
	ready, _ = bus.Ready()
	require.True(t, ready)

	require.NoError(t, bus.Set(inky.LineDC, false))
	require.NoError(t, bus.Tx([]byte{0x12}))
	ready, _ = bus.Ready()
	require.False(t, ready)
	require.NoError(t, bus.Sleep(ctx, 200*time.Millisecond))
	ready, _ = bus.Ready()
	require.True(t, ready)
}

func TestBusStuckNeverReleases(t *testing.T) {
	bus := NewBus(spectra(t), BusyScript{Stuck: true})
	require.NoError(t, bus.Sleep(context.Background(), time.Hour))
	ready, err := bus.Ready()
	require.NoError(t, err)
	require.False(t, ready)
}

func TestBusRejectsUnwiredChipSelect(t *testing.T) {
	bus := NewBus(spectra(t), BusyScript{})
	require.Error(t, bus.Set(inky.LineCS1, false))

	wide, ok := inky.SpecByModel(inky.ModelImpression133Spectra)
	require.True(t, ok)
	require.NoError(t, NewBus(wide, BusyScript{}).Set(inky.LineCS1, false))
}

func TestBusFailsFromTheChosenOperation(t *testing.T) {
	failure := errors.New("bus fault")
	bus := NewBus(spectra(t), BusyScript{})
	bus.FailAt(3, failure)

	require.NoError(t, bus.Set(inky.LineCS0, false))
	require.NoError(t, bus.Tx([]byte{1}))
	require.ErrorIs(t, bus.Tx([]byte{2}), failure)
	_, err := bus.Ready()
	require.ErrorIs(t, err, failure)
	require.ErrorIs(t, bus.Sleep(context.Background(), time.Second), failure)
	require.Equal(t, "set cs0 0\ntx 01\n", bus.Trace())
}

func TestBusSleepHonoursCancellationAndReportsElapsedTime(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	bus := NewBus(spectra(t), BusyScript{})
	bus.OnSleep = func(elapsed time.Duration) {
		if elapsed >= 20*time.Millisecond {
			cancel()
		}
	}
	require.NoError(t, bus.Sleep(ctx, 10*time.Millisecond))
	require.NoError(t, bus.Sleep(ctx, 10*time.Millisecond))
	require.ErrorIs(t, bus.Sleep(ctx, 10*time.Millisecond), context.Canceled)
	require.Equal(t, 20*time.Millisecond, bus.Elapsed())
}

func TestRequireTracePassesOnEqualTraces(t *testing.T) {
	RequireTrace(t, "set cs0 0\ntx 10\n", "set cs0 0\ntx 10\n")
}
