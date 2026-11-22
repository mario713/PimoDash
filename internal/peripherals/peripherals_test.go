package peripherals_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/events"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/peripherals"
)

const (
	debounce = 2 * time.Millisecond
	patience = 5 * time.Second
	tick     = time.Millisecond
	forever  = time.Hour
)

var errPin = errors.New("pin failure")

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type fakeLED struct {
	busy       atomic.Bool
	overlapped atomic.Bool

	mu      sync.Mutex
	history []bool
	fail    map[int]error
}

func (l *fakeLED) Set(high bool) error {
	if !l.busy.CompareAndSwap(false, true) {
		l.overlapped.Store(true)
	}
	defer l.busy.Store(false)
	l.mu.Lock()
	defer l.mu.Unlock()
	call := len(l.history)
	l.history = append(l.history, high)
	return l.fail[call]
}

func (l *fakeLED) calls() []bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]bool{}, l.history...)
}

type fakeButton struct {
	edges chan struct{}
	reads atomic.Int64
	waits atomic.Int64

	mu             sync.Mutex
	level          bool
	unsettledUntil time.Time
	failures       []error
}

func newFakeButton() *fakeButton {
	return &fakeButton{edges: make(chan struct{}, 1024), level: true}
}

func (b *fakeButton) Read() (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reads.Add(1)
	if len(b.failures) > 0 {
		err := b.failures[0]
		b.failures = b.failures[1:]
		return false, err
	}
	if time.Now().Before(b.unsettledUntil) {
		return !b.level, nil
	}
	return b.level, nil
}

func (b *fakeButton) WaitForEdge(timeout time.Duration) bool {
	b.waits.Add(1)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-b.edges:
		return true
	case <-timer.C:
		return false
	}
}

func (b *fakeButton) settle(level bool, edges int) {
	b.mu.Lock()
	b.level = level
	b.mu.Unlock()
	for range edges {
		b.edges <- struct{}{}
	}
}

func (b *fakeButton) bounce(level bool, edges int) {
	b.mu.Lock()
	b.level = level
	b.unsettledUntil = time.Now().Add(debounce / 2)
	b.mu.Unlock()
	for range edges {
		b.edges <- struct{}{}
	}
}

func (b *fakeButton) press() {
	b.settle(false, 1)
}

func (b *fakeButton) release() {
	b.settle(true, 1)
}

func (b *fakeButton) failNextRead(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures = append(b.failures, err)
}

type harness struct {
	t      *testing.T
	svc    *peripherals.Service
	logs   *syncBuffer
	cancel context.CancelFunc
	done   chan error
}

func newService(t *testing.T, led inky.OutputPin, buttons ...inky.ButtonPin) (*peripherals.Service, *syncBuffer) {
	t.Helper()
	logs := &syncBuffer{}
	svc, err := peripherals.New(peripherals.Config{
		LED:      led,
		Buttons:  buttons,
		Debounce: debounce,
		Logger:   slog.New(slog.NewTextHandler(logs, nil)),
	})
	require.NoError(t, err)
	return svc, logs
}

func launch(t *testing.T, svc *peripherals.Service, logs *syncBuffer) *harness {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	h := &harness{t: t, svc: svc, logs: logs, cancel: cancel, done: make(chan error, 1)}
	go func() {
		h.done <- svc.Run(ctx)
		close(h.done)
	}()
	t.Cleanup(h.stop)
	return h
}

func run(t *testing.T, led inky.OutputPin, buttons ...inky.ButtonPin) *harness {
	t.Helper()
	svc, logs := newService(t, led, buttons...)
	h := launch(t, svc, logs)
	for _, button := range buttons {
		awaitWatching(t, button.Pin.(*fakeButton))
	}
	return h
}

func (h *harness) stop() {
	h.t.Helper()
	h.cancel()
	select {
	case err, running := <-h.done:
		if running {
			require.NoError(h.t, err)
		}
	case <-time.After(patience):
		h.t.Fatal("Run did not return after its context was cancelled")
	}
}

func (h *harness) blink(on, off time.Duration, count uint32) {
	h.t.Helper()
	require.NoError(h.t, h.svc.BlinkLED(on, off, count))
}

func awaitWatching(t *testing.T, b *fakeButton) {
	t.Helper()
	require.Eventually(t, func() bool { return b.waits.Load() > 0 }, patience, tick)
}

func awaitCalls(t *testing.T, led *fakeLED, want ...bool) {
	t.Helper()
	require.Eventually(t, func() bool { return len(led.calls()) >= len(want) }, patience, tick)
	require.Equal(t, want, led.calls())
}

func requireQuiet(t *testing.T, led *fakeLED, want ...bool) {
	t.Helper()
	time.Sleep(20 * tick)
	require.Equal(t, want, led.calls())
}

func next(t *testing.T, sub *events.Subscription[peripherals.ButtonEvent]) peripherals.ButtonEvent {
	t.Helper()
	select {
	case event, open := <-sub.C():
		require.True(t, open, "subscription closed while waiting for an event")
		return event
	case <-time.After(patience):
		t.Fatal("no button event arrived")
		return peripherals.ButtonEvent{}
	}
}

func requireEvent(t *testing.T, sub *events.Subscription[peripherals.ButtonEvent], button string, action peripherals.ButtonAction) {
	t.Helper()
	event := next(t, sub)
	require.Equal(t, button, event.Button)
	require.Equal(t, action, event.Action)
}

func pin(name string, b *fakeButton) inky.ButtonPin {
	return inky.ButtonPin{Name: name, Pin: b}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.DiscardHandler)
	button := newFakeButton()
	cases := map[string]peripherals.Config{
		"missing logger":    {Debounce: debounce},
		"zero debounce":     {Logger: logger},
		"negative debounce": {Logger: logger, Debounce: -time.Millisecond},
		"empty button name": {Logger: logger, Debounce: debounce, Buttons: []inky.ButtonPin{{Pin: button}}},
		"missing pin":       {Logger: logger, Debounce: debounce, Buttons: []inky.ButtonPin{{Name: "A"}}},
		"duplicate name": {Logger: logger, Debounce: debounce, Buttons: []inky.ButtonPin{
			pin("A", button),
			pin("A", newFakeButton()),
		}},
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			svc, err := peripherals.New(cfg)
			require.Error(t, err)
			require.Nil(t, svc)
		})
	}
}

func TestBoardWithoutLEDOrButtonsRunsAndStops(t *testing.T) {
	t.Parallel()
	h := run(t, nil)

	start := time.Now()
	h.stop()

	require.Less(t, time.Since(start), time.Second)
}

func TestRunMayOnlyBeCalledOnce(t *testing.T) {
	t.Parallel()
	led := &fakeLED{}
	button := newFakeButton()
	h := run(t, led, pin("A", button))
	awaitWatching(t, button)
	h.blink(forever, forever, 0)

	require.Error(t, h.svc.Run(context.Background()))
	h.stop()
	require.Error(t, h.svc.Run(context.Background()))
}

func TestPressAndReleaseArePublished(t *testing.T) {
	t.Parallel()
	button := newFakeButton()
	h := run(t, nil, pin("A", button))
	sub := h.svc.SubscribeButtons()
	defer sub.Close()

	before := time.Now()
	button.press()
	pressed := next(t, sub)
	button.release()
	released := next(t, sub)
	after := time.Now()

	require.Equal(t, "A", pressed.Button)
	require.Equal(t, peripherals.ButtonPressed, pressed.Action)
	require.Equal(t, "A", released.Button)
	require.Equal(t, peripherals.ButtonReleased, released.Action)
	require.False(t, pressed.Time.Before(before))
	require.False(t, released.Time.Before(pressed.Time))
	require.False(t, released.Time.After(after))
}

func TestButtonHeldAtStartIsNotReportedUntilReleased(t *testing.T) {
	t.Parallel()
	button := newFakeButton()
	button.level = false
	h := run(t, nil, pin("A", button))
	sub := h.svc.SubscribeButtons()
	defer sub.Close()

	button.settle(false, 1)
	button.release()

	requireEvent(t, sub, "A", peripherals.ButtonReleased)
}

func TestContactBounceYieldsOneEvent(t *testing.T) {
	t.Parallel()
	button := newFakeButton()
	h := run(t, nil, pin("A", button))
	sub := h.svc.SubscribeButtons()
	defer sub.Close()

	button.bounce(false, 5)
	requireEvent(t, sub, "A", peripherals.ButtonPressed)
	button.bounce(true, 4)
	requireEvent(t, sub, "A", peripherals.ButtonReleased)
	button.bounce(false, 1)
	requireEvent(t, sub, "A", peripherals.ButtonPressed)
	button.release()
	requireEvent(t, sub, "A", peripherals.ButtonReleased)
}

func TestGlitchThatSettlesBackYieldsNoEvent(t *testing.T) {
	t.Parallel()
	button := newFakeButton()
	h := run(t, nil, pin("A", button))
	sub := h.svc.SubscribeButtons()
	defer sub.Close()

	button.bounce(true, 2)
	require.Eventually(t, func() bool { return button.reads.Load() >= 3 }, patience, tick)
	afterReleasedGlitch := time.Now()
	button.press()
	pressed := next(t, sub)

	button.bounce(false, 2)
	require.Eventually(t, func() bool { return button.reads.Load() >= 6 }, patience, tick)
	afterPressedGlitch := time.Now()
	button.release()
	released := next(t, sub)

	require.Equal(t, peripherals.ButtonPressed, pressed.Action)
	require.False(t, pressed.Time.Before(afterReleasedGlitch))
	require.Equal(t, peripherals.ButtonReleased, released.Action)
	require.False(t, released.Time.Before(afterPressedGlitch))
}

func TestReadErrorIsLoggedAndSkipped(t *testing.T) {
	t.Parallel()
	button := newFakeButton()
	h := run(t, nil, pin("B", button))
	sub := h.svc.SubscribeButtons()
	defer sub.Close()

	button.failNextRead(errPin)
	button.press()
	require.Eventually(t, func() bool { return button.reads.Load() >= 2 }, patience, tick)
	button.settle(false, 1)

	requireEvent(t, sub, "B", peripherals.ButtonPressed)
	button.release()
	requireEvent(t, sub, "B", peripherals.ButtonReleased)
	require.Contains(t, h.logs.String(), "reading the button level failed")
	require.Contains(t, h.logs.String(), errPin.Error())
}

func TestInitialReadErrorAssumesReleased(t *testing.T) {
	t.Parallel()
	button := newFakeButton()
	button.failNextRead(errPin)
	h := run(t, nil, pin("A", button))
	sub := h.svc.SubscribeButtons()
	defer sub.Close()

	button.press()

	requireEvent(t, sub, "A", peripherals.ButtonPressed)
	require.Contains(t, h.logs.String(), "reading the initial button level failed")
}

func TestButtonsAreWatchedIndependently(t *testing.T) {
	t.Parallel()
	a, b, c := newFakeButton(), newFakeButton(), newFakeButton()
	h := run(t, nil, pin("A", a), pin("B", b), pin("C", c))
	sub := h.svc.SubscribeButtons()
	defer sub.Close()

	b.press()
	requireEvent(t, sub, "B", peripherals.ButtonPressed)
	a.press()
	requireEvent(t, sub, "A", peripherals.ButtonPressed)
	b.release()
	requireEvent(t, sub, "B", peripherals.ButtonReleased)
	c.press()
	requireEvent(t, sub, "C", peripherals.ButtonPressed)
	a.release()
	requireEvent(t, sub, "A", peripherals.ButtonReleased)
}

func TestEverySubscriberReceivesEvents(t *testing.T) {
	t.Parallel()
	button := newFakeButton()
	h := run(t, nil, pin("D", button))
	first := h.svc.SubscribeButtons()
	defer first.Close()
	second := h.svc.SubscribeButtons()
	defer second.Close()

	button.press()

	requireEvent(t, first, "D", peripherals.ButtonPressed)
	requireEvent(t, second, "D", peripherals.ButtonPressed)
}

func TestOverflowedSubscriberDoesNotBlockTheWatcher(t *testing.T) {
	t.Parallel()
	button := newFakeButton()
	h := run(t, nil, pin("A", button))
	stuck := h.svc.SubscribeButtons()
	defer stuck.Close()
	live := h.svc.SubscribeButtons()
	defer live.Close()

	const toggles = 70
	for i := range toggles {
		if i%2 == 0 {
			button.press()
			requireEvent(t, live, "A", peripherals.ButtonPressed)
		} else {
			button.release()
			requireEvent(t, live, "A", peripherals.ButtonReleased)
		}
	}

	require.True(t, stuck.Overflowed())
	require.False(t, live.Overflowed())
	buffered := 0
	for range stuck.C() {
		buffered++
	}
	require.Equal(t, 64, buffered)
}

func TestSubscriptionsSpanTheServiceLifetime(t *testing.T) {
	t.Parallel()
	button := newFakeButton()
	svc, logs := newService(t, nil, pin("A", button))
	early := svc.SubscribeButtons()
	h := launch(t, svc, logs)
	awaitWatching(t, button)

	button.press()
	requireEvent(t, early, "A", peripherals.ButtonPressed)
	h.stop()

	_, open := <-early.C()
	require.False(t, open)
	require.False(t, early.Overflowed())
	_, open = <-svc.SubscribeButtons().C()
	require.False(t, open)
}

func TestSetLED(t *testing.T) {
	t.Parallel()
	led := &fakeLED{}
	svc, _ := newService(t, led)

	require.NoError(t, svc.SetLED(true))
	require.NoError(t, svc.SetLED(true))
	require.NoError(t, svc.SetLED(false))

	require.Equal(t, []bool{true, true, false}, led.calls())
}

func TestSetLEDReturnsPinError(t *testing.T) {
	t.Parallel()
	led := &fakeLED{fail: map[int]error{0: errPin}}
	svc, _ := newService(t, led)

	require.ErrorIs(t, svc.SetLED(true), errPin)
	require.NoError(t, svc.SetLED(true))
}

func TestBlinkRunsTheRequestedCycles(t *testing.T) {
	t.Parallel()
	led := &fakeLED{}
	h := run(t, led)

	h.blink(2*tick, 2*tick, 3)
	awaitCalls(t, led, true, false, true, false, true, false)
	requireQuiet(t, led, true, false, true, false, true, false)

	h.blink(tick, tick, 1)
	awaitCalls(t, led, true, false, true, false, true, false, true, false)
	requireQuiet(t, led, true, false, true, false, true, false, true, false)
}

func TestSetLEDReplacesBlinkDuringItsOnPhase(t *testing.T) {
	t.Parallel()
	led := &fakeLED{}
	h := run(t, led)
	h.blink(forever, forever, 0)
	awaitCalls(t, led, true)

	require.NoError(t, h.svc.SetLED(true))

	require.Equal(t, []bool{true, false, true}, led.calls())
	requireQuiet(t, led, true, false, true)
}

func TestSetLEDReplacesBlinkDuringItsOffPhase(t *testing.T) {
	t.Parallel()
	led := &fakeLED{}
	h := run(t, led)
	h.blink(tick, forever, 0)
	awaitCalls(t, led, true, false)

	require.NoError(t, h.svc.SetLED(false))

	require.Equal(t, []bool{true, false, false}, led.calls())
	requireQuiet(t, led, true, false, false)
}

func TestBlinkReplacesBlink(t *testing.T) {
	t.Parallel()
	led := &fakeLED{}
	h := run(t, led)
	h.blink(forever, forever, 0)
	awaitCalls(t, led, true)

	require.NoError(t, h.svc.BlinkLED(tick, tick, 2))

	awaitCalls(t, led, true, false, true, false, true, false)
	requireQuiet(t, led, true, false, true, false, true, false)
}

func TestBlinkStartsFromSteadyOnAndEndsOff(t *testing.T) {
	t.Parallel()
	led := &fakeLED{}
	h := run(t, led)
	require.NoError(t, h.svc.SetLED(true))

	h.blink(tick, tick, 1)

	awaitCalls(t, led, true, true, false)
	requireQuiet(t, led, true, true, false)
}

func TestShutdownStopsBlinkAndLeavesTheLEDOff(t *testing.T) {
	t.Parallel()
	led := &fakeLED{}
	h := run(t, led)
	h.blink(forever, forever, 0)
	awaitCalls(t, led, true)

	h.stop()

	require.Equal(t, []bool{true, false, false}, led.calls())
}

func TestShutdownSwitchesSteadyLEDOff(t *testing.T) {
	t.Parallel()
	led := &fakeLED{}
	h := run(t, led)
	require.NoError(t, h.svc.SetLED(true))

	h.stop()

	require.Equal(t, []bool{true, false}, led.calls())
}

func TestShutdownLogsLEDFailure(t *testing.T) {
	t.Parallel()
	led := &fakeLED{fail: map[int]error{0: errPin}}
	h := run(t, led)

	h.stop()

	require.Equal(t, []bool{false}, led.calls())
	require.Contains(t, h.logs.String(), "switching the led off at shutdown failed")
}

func TestBlinkEndsWhenSwitchingOnFails(t *testing.T) {
	t.Parallel()
	led := &fakeLED{fail: map[int]error{0: errPin}}
	h := run(t, led)

	h.blink(tick, tick, 5)
	awaitCalls(t, led, true, false)
	requireQuiet(t, led, true, false)
	require.Contains(t, h.logs.String(), "switching the led on failed")

	h.blink(tick, tick, 1)
	awaitCalls(t, led, true, false, true, false)
}

func TestBlinkEndsWhenSwitchingOffFails(t *testing.T) {
	t.Parallel()
	led := &fakeLED{fail: map[int]error{1: errPin}}
	h := run(t, led)

	h.blink(tick, tick, 5)
	awaitCalls(t, led, true, false)
	requireQuiet(t, led, true, false)
	require.Contains(t, h.logs.String(), "switching the led off failed")
}

func TestBoardWithoutLEDRejectsLEDCalls(t *testing.T) {
	t.Parallel()
	h := run(t, nil)

	require.ErrorIs(t, h.svc.SetLED(true), errs.ErrFailedPrecondition)
	require.ErrorIs(t, h.svc.BlinkLED(tick, tick, 1), errs.ErrFailedPrecondition)
	require.ErrorIs(t, h.svc.BlinkLED(0, 0, 1), errs.ErrFailedPrecondition)
}

func TestBlinkRejectsNonPositiveTimes(t *testing.T) {
	t.Parallel()
	led := &fakeLED{}
	h := run(t, led)
	h.blink(tick, tick, 1)
	awaitCalls(t, led, true, false)

	require.ErrorIs(t, h.svc.BlinkLED(0, tick, 1), errs.ErrInvalidArgument)
	require.ErrorIs(t, h.svc.BlinkLED(tick, 0, 1), errs.ErrInvalidArgument)
	require.ErrorIs(t, h.svc.BlinkLED(-tick, tick, 0), errs.ErrInvalidArgument)
	require.ErrorIs(t, h.svc.BlinkLED(tick, -tick, 0), errs.ErrInvalidArgument)

	requireQuiet(t, led, true, false)
}

func TestLEDWorksBeforeRunAndIsRefusedAfterShutdown(t *testing.T) {
	t.Parallel()
	led := &fakeLED{}
	svc, logs := newService(t, led)

	require.ErrorIs(t, svc.BlinkLED(0, tick, 1), errs.ErrInvalidArgument)
	require.NoError(t, svc.BlinkLED(tick, tick, 1))
	awaitCalls(t, led, true, false)

	h := launch(t, svc, logs)
	h.blink(tick, tick, 1)
	awaitCalls(t, led, true, false, true, false)
	h.stop()

	require.ErrorIs(t, svc.BlinkLED(tick, tick, 1), errs.ErrUnavailable)
	require.ErrorIs(t, svc.SetLED(true), errs.ErrUnavailable)
	require.Equal(t, []bool{true, false, true, false, false}, led.calls())
}

func TestShutdownStopsABlinkStartedBeforeRun(t *testing.T) {
	t.Parallel()
	led := &fakeLED{}
	svc, logs := newService(t, led)

	require.NoError(t, svc.BlinkLED(tick, tick, 0))
	require.Eventually(t, func() bool { return len(led.calls()) > 0 }, patience, tick)
	h := launch(t, svc, logs)
	h.stop()

	settled := len(led.calls())
	require.False(t, led.calls()[settled-1])
	time.Sleep(4 * tick)
	require.Len(t, led.calls(), settled)
}

func TestConcurrentLEDCallsNeverOverlapOnThePin(t *testing.T) {
	t.Parallel()
	led := &fakeLED{}
	h := run(t, led)
	h.blink(tick, tick, 0)

	var callers sync.WaitGroup
	failures := make(chan error, 8*40)
	for worker := range 8 {
		callers.Go(func() {
			for i := range 40 {
				var err error
				switch (worker + i) % 4 {
				case 0:
					err = h.svc.SetLED(true)
				case 1:
					err = h.svc.SetLED(false)
				case 2:
					err = h.svc.BlinkLED(tick/4, tick/4, 0)
				case 3:
					err = h.svc.BlinkLED(tick/4, tick/4, 2)
				}
				if err != nil {
					failures <- err
				}
			}
		})
	}
	callers.Wait()
	close(failures)
	for err := range failures {
		require.NoError(t, err)
	}

	h.stop()

	require.False(t, led.overlapped.Load())
	calls := led.calls()
	require.False(t, calls[len(calls)-1])
}

func TestLEDCallsRacingShutdownDoNotDeadlock(t *testing.T) {
	t.Parallel()
	led := &fakeLED{}
	h := run(t, led)
	h.blink(tick, tick, 0)

	var callers sync.WaitGroup
	failures := make(chan error, 8)
	for worker := range 8 {
		callers.Go(func() {
			for i := 0; ; i++ {
				var err error
				if (worker+i)%2 == 0 {
					err = h.svc.BlinkLED(tick/4, tick/4, 0)
				} else {
					err = h.svc.SetLED(i%3 == 0)
				}
				if errors.Is(err, errs.ErrUnavailable) {
					return
				}
				if err != nil {
					failures <- err
					return
				}
			}
		})
	}
	time.Sleep(10 * tick)
	h.stop()

	finished := make(chan struct{})
	go func() {
		callers.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(patience):
		t.Fatal("LED callers are still blocked after shutdown")
	}
	close(failures)
	for err := range failures {
		require.NoError(t, err)
	}
	require.False(t, led.overlapped.Load())
	calls := led.calls()
	require.False(t, calls[len(calls)-1])
}

func TestNothingTouchesThePinsAfterRunReturns(t *testing.T) {
	t.Parallel()
	led := &fakeLED{}
	a, b := newFakeButton(), newFakeButton()
	h := run(t, led, pin("A", a), pin("B", b))
	sub := h.svc.SubscribeButtons()
	defer sub.Close()
	h.blink(tick, tick, 0)
	a.press()
	requireEvent(t, sub, "A", peripherals.ButtonPressed)

	start := time.Now()
	h.stop()
	require.Less(t, time.Since(start), time.Second)

	calls := led.calls()
	waits := [2]int64{a.waits.Load(), b.waits.Load()}
	reads := [2]int64{a.reads.Load(), b.reads.Load()}
	b.press()
	time.Sleep(150 * tick)

	require.Equal(t, calls, led.calls())
	require.False(t, calls[len(calls)-1])
	require.Equal(t, waits, [2]int64{a.waits.Load(), b.waits.Load()})
	require.Equal(t, reads, [2]int64{a.reads.Load(), b.reads.Load()})
}
