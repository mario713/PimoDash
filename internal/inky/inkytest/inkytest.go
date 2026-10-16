package inkytest

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/inky"
)

//go:embed testdata/scenarios.json testdata/traces
var testdata embed.FS

const inlineTxLimit = 32

type BusyScript struct {
	Stuck bool
	Reset time.Duration
	After map[byte]time.Duration
}

type Scenario struct {
	Name    string
	Spec    inky.Spec
	Options inky.ShowOptions
	Busy    BusyScript
	Trace   string
}

type scenarioRecord struct {
	Name   string `json:"name"`
	Model  string `json:"model"`
	Border string `json:"border"`
	Speed  string `json:"speed"`
	Region *struct {
		X int `json:"x"`
		Y int `json:"y"`
		W int `json:"w"`
		H int `json:"h"`
	} `json:"region"`
	Busy struct {
		Stuck   bool             `json:"stuck"`
		ResetMS int64            `json:"reset_ms"`
		AfterMS map[string]int64 `json:"after_ms"`
	} `json:"busy"`
}

var speeds = map[string]inky.Speed{
	"normal": inky.SpeedNormal,
	"medium": inky.SpeedMedium,
	"fast":   inky.SpeedFast,
}

func Scenarios(t testing.TB, controller inky.Controller) []Scenario {
	t.Helper()
	raw, err := testdata.ReadFile("testdata/scenarios.json")
	require.NoError(t, err)
	var records []scenarioRecord
	require.NoError(t, json.Unmarshal(raw, &records))

	var out []Scenario
	for _, record := range records {
		spec, ok := inky.SpecByModel(record.Model)
		require.True(t, ok, "scenario %s names unknown model %s", record.Name, record.Model)
		if spec.Controller != controller {
			continue
		}
		out = append(out, record.scenario(t, spec))
	}
	require.NotEmpty(t, out, "no scenarios for controller %s", controller)
	return out
}

func (r scenarioRecord) scenario(t testing.TB, spec inky.Spec) Scenario {
	t.Helper()
	border, err := inky.ParseInk(r.Border)
	require.NoError(t, err, "scenario %s", r.Name)
	speed, ok := speeds[r.Speed]
	require.True(t, ok, "scenario %s names unknown speed %s", r.Name, r.Speed)

	options := inky.ShowOptions{Speed: speed, Border: border}
	if r.Region != nil {
		region := image.Rect(r.Region.X, r.Region.Y, r.Region.X+r.Region.W, r.Region.Y+r.Region.H)
		options.Region = &region
	}

	busy := BusyScript{
		Stuck: r.Busy.Stuck,
		Reset: time.Duration(r.Busy.ResetMS) * time.Millisecond,
		After: make(map[byte]time.Duration, len(r.Busy.AfterMS)),
	}
	for command, ms := range r.Busy.AfterMS {
		code, err := strconv.ParseUint(command, 10, 8)
		require.NoError(t, err, "scenario %s", r.Name)
		busy.After[byte(code)] = time.Duration(ms) * time.Millisecond
	}

	trace, err := testdata.ReadFile("testdata/traces/" + r.Name + ".trace")
	require.NoError(t, err)

	return Scenario{Name: r.Name, Spec: spec, Options: options, Busy: busy, Trace: string(trace)}
}

func (s Scenario) Run(t testing.TB, newDriver func(inky.Spec, inky.Bus) (inky.Driver, error)) {
	t.Helper()
	bus := NewBus(s.Spec, s.Busy)
	driver, err := newDriver(s.Spec, bus)
	require.NoError(t, err)

	err = driver.Show(context.Background(), Frame(s.Spec), s.Options)
	if s.Busy.Stuck {
		require.ErrorIs(t, err, inky.ErrRefreshTimeout)
	} else {
		require.NoError(t, err)
	}
	RequireTrace(t, s.Trace, bus.Trace())
}

func Frame(spec inky.Spec) *image.Paletted {
	frame := image.NewPaletted(spec.Bounds(), spec.NominalPalette())
	inks := len(spec.Palette)
	for y := 0; y < spec.Height; y++ {
		for x := 0; x < spec.Width; x++ {
			frame.Pix[y*frame.Stride+x] = uint8((3*x + 5*y + (x>>4)*(y>>4)) % inks)
		}
	}
	return frame
}

func RequireTrace(t testing.TB, want, got string) {
	t.Helper()
	if want == got {
		return
	}
	wantLines := strings.Split(want, "\n")
	gotLines := strings.Split(got, "\n")
	for i := 0; i < len(wantLines) || i < len(gotLines); i++ {
		w, g := "<end of trace>", "<end of trace>"
		if i < len(wantLines) {
			w = wantLines[i]
		}
		if i < len(gotLines) {
			g = gotLines[i]
		}
		if w != g {
			require.FailNow(t, "trace differs from the reference", "line %d\nwant: %s\ngot:  %s\npreceding lines:\n%s",
				i+1, w, g, strings.Join(wantLines[max(0, i-8):i], "\n"))
		}
	}
}

type eventKind uint8

const (
	eventSet eventKind = iota + 1
	eventTx
	eventSleep
)

type event struct {
	kind     eventKind
	line     inky.Line
	high     bool
	data     []byte
	duration time.Duration
}

type Bus struct {
	OnSleep func(elapsed time.Duration)

	script     BusyScript
	levels     map[inky.Line]bool
	now        time.Duration
	lowUntil   time.Duration
	events     []event
	operations int
	failAt     int
	failure    error
}

func NewBus(spec inky.Spec, script BusyScript) *Bus {
	levels := map[inky.Line]bool{inky.LineReset: true, inky.LineDC: false, inky.LineCS0: true}
	if len(spec.Pins.CS) > 1 {
		levels[inky.LineCS1] = true
	}
	return &Bus{script: script, levels: levels}
}

func (b *Bus) FailAt(operation int, err error) {
	b.failAt = operation
	b.failure = err
}

func (b *Bus) Operations() int {
	return b.operations
}

func (b *Bus) Elapsed() time.Duration {
	return b.now
}

func (b *Bus) step() error {
	b.operations++
	if b.failure != nil && b.operations >= b.failAt {
		return b.failure
	}
	return nil
}

func (b *Bus) holdBusy(d time.Duration) {
	b.lowUntil = max(b.lowUntil, b.now+d)
}

func (b *Bus) Set(line inky.Line, high bool) error {
	if err := b.step(); err != nil {
		return err
	}
	level, wired := b.levels[line]
	if !wired {
		return fmt.Errorf("inkytest: line %s is not wired on this panel", line)
	}
	if level == high {
		return nil
	}
	b.levels[line] = high
	b.events = append(b.events, event{kind: eventSet, line: line, high: high})
	if line == inky.LineReset && high {
		b.holdBusy(b.script.Reset)
	}
	return nil
}

func (b *Bus) Ready() (bool, error) {
	if err := b.step(); err != nil {
		return false, err
	}
	if b.script.Stuck {
		return false, nil
	}
	return b.now >= b.lowUntil, nil
}

func (b *Bus) Tx(data []byte) error {
	if err := b.step(); err != nil {
		return err
	}
	if !b.levels[inky.LineDC] {
		for _, command := range data {
			if hold, ok := b.script.After[command]; ok {
				b.holdBusy(hold)
			}
		}
	}
	if last := len(b.events) - 1; last >= 0 && b.events[last].kind == eventTx {
		b.events[last].data = append(b.events[last].data, data...)
		return nil
	}
	b.events = append(b.events, event{kind: eventTx, data: append([]byte(nil), data...)})
	return nil
}

func (b *Bus) Sleep(ctx context.Context, d time.Duration) error {
	if err := b.step(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	b.now += d
	if last := len(b.events) - 1; last >= 0 && b.events[last].kind == eventSleep {
		b.events[last].duration += d
	} else {
		b.events = append(b.events, event{kind: eventSleep, duration: d})
	}
	if b.OnSleep != nil {
		b.OnSleep(b.now)
	}
	return nil
}

func (b *Bus) Trace() string {
	var out strings.Builder
	for _, e := range b.events {
		switch e.kind {
		case eventSet:
			level := 0
			if e.high {
				level = 1
			}
			fmt.Fprintf(&out, "set %s %d\n", e.line, level)
		case eventSleep:
			fmt.Fprintf(&out, "sleep %d\n", e.duration.Nanoseconds())
		case eventTx:
			if len(e.data) <= inlineTxLimit {
				fmt.Fprintf(&out, "tx %s\n", hex.EncodeToString(e.data))
				continue
			}
			sum := sha256.Sum256(e.data)
			fmt.Fprintf(&out, "tx %d sha256:%s\n", len(e.data), hex.EncodeToString(sum[:]))
		}
	}
	return out.String()
}
