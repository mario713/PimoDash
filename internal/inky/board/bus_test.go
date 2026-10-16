package board

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"periph.io/x/conn/v3/gpio"

	"github.com/mario713/pimodash/internal/inky"
)

func TestBusSetDrivesTheMappedLine(t *testing.T) {
	tests := []struct {
		model  string
		line   inky.Line
		number int
		first  gpio.Level
	}{
		{inky.ModelImpression73Spectra, inky.LineReset, 27, gpio.High},
		{inky.ModelImpression73Spectra, inky.LineDC, 22, gpio.Low},
		{inky.ModelImpression73Spectra, inky.LineCS0, 8, gpio.High},
		{inky.ModelImpression57, inky.LineCS0, 8, gpio.High},
		{inky.ModelImpression133Spectra, inky.LineReset, 27, gpio.High},
		{inky.ModelImpression133Spectra, inky.LineDC, 22, gpio.Low},
		{inky.ModelImpression133Spectra, inky.LineCS0, 26, gpio.High},
		{inky.ModelImpression133Spectra, inky.LineCS1, 16, gpio.High},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s %s", tt.model, tt.line), func(t *testing.T) {
			r := newRig()
			b := r.mustOpenPanel(t, tt.model)
			t.Cleanup(func() { require.NoError(t, b.Close()) })
			before := len(r.host.journal.list())

			require.NoError(t, r.drivers.bus.Set(tt.line, false))
			require.NoError(t, r.drivers.bus.Set(tt.line, true))

			require.Equal(t, []gpio.Level{tt.first, gpio.Low, gpio.High}, r.host.lines[tt.number].state().outs)
			require.Equal(t, []string{
				fmt.Sprintf("gpio %d out Low", tt.number),
				fmt.Sprintf("gpio %d out High", tt.number),
			}, r.host.journal.list()[before:])
		})
	}
}

func TestBusSetRejectsLinesThePanelDoesNotHave(t *testing.T) {
	tests := []struct {
		model string
		line  inky.Line
		want  string
	}{
		{inky.ModelImpression73Spectra, inky.LineCS1, "cs1"},
		{inky.ModelImpression40, inky.LineCS1, "cs1"},
		{inky.ModelImpression73Spectra, inky.Line(0), "line(0)"},
		{inky.ModelImpression133Spectra, inky.Line(5), "line(5)"},
		{inky.ModelImpression133Spectra, inky.Line(255), "line(255)"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s %s", tt.model, tt.line), func(t *testing.T) {
			r := newRig()
			b := r.mustOpenPanel(t, tt.model)
			t.Cleanup(func() { require.NoError(t, b.Close()) })
			before := r.host.journal.list()

			err := r.drivers.bus.Set(tt.line, true)
			require.ErrorContains(t, err, tt.want)
			require.Equal(t, before, r.host.journal.list())
		})
	}
}

func TestBusSetReportsALineFailure(t *testing.T) {
	r := newRig()
	b := r.mustOpenPanel(t, inky.ModelImpression73Spectra)
	cause := errors.New("fake gpio: write failed")
	r.host.lines[22].failOutputs(cause)

	err := r.drivers.bus.Set(inky.LineDC, true)
	require.ErrorIs(t, err, cause)
	require.ErrorContains(t, err, "GPIO 22 (dc)")

	r.host.lines[22].failOutputs(nil)
	require.NoError(t, b.Close())
}

func TestBusBusyReturnsTheRawBusyLevel(t *testing.T) {
	for _, model := range []string{inky.ModelImpression57, inky.ModelImpression73Spectra} {
		t.Run(model, func(t *testing.T) {
			r := newRig()
			b := r.mustOpenPanel(t, model)
			t.Cleanup(func() { require.NoError(t, b.Close()) })

			for _, level := range []gpio.Level{gpio.High, gpio.Low, gpio.High} {
				r.host.lines[17].setLevel(level)
				high, err := r.drivers.bus.Ready()
				require.NoError(t, err)
				require.Equal(t, bool(level), high)
			}
		})
	}
}

func TestBusTxSplitsDataAtTheTransferLimit(t *testing.T) {
	limits := []struct {
		name     string
		reported int
		limit    int
	}{
		{"limit reported by the port", 5, 5},
		{"default limit when the port reports none", 0, 4096},
	}
	for _, limit := range limits {
		sizes := []struct {
			size int
			want []int
		}{
			{0, nil},
			{1, []int{1}},
			{limit.limit - 1, []int{limit.limit - 1}},
			{limit.limit, []int{limit.limit}},
			{limit.limit + 1, []int{limit.limit, 1}},
			{3 * limit.limit, []int{limit.limit, limit.limit, limit.limit}},
			{3*limit.limit + 2, []int{limit.limit, limit.limit, limit.limit, 2}},
		}
		for _, tt := range sizes {
			t.Run(fmt.Sprintf("%s, %d bytes", limit.name, tt.size), func(t *testing.T) {
				r := newRig()
				r.host.spi.max = limit.reported
				b := r.mustOpenPanel(t, inky.ModelImpression73Spectra)
				t.Cleanup(func() { require.NoError(t, b.Close()) })

				data := make([]byte, tt.size)
				for i := range data {
					data[i] = byte(i*7 + 3)
				}
				sent := bytes.Clone(data)
				require.NoError(t, r.drivers.bus.Tx(data))
				require.Equal(t, sent, data)

				var lengths []int
				var joined []byte
				for _, chunk := range r.host.spi.sent() {
					lengths = append(lengths, len(chunk))
					joined = append(joined, chunk...)
				}
				require.Equal(t, tt.want, lengths)
				require.True(t, bytes.Equal(sent, joined))
			})
		}
	}
}

func TestBusTxAcceptsNilData(t *testing.T) {
	r := newRig()
	b := r.mustOpenPanel(t, inky.ModelImpression73Spectra)
	t.Cleanup(func() { require.NoError(t, b.Close()) })

	require.NoError(t, r.drivers.bus.Tx(nil))
	require.Empty(t, r.host.spi.sent())
}

func TestBusTxStopsAtTheFirstFailedTransfer(t *testing.T) {
	r := newRig()
	r.host.spi.max = 4
	r.host.spi.failAt = 2
	b := r.mustOpenPanel(t, inky.ModelImpression73Spectra)
	t.Cleanup(func() { require.NoError(t, b.Close()) })

	err := r.drivers.bus.Tx([]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12})
	require.ErrorIs(t, err, errSPITransfer)
	require.Equal(t, [][]byte{{1, 2, 3, 4}}, r.host.spi.sent())
}

func TestBusSleep(t *testing.T) {
	r := newRig()
	b := r.mustOpenPanel(t, inky.ModelImpression73Spectra)
	t.Cleanup(func() { require.NoError(t, b.Close()) })
	bus := r.drivers.bus

	t.Run("waits for the whole duration", func(t *testing.T) {
		start := time.Now()
		require.NoError(t, bus.Sleep(context.Background(), 30*time.Millisecond))
		require.GreaterOrEqual(t, time.Since(start), 30*time.Millisecond)
	})

	t.Run("returns at once for a zero duration", func(t *testing.T) {
		start := time.Now()
		require.NoError(t, bus.Sleep(context.Background(), 0))
		require.Less(t, time.Since(start), time.Second)
	})

	t.Run("returns early when the context is cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(10*time.Millisecond, cancel)
		start := time.Now()
		require.ErrorIs(t, bus.Sleep(ctx, time.Minute), context.Canceled)
		require.Less(t, time.Since(start), 5*time.Second)
	})

	t.Run("returns early when the context deadline passes", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		defer cancel()
		start := time.Now()
		require.ErrorIs(t, bus.Sleep(ctx, time.Minute), context.DeadlineExceeded)
		require.Less(t, time.Since(start), 5*time.Second)
	})

	t.Run("does not sleep when the context is already cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		for range 100 {
			require.ErrorIs(t, bus.Sleep(ctx, 0), context.Canceled)
		}
		start := time.Now()
		require.ErrorIs(t, bus.Sleep(ctx, time.Minute), context.Canceled)
		require.Less(t, time.Since(start), 5*time.Second)
	})
}
