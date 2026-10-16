package board

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"periph.io/x/conn/v3/gpio"

	"github.com/mario713/pimodash/internal/inky"
)

const headerLines = 28

var errNoEEPROM = errors.New("fake i2c: no device answered")

type journal struct {
	mu      sync.Mutex
	entries []string
	steps   int
	failAt  int
}

func (j *journal) add(format string, args ...any) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.entries = append(j.entries, fmt.Sprintf(format, args...))
}

func (j *journal) step(name string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.steps++
	if j.steps == j.failAt {
		return fmt.Errorf("injected failure at %s", name)
	}
	return nil
}

func (j *journal) list() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]string(nil), j.entries...)
}

type fakeHost struct {
	journal *journal
	i2c     *fakeI2C
	i2cErr  error
	spi     *fakeSPI
	spiErr  error
	lines   map[int]*fakeLine
}

func newFakeHost() *fakeHost {
	j := &journal{}
	h := &fakeHost{
		journal: j,
		i2c:     &fakeI2C{journal: j, txErr: errNoEEPROM},
		spi:     &fakeSPI{journal: j},
		lines:   map[int]*fakeLine{},
	}
	for number := 0; number < headerLines; number++ {
		h.lines[number] = &fakeLine{
			journal: j,
			number:  number,
			halted:  make(chan struct{}, 1),
			edges:   make(chan struct{}),
		}
	}
	return h
}

func (h *fakeHost) openI2C() (i2cBus, error) {
	if h.i2cErr != nil {
		return nil, h.i2cErr
	}
	h.i2c.opens++
	h.journal.add("i2c open")
	return h.i2c, nil
}

func (h *fakeHost) openSPI(hz int64) (spiPort, error) {
	if err := h.journal.step("spi open"); err != nil {
		return nil, err
	}
	if h.spiErr != nil {
		return nil, h.spiErr
	}
	h.spi.opens++
	h.spi.hz = hz
	h.journal.add("spi open")
	return h.spi, nil
}

func (h *fakeHost) line(number int) (gpioLine, error) {
	if err := h.journal.step(fmt.Sprintf("gpio %d lookup", number)); err != nil {
		return nil, err
	}
	line := h.lines[number]
	line.mu.Lock()
	defer line.mu.Unlock()
	line.recorded.claims++
	return line, nil
}

func (h *fakeHost) claimed() []int {
	var numbers []int
	for number := 0; number < headerLines; number++ {
		if h.lines[number].state().claims > 0 {
			numbers = append(numbers, number)
		}
	}
	return numbers
}

func (h *fakeHost) requireReleased(t *testing.T) {
	t.Helper()
	require.Equal(t, h.spi.opens, h.spi.closeCount(), "spi")
	require.LessOrEqual(t, h.spi.opens, 1, "spi")
	for number := 0; number < headerLines; number++ {
		st := h.lines[number].state()
		require.LessOrEqual(t, st.claims, 1, "GPIO %d", number)
		require.Equal(t, st.claims, st.closes, "GPIO %d", number)
		require.Zero(t, st.waiting, "GPIO %d", number)
		require.False(t, st.closedWhileWaiting, "GPIO %d", number)
	}
}

type inputConfig struct {
	pull gpio.Pull
	edge gpio.Edge
}

type lineState struct {
	claims             int
	outs               []gpio.Level
	ins                []inputConfig
	waits              []time.Duration
	waiting            int
	halts              int
	closes             int
	closedWhileWaiting bool
}

type fakeLine struct {
	journal *journal
	number  int
	halted  chan struct{}
	edges   chan struct{}

	mu           sync.Mutex
	outErr       error
	inErr        error
	haltErr      error
	ignoredHalts int
	level        gpio.Level
	recorded     lineState
}

func (l *fakeLine) state() lineState {
	l.mu.Lock()
	defer l.mu.Unlock()
	st := l.recorded
	st.outs = append([]gpio.Level(nil), st.outs...)
	st.ins = append([]inputConfig(nil), st.ins...)
	st.waits = append([]time.Duration(nil), st.waits...)
	return st
}

func (l *fakeLine) failOutputs(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.outErr = err
}

func (l *fakeLine) setLevel(level gpio.Level) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.level = level
}

func (l *fakeLine) Out(level gpio.Level) error {
	if err := l.journal.step(fmt.Sprintf("gpio %d out", l.number)); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.outErr != nil {
		return l.outErr
	}
	l.recorded.outs = append(l.recorded.outs, level)
	l.journal.add("gpio %d out %s", l.number, level)
	return nil
}

func (l *fakeLine) In(pull gpio.Pull, edge gpio.Edge) error {
	if err := l.journal.step(fmt.Sprintf("gpio %d in", l.number)); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.inErr != nil {
		return l.inErr
	}
	l.recorded.ins = append(l.recorded.ins, inputConfig{pull: pull, edge: edge})
	l.journal.add("gpio %d in", l.number)
	return nil
}

func (l *fakeLine) Read() gpio.Level {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.level
}

func (l *fakeLine) WaitForEdge(timeout time.Duration) bool {
	select {
	case <-l.halted:
	default:
	}
	l.mu.Lock()
	l.recorded.waits = append(l.recorded.waits, timeout)
	l.recorded.waiting++
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.recorded.waiting--
		l.mu.Unlock()
	}()

	var expired <-chan time.Time
	if timeout > 0 {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		expired = timer.C
	}
	select {
	case <-l.edges:
		return true
	case <-l.halted:
		return false
	case <-expired:
		return false
	}
}

func (l *fakeLine) Halt() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.recorded.halts++
	if l.haltErr != nil {
		return l.haltErr
	}
	if l.ignoredHalts > 0 {
		l.ignoredHalts--
		return nil
	}
	select {
	case l.halted <- struct{}{}:
	default:
	}
	return nil
}

func (l *fakeLine) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.recorded.closes++
	if l.recorded.waiting > 0 {
		l.recorded.closedWhileWaiting = true
	}
	l.journal.add("gpio %d close", l.number)
}

type fakeSPI struct {
	journal *journal
	max     int
	opens   int
	hz      int64

	mu       sync.Mutex
	failAt   int
	closeErr error
	chunks   [][]byte
	closes   int
}

func (s *fakeSPI) Tx(w, r []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(w) == 0 || r != nil {
		return errors.New("fake spi: want a write-only transfer that carries data")
	}
	if s.max > 0 && len(w) > s.max {
		return fmt.Errorf("fake spi: transfer of %d bytes exceeds the limit of %d", len(w), s.max)
	}
	if len(s.chunks)+1 == s.failAt {
		return errSPITransfer
	}
	s.chunks = append(s.chunks, bytes.Clone(w))
	return nil
}

func (s *fakeSPI) MaxTxSize() int {
	return s.max
}

func (s *fakeSPI) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closes++
	s.journal.add("spi close")
	return s.closeErr
}

func (s *fakeSPI) closeCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closes
}

func (s *fakeSPI) sent() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]byte(nil), s.chunks...)
}

var errSPITransfer = errors.New("fake spi: transfer failed")

type fakeI2C struct {
	journal  *journal
	data     []byte
	txErr    error
	closeErr error
	opens    int
	closes   int
	addr     uint16
	written  []byte
	readLen  int
}

func (b *fakeI2C) Tx(addr uint16, w, r []byte) error {
	b.addr = addr
	b.written = bytes.Clone(w)
	b.readLen = len(r)
	b.journal.add("i2c tx")
	if b.txErr != nil {
		return b.txErr
	}
	copy(r, b.data)
	return nil
}

func (b *fakeI2C) Close() error {
	b.closes++
	b.journal.add("i2c close")
	return b.closeErr
}

func (b *fakeI2C) answer(data []byte) {
	b.data = data
	b.txErr = nil
}

const eepromWriteTime = "2025-03-04 05:06:07.8"

func eepromBytes(variant uint8) []byte {
	data := make([]byte, inky.EEPROMSize)
	binary.LittleEndian.PutUint16(data[0:2], 800)
	binary.LittleEndian.PutUint16(data[2:4], 480)
	data[4] = 6
	data[5] = 12
	data[6] = variant
	data[7] = uint8(len(eepromWriteTime))
	copy(data[8:], eepromWriteTime)
	return data
}

type logCapture struct {
	mu      sync.Mutex
	records []slog.Record
}

func (c *logCapture) Enabled(context.Context, slog.Level) bool {
	return true
}

func (c *logCapture) Handle(_ context.Context, record slog.Record) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.records = append(c.records, record)
	return nil
}

func (c *logCapture) WithAttrs([]slog.Attr) slog.Handler {
	return c
}

func (c *logCapture) WithGroup(string) slog.Handler {
	return c
}

func (c *logCapture) warnings() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var messages []string
	for _, record := range c.records {
		if record.Level == slog.LevelWarn {
			messages = append(messages, record.Message)
		}
	}
	return messages
}

type stubDriver struct{}

func (stubDriver) Show(context.Context, *image.Paletted, inky.ShowOptions) error {
	return nil
}

type driverCapture struct {
	journal *journal
	err     error
	calls   int
	spec    inky.Spec
	bus     inky.Bus
}

func (c *driverCapture) factory(spec inky.Spec, bus inky.Bus) (inky.Driver, error) {
	c.calls++
	c.spec = spec
	c.bus = bus
	if err := c.journal.step("driver factory"); err != nil {
		return nil, err
	}
	if c.err != nil {
		return nil, c.err
	}
	return stubDriver{}, nil
}

type rig struct {
	host    *fakeHost
	logs    *logCapture
	drivers *driverCapture
}

func newRig() *rig {
	host := newFakeHost()
	return &rig{
		host:    host,
		logs:    &logCapture{},
		drivers: &driverCapture{journal: host.journal},
	}
}

func (r *rig) options(driver, model string) Options {
	return Options{
		Driver:    driver,
		Model:     model,
		NewDriver: r.drivers.factory,
		Logger:    slog.New(r.logs),
	}
}

func (r *rig) open(driver, model string) (*Board, error) {
	return open(r.options(driver, model), r.host)
}

func (r *rig) mustOpenPanel(t *testing.T, model string) *Board {
	t.Helper()
	b, err := r.open(DriverAuto, model)
	require.NoError(t, err)
	require.Equal(t, model, b.Spec.Model)
	require.Equal(t, inky.DetectedByConfig, b.Detection.Source)
	return b
}

func mustSpec(t *testing.T, model string) inky.Spec {
	t.Helper()
	spec, ok := inky.SpecByModel(model)
	require.True(t, ok)
	return spec
}
