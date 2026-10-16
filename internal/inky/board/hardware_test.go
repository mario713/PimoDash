package board

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"periph.io/x/conn/v3/gpio"

	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/inky"
)

func busyLineError() error {
	return fmt.Errorf("GPIOLine.Out(): line_request ioctl: %w", errors.New(syscall.EBUSY.Error()))
}

func TestOpenClaimsThePanelLines(t *testing.T) {
	for _, spec := range inky.Models() {
		t.Run(spec.Model, func(t *testing.T) {
			r := newRig()
			b := r.mustOpenPanel(t, spec.Model)

			require.Equal(t, spec.SPIHz, r.host.spi.hz)
			want := []int{spec.Pins.Reset, spec.Pins.DC, spec.Pins.Busy}
			want = append(want, spec.Pins.CS...)

			require.Equal(t, []gpio.Level{gpio.High}, r.host.lines[spec.Pins.Reset].state().outs)
			require.Equal(t, []gpio.Level{gpio.Low}, r.host.lines[spec.Pins.DC].state().outs)
			for _, number := range spec.Pins.CS {
				require.Equal(t, []gpio.Level{gpio.High}, r.host.lines[number].state().outs)
			}

			busyPull := gpio.Float
			if spec.Pins.BusyPullUp {
				busyPull = gpio.PullUp
			}
			busy := r.host.lines[spec.Pins.Busy].state()
			require.Equal(t, []inputConfig{{pull: busyPull, edge: gpio.NoEdge}}, busy.ins)
			require.Empty(t, busy.waits)

			if spec.LED == inky.NoPin {
				require.Nil(t, b.LED)
			} else {
				require.NotNil(t, b.LED)
				require.Equal(t, []gpio.Level{gpio.Low}, r.host.lines[spec.LED].state().outs)
				want = append(want, spec.LED)
			}

			require.Len(t, b.Buttons, len(spec.Buttons))
			for i, button := range spec.Buttons {
				require.Equal(t, button.Name, b.Buttons[i].Name)
				st := r.host.lines[button.GPIO].state()
				require.Equal(t, []inputConfig{{pull: gpio.PullUp, edge: gpio.BothEdges}}, st.ins)
				require.Equal(t, []time.Duration{time.Nanosecond}, st.waits)
				want = append(want, button.GPIO)
			}

			slices.Sort(want)
			require.Equal(t, want, r.host.claimed())
			require.Equal(t, "spi open", r.host.journal.list()[3])

			require.NoError(t, b.Close())
			r.host.requireReleased(t)
		})
	}
}

func TestOpenReportsLinesThatCannotBeClaimed(t *testing.T) {
	denied := errors.New("operation not permitted")
	tests := []struct {
		name     string
		model    string
		number   int
		cause    error
		input    bool
		wantRole string
		wantHint bool
	}{
		{"chip select held by the spi driver", inky.ModelImpression73Spectra, 8, busyLineError(), false, "cs0", true},
		{"chip select failing for another reason", inky.ModelImpression73Spectra, 8, denied, false, "cs0", false},
		{"reset held by another process", inky.ModelImpression73Spectra, 27, busyLineError(), false, "reset", false},
		{"data command line", inky.ModelImpression57, 22, denied, false, "dc", false},
		{"second chip select", inky.ModelImpression133Spectra, 16, busyLineError(), false, "cs1", false},
		{"busy line", inky.ModelImpression73, 17, busyLineError(), true, "busy", false},
		{"led", inky.ModelImpression40Spectra, 13, denied, false, "led", false},
		{"first button", inky.ModelImpression73Spectra, 5, busyLineError(), true, "button A", false},
		{"last button", inky.ModelImpression133Spectra, 24, denied, true, "button D", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig()
			if tt.input {
				r.host.lines[tt.number].inErr = tt.cause
			} else {
				r.host.lines[tt.number].outErr = tt.cause
			}

			b, err := r.open(DriverAuto, tt.model)
			require.ErrorIs(t, err, tt.cause)
			require.ErrorContains(t, err, fmt.Sprintf("GPIO %d (%s)", tt.number, tt.wantRole))
			require.Nil(t, b)

			hinted := strings.Contains(err.Error(), "dtoverlay=spi0-0cs")
			require.Equal(t, tt.wantHint, hinted)
			if tt.wantHint {
				require.ErrorContains(t, err, "/boot/firmware/config.txt")
				require.ErrorContains(t, err, "reboot")
			}
			require.Zero(t, r.drivers.calls)
			r.host.requireReleased(t)
		})
	}
}

func TestOpenExplainsThatSPIMustBeEnabled(t *testing.T) {
	r := newRig()
	r.host.spiErr = errors.New("sysfs-spi: open /dev/spidev0.0: no such file or directory")

	b, err := r.open(DriverAuto, inky.ModelImpression73Spectra)
	require.ErrorIs(t, err, r.host.spiErr)
	require.ErrorContains(t, err, "SPI must be enabled")
	require.ErrorContains(t, err, "raspi-config")
	require.Nil(t, b)
	require.Empty(t, r.host.claimed())
	require.Zero(t, r.drivers.calls)
	r.host.requireReleased(t)
}

func TestOpenReturnsTheDriverFactoryError(t *testing.T) {
	r := newRig()
	r.drivers.err = errors.New("driver rejected the panel")

	b, err := r.open(DriverAuto, inky.ModelImpression73Spectra)
	require.ErrorIs(t, err, r.drivers.err)
	require.ErrorContains(t, err, string(inky.ControllerE673))
	require.Nil(t, b)
	require.Equal(t, 1, r.drivers.calls)
	r.host.requireReleased(t)
}

func TestOpenReleasesEverythingWhenAnyStepFails(t *testing.T) {
	for _, spec := range inky.Models() {
		t.Run(spec.Model, func(t *testing.T) {
			lines := 3 + len(spec.Pins.CS) + len(spec.Buttons)
			if spec.LED != inky.NoPin {
				lines++
			}
			steps := 1 + 2*lines + 1

			var last error
			for failAt := 1; failAt <= steps; failAt++ {
				r := newRig()
				r.host.journal.failAt = failAt

				b, err := r.open(DriverAuto, spec.Model)
				require.ErrorContains(t, err, "injected failure", "step %d", failAt)
				require.Nil(t, b, "step %d", failAt)
				r.host.requireReleased(t)
				last = err
			}
			require.ErrorContains(t, last, "driver factory")

			r := newRig()
			b, err := r.open(DriverAuto, spec.Model)
			require.NoError(t, err)
			require.Len(t, r.host.claimed(), lines)
			require.NoError(t, b.Close())
			r.host.requireReleased(t)
		})
	}
}

func TestCloseTurnsTheLEDOffBeforeReleasingAnything(t *testing.T) {
	r := newRig()
	b := r.mustOpenPanel(t, inky.ModelImpression73Spectra)
	require.NoError(t, b.LED.Set(true))
	opened := len(r.host.journal.list())

	require.NoError(t, b.Close())
	closing := r.host.journal.list()[opened:]
	require.Equal(t, "gpio 13 out Low", closing[0])
	require.Equal(t, "spi close", closing[len(closing)-1])
	require.Len(t, closing, 1+len(r.host.claimed())+1)
	r.host.requireReleased(t)

	require.NoError(t, b.Close())
	require.Len(t, r.host.journal.list(), opened+len(closing))
	r.host.requireReleased(t)
}

func TestCloseJoinsEveryFailure(t *testing.T) {
	r := newRig()
	b := r.mustOpenPanel(t, inky.ModelImpression73Spectra)
	ledErr := errors.New("fake gpio: led write failed")
	r.host.lines[13].failOutputs(ledErr)
	r.host.spi.closeErr = errors.New("fake spi: close failed")

	err := b.Close()
	require.ErrorIs(t, err, ledErr)
	require.ErrorIs(t, err, r.host.spi.closeErr)
	r.host.requireReleased(t)
	require.Equal(t, err, b.Close())
}

func TestClosedBoardRejectsFurtherUse(t *testing.T) {
	r := newRig()
	b := r.mustOpenPanel(t, inky.ModelImpression73Spectra)
	bus := r.drivers.bus
	require.NoError(t, b.Close())
	closed := r.host.journal.list()

	require.ErrorIs(t, b.LED.Set(true), errs.ErrUnavailable)
	require.ErrorIs(t, bus.Set(inky.LineReset, false), errs.ErrUnavailable)
	require.ErrorIs(t, bus.Tx([]byte{0x01}), errs.ErrUnavailable)
	_, err := bus.Ready()
	require.ErrorIs(t, err, errs.ErrUnavailable)
	for _, button := range b.Buttons {
		_, err := button.Pin.Read()
		require.ErrorIs(t, err, errs.ErrUnavailable)
		require.False(t, button.Pin.WaitForEdge(0))
	}

	require.Equal(t, closed, r.host.journal.list())
	require.Empty(t, r.host.spi.sent())
	r.host.requireReleased(t)
}

func TestButtonsReportLevelsAndEdges(t *testing.T) {
	r := newRig()
	b := r.mustOpenPanel(t, inky.ModelImpression73Spectra)
	t.Cleanup(func() { require.NoError(t, b.Close()) })
	line := r.host.lines[5]
	pin := b.Buttons[0].Pin

	line.setLevel(gpio.High)
	high, err := pin.Read()
	require.NoError(t, err)
	require.True(t, high)

	line.setLevel(gpio.Low)
	high, err = pin.Read()
	require.NoError(t, err)
	require.False(t, high)

	require.False(t, pin.WaitForEdge(5*time.Millisecond))

	result := make(chan bool, 1)
	go func() { result <- pin.WaitForEdge(time.Minute) }()
	select {
	case line.edges <- struct{}{}:
	case <-time.After(2 * time.Second):
		t.Fatal("the edge wait never reached the line")
	}
	select {
	case got := <-result:
		require.True(t, got)
	case <-time.After(2 * time.Second):
		t.Fatal("the edge wait did not return")
	}
}

func TestCloseInterruptsBlockedEdgeWaits(t *testing.T) {
	r := newRig()
	b := r.mustOpenPanel(t, inky.ModelImpression73Spectra)
	r.host.lines[6].mu.Lock()
	r.host.lines[6].ignoredHalts = 3
	r.host.lines[6].mu.Unlock()

	results := make(chan bool, len(b.Buttons))
	for _, button := range b.Buttons {
		go func() { results <- button.Pin.WaitForEdge(0) }()
	}
	spec := mustSpec(t, inky.ModelImpression73Spectra)
	require.Eventually(t, func() bool {
		for _, button := range spec.Buttons {
			if r.host.lines[button.GPIO].state().waiting != 1 {
				return false
			}
		}
		return true
	}, 2*time.Second, time.Millisecond)

	closed := make(chan error, 1)
	go func() { closed <- b.Close() }()
	for range b.Buttons {
		select {
		case got := <-results:
			require.False(t, got)
		case <-time.After(2 * time.Second):
			t.Fatal("a blocked edge wait survived Close")
		}
	}
	select {
	case err := <-closed:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return")
	}

	require.GreaterOrEqual(t, r.host.lines[6].state().halts, 4)
	r.host.requireReleased(t)
	for _, button := range b.Buttons {
		require.False(t, button.Pin.WaitForEdge(0))
	}
}

func TestCloseReportsAnEdgeWaitItCannotInterrupt(t *testing.T) {
	r := newRig()
	b := r.mustOpenPanel(t, inky.ModelImpression73Spectra)
	line := r.host.lines[24]
	haltErr := errors.New("fake gpio: deadlines are not supported")
	line.mu.Lock()
	line.haltErr = haltErr
	line.mu.Unlock()

	result := make(chan bool, 1)
	go func() { result <- b.Buttons[3].Pin.WaitForEdge(0) }()
	require.Eventually(t, func() bool { return line.state().waiting == 1 }, 2*time.Second, time.Millisecond)

	err := b.Close()
	require.ErrorIs(t, err, haltErr)
	require.ErrorContains(t, err, "GPIO 24 (button D)")
	require.Zero(t, line.state().closes)
	require.False(t, line.state().closedWhileWaiting)
	require.Equal(t, 1, r.host.spi.closeCount())

	line.edges <- struct{}{}
	require.True(t, <-result)
}

func TestPinsAndBusAreSafeToUseWhileTheBoardCloses(t *testing.T) {
	r := newRig()
	r.host.spi.max = 4
	b := r.mustOpenPanel(t, inky.ModelImpression133Spectra)
	bus := r.drivers.bus

	var workers sync.WaitGroup
	until := func(step func() error) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for step() == nil {
			}
		}()
	}
	until(func() error { return b.LED.Set(true) })
	until(func() error { return bus.Set(inky.LineCS1, false) })
	until(func() error { return bus.Tx(make([]byte, 10)) })
	until(func() error { _, err := bus.Ready(); return err })
	for _, button := range b.Buttons {
		until(func() error { _, err := button.Pin.Read(); return err })
		workers.Add(1)
		go func() {
			defer workers.Done()
			button.Pin.WaitForEdge(0)
		}()
	}

	time.Sleep(10 * time.Millisecond)
	require.NoError(t, b.Close())
	finished := make(chan struct{})
	go func() {
		workers.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("workers kept running after Close")
	}
	r.host.requireReleased(t)
}
