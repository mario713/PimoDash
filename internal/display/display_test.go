package display

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/image/font/gofont/goregular"

	"github.com/mario713/pimodash/internal/assets"
	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/events"
	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/render"
)

const waitLimit = 10 * time.Second

func panel(t *testing.T, model string) inky.Spec {
	t.Helper()
	spec, ok := inky.SpecByModel(model)
	require.True(t, ok, model)
	return spec
}

func compact(spec inky.Spec) inky.Spec {
	spec.Width, spec.Height = 80, 48
	return spec
}

func compactSpectra(t *testing.T) inky.Spec {
	t.Helper()
	return compact(panel(t, inky.ModelImpression73Spectra))
}

func compactSevenColour(t *testing.T) inky.Spec {
	t.Helper()
	return compact(panel(t, inky.ModelImpression57))
}

type shown struct {
	frame   *image.Paletted
	options inky.ShowOptions
	ctx     context.Context
	started time.Time
	ended   time.Time
}

type fakeDriver struct {
	spec    inky.Spec
	entered chan struct{}
	release chan error

	mu         sync.Mutex
	shows      []shown
	active     int
	overlapped bool
}

func (d *fakeDriver) Show(ctx context.Context, frame *image.Paletted, options inky.ShowOptions) error {
	started := time.Now()
	if err := inky.CheckFrame(d.spec, frame); err != nil {
		return err
	}
	if err := inky.CheckShowOptions(d.spec, options); err != nil {
		return err
	}
	if options.Region != nil {
		region := *options.Region
		options.Region = &region
	}
	kept := image.NewPaletted(frame.Rect, frame.Palette)
	copy(kept.Pix, frame.Pix)

	d.mu.Lock()
	index := len(d.shows)
	d.shows = append(d.shows, shown{frame: kept, options: options, ctx: ctx, started: started})
	d.active++
	d.overlapped = d.overlapped || d.active > 1
	d.mu.Unlock()

	var err error
	if d.release != nil {
		d.entered <- struct{}{}
		err = <-d.release
	}

	d.mu.Lock()
	d.active--
	d.shows[index].ended = time.Now()
	d.mu.Unlock()
	return err
}

func (d *fakeDriver) shown() []shown {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]shown(nil), d.shows...)
}

func (d *fakeDriver) everOverlapped() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.overlapped
}

type storedAsset struct {
	data []byte
	kind assets.Kind
}

type fakeAssets struct {
	mu         sync.Mutex
	stored     map[string]storedAsset
	beforeRead func()
}

func (f *fakeAssets) put(id string, kind assets.Kind, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stored[id] = storedAsset{data: data, kind: kind}
}

func (f *fakeAssets) remove(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.stored, id)
}

func (f *fakeAssets) Read(id string) ([]byte, assets.Asset, error) {
	f.mu.Lock()
	hook := f.beforeRead
	f.beforeRead = nil
	asset, ok := f.stored[id]
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	if !ok {
		return nil, assets.Asset{}, fmt.Errorf("%w: asset %q", errs.ErrNotFound, id)
	}
	return asset.data, assets.Asset{ID: id, Kind: asset.kind, Size: int64(len(asset.data))}, nil
}

type harness struct {
	t        *testing.T
	spec     inky.Spec
	manager  *Manager
	driver   *fakeDriver
	assets   *fakeAssets
	events   *events.Subscription[Event]
	cancel   context.CancelFunc
	finished chan error
	wait     func() error
}

func baseConfig(spec inky.Spec, driver inky.Driver, store AssetReader) Config {
	return Config{
		Spec:           spec,
		Driver:         driver,
		Assets:         store,
		Border:         inky.InkWhite,
		Dither:         imaging.DitherFloydSteinberg,
		Saturation:     0.5,
		MaxImagePixels: 1 << 20,
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func newHarness(t *testing.T, spec inky.Spec, blocking bool, adjust ...func(*Config)) *harness {
	t.Helper()
	driver := &fakeDriver{spec: spec}
	if blocking {
		driver.entered = make(chan struct{}, 64)
		driver.release = make(chan error)
	}
	store := &fakeAssets{stored: map[string]storedAsset{}}
	cfg := baseConfig(spec, driver, store)
	for _, change := range adjust {
		change(&cfg)
	}
	manager, err := New(cfg)
	require.NoError(t, err)
	return &harness{t: t, spec: spec, manager: manager, driver: driver, assets: store, events: manager.Subscribe()}
}

func (h *harness) run() {
	h.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	h.finished = make(chan error, 1)
	go func() { h.finished <- h.manager.Run(ctx) }()
	h.wait = sync.OnceValue(func() error {
		limit := time.After(waitLimit)
		for {
			select {
			case err := <-h.finished:
				return err
			case h.driver.release <- nil:
			case <-limit:
				return fmt.Errorf("Run did not return within %s", waitLimit)
			}
		}
	})
	h.t.Cleanup(func() {
		cancel()
		require.NoError(h.t, h.wait())
	})
}

func (h *harness) shutdown() {
	h.t.Helper()
	h.cancel()
	require.NoError(h.t, h.wait())
}

func (h *harness) event() Event {
	h.t.Helper()
	select {
	case event, open := <-h.events.C():
		require.True(h.t, open, "the event stream closed")
		require.False(h.t, event.Time.IsZero())
		return event
	case <-time.After(waitLimit):
		require.FailNow(h.t, "no event arrived")
		return Event{}
	}
}

func (h *harness) expect(state RefreshState, id uint64) Event {
	h.t.Helper()
	event := h.event()
	require.Equal(h.t, state, event.State, "event for refresh %d", event.RefreshID)
	require.Equal(h.t, id, event.RefreshID)
	return event
}

func (h *harness) expectSuperseded(id, by uint64) {
	h.t.Helper()
	event := h.expect(StateSuperseded, id)
	require.Equal(h.t, by, event.SupersededBy)
}

func (h *harness) expectQuiet() {
	h.t.Helper()
	select {
	case event, open := <-h.events.C():
		require.FailNow(h.t, "unexpected event", "%+v (open: %t)", event, open)
	default:
	}
}

func (h *harness) expectClosed() {
	h.t.Helper()
	select {
	case event, open := <-h.events.C():
		require.False(h.t, open, "unexpected event %+v", event)
	case <-time.After(waitLimit):
		require.FailNow(h.t, "the event stream stayed open")
	}
}

func (h *harness) entered() {
	h.t.Helper()
	select {
	case <-h.driver.entered:
	case <-time.After(waitLimit):
		require.FailNow(h.t, "the driver was not called")
	}
}

func (h *harness) release(err error) {
	h.t.Helper()
	select {
	case h.driver.release <- err:
	case <-time.After(waitLimit):
		require.FailNow(h.t, "the driver was not waiting to be released")
	}
}

func (h *harness) refresh(req RefreshRequest) RefreshResult {
	h.t.Helper()
	result, err := h.manager.Refresh(context.Background(), req)
	require.NoError(h.t, err)
	return result
}

type call struct {
	result RefreshResult
	err    error
}

func (h *harness) refreshing(ctx context.Context, req RefreshRequest) <-chan call {
	returned := make(chan call, 1)
	go func() {
		result, err := h.manager.Refresh(ctx, req)
		returned <- call{result: result, err: err}
	}()
	return returned
}

func (h *harness) returned(pending <-chan call) call {
	h.t.Helper()
	select {
	case done := <-pending:
		return done
	case <-time.After(waitLimit):
		require.FailNow(h.t, "the call did not return")
		return call{}
	}
}

func (h *harness) preview(opts RenderOptions) *image.Paletted {
	h.t.Helper()
	preview, err := h.manager.Preview(opts)
	require.NoError(h.t, err)
	decoded, err := png.Decode(bytes.NewReader(preview.PNG))
	require.NoError(h.t, err)
	frame, ok := decoded.(*image.Paletted)
	require.True(h.t, ok)
	require.Equal(h.t, preview.Size, frame.Rect.Size())
	return frame
}

func (h *harness) ink(frame *image.Paletted, x, y int) inky.Ink {
	h.t.Helper()
	require.True(h.t, image.Pt(x, y).In(frame.Rect), "(%d,%d) is outside %v", x, y, frame.Rect)
	return h.spec.Palette[frame.ColorIndexAt(x, y)].Ink
}

func (h *harness) nominal(ink inky.Ink) color.RGBA {
	h.t.Helper()
	index, ok := h.spec.InkIndex(ink)
	require.True(h.t, ok)
	return h.spec.Palette[index].Nominal
}

func (h *harness) requireUniform(frame *image.Paletted, want inky.Ink) {
	h.t.Helper()
	index, ok := h.spec.InkIndex(want)
	require.True(h.t, ok)
	for i, got := range frame.Pix {
		if got != index {
			require.FailNow(h.t, "frame is not uniform", "pixel (%d,%d) is %s, want %s",
				i%frame.Stride, i/frame.Stride, h.spec.Palette[got].Ink, want)
		}
	}
}

func inkRect(bounds image.Rectangle, ink inky.Ink) render.Op {
	return render.Rect{Bounds: bounds, Fill: &render.Paint{Ink: ink}}
}

func solidPNG(t *testing.T, size image.Point, fill color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rectangle{Max: size})
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = fill.R, fill.G, fill.B, fill.A
	}
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, img))
	return encoded.Bytes()
}

func TestNewRejectsInvalidConfiguration(t *testing.T) {
	cases := map[string]func(*Config){
		"missing logger":           func(c *Config) { c.Logger = nil },
		"missing driver":           func(c *Config) { c.Driver = nil },
		"missing asset reader":     func(c *Config) { c.Assets = nil },
		"rotation off the grid":    func(c *Config) { c.Orientation.Rotation = 45 },
		"border ink not on panel":  func(c *Config) { c.Border = inky.InkOrange },
		"unset border":             func(c *Config) { c.Border = 0 },
		"unset dither":             func(c *Config) { c.Dither = 0 },
		"unknown dither":           func(c *Config) { c.Dither = imaging.DitherNone + 1 },
		"negative saturation":      func(c *Config) { c.Saturation = -0.01 },
		"saturation above one":     func(c *Config) { c.Saturation = 1.01 },
		"saturation not a number":  func(c *Config) { c.Saturation = math.NaN() },
		"negative refresh pause":   func(c *Config) { c.MinRefreshInterval = -time.Nanosecond },
		"zero image pixel limit":   func(c *Config) { c.MaxImagePixels = 0 },
		"negative image pixel cap": func(c *Config) { c.MaxImagePixels = -1 },
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			spec := compactSpectra(t)
			cfg := baseConfig(spec, &fakeDriver{spec: spec}, &fakeAssets{})
			breakIt(&cfg)
			manager, err := New(cfg)
			require.Error(t, err)
			require.Nil(t, manager)
		})
	}
}

func TestNewAcceptsTheEdgesOfTheValidRange(t *testing.T) {
	spec := compactSevenColour(t)
	for _, saturation := range []float64{0, 1} {
		for _, dither := range []imaging.Dither{imaging.DitherFloydSteinberg, imaging.DitherAtkinson, imaging.DitherBayer, imaging.DitherNone} {
			cfg := baseConfig(spec, &fakeDriver{spec: spec}, &fakeAssets{})
			cfg.Saturation, cfg.Dither = saturation, dither
			cfg.Border = inky.InkOrange
			cfg.Orientation = imaging.Orientation{Rotation: 270, FlipVertical: true}
			cfg.MaxImagePixels = 1
			_, err := New(cfg)
			require.NoError(t, err)
		}
	}
}

func TestNewStartsIdleWithAWhiteCanvas(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false, func(c *Config) {
		c.Orientation = imaging.Orientation{Rotation: 90, FlipHorizontal: true}
		c.Border = inky.InkBlue
	})

	require.Equal(t, State{
		Orientation: imaging.Orientation{Rotation: 90, FlipHorizontal: true},
		CanvasSize:  image.Pt(48, 80),
		Border:      inky.InkBlue,
	}, h.manager.State())

	canvas := h.preview(RenderOptions{})
	require.Equal(t, image.Rect(0, 0, 48, 80), canvas.Rect)
	h.requireUniform(canvas, inky.InkWhite)
	h.expectQuiet()
	require.Empty(t, h.driver.shown())
}

func TestStateFollowsTheQueue(t *testing.T) {
	h := newHarness(t, compactSpectra(t), true)

	first := h.refresh(RefreshRequest{Speed: inky.SpeedNormal})
	require.Equal(t, RefreshResult{RefreshID: 1, State: StateQueued}, first)
	state := h.manager.State()
	require.True(t, state.RefreshPending)
	require.False(t, state.Refreshing)

	before := time.Now()
	h.run()
	h.expect(StateQueued, 1)
	h.expect(StateStarted, 1)
	h.entered()
	state = h.manager.State()
	require.True(t, state.Refreshing)
	require.False(t, state.RefreshPending)
	require.Zero(t, state.LastRefreshID)
	require.True(t, state.LastRefreshTime.IsZero())

	second := h.refresh(RefreshRequest{Speed: inky.SpeedNormal})
	require.Equal(t, RefreshResult{RefreshID: 2, State: StateQueued}, second)
	h.expect(StateQueued, 2)
	state = h.manager.State()
	require.True(t, state.Refreshing)
	require.True(t, state.RefreshPending)

	h.release(nil)
	completed := h.expect(StateCompleted, 1)
	require.Positive(t, completed.Duration)
	h.expect(StateStarted, 2)
	h.entered()
	require.Equal(t, uint64(1), h.manager.State().LastRefreshID)
	h.release(nil)
	h.expect(StateCompleted, 2)

	state = h.manager.State()
	require.False(t, state.Refreshing)
	require.False(t, state.RefreshPending)
	require.Equal(t, uint64(2), state.LastRefreshID)
	require.False(t, state.LastRefreshTime.Before(before))
	require.False(t, state.LastRefreshTime.After(time.Now()))
}

func TestResolverColours(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false)
	resolve := h.manager.resolver

	for _, entry := range h.spec.Palette {
		got, err := resolve.Color(render.Paint{Ink: entry.Ink, RGB: color.RGBA{R: 1, G: 2, B: 3, A: 4}})
		require.NoError(t, err)
		require.Equal(t, entry.Nominal, got, entry.Ink.String())
	}

	_, err := resolve.Color(render.Paint{Ink: inky.InkOrange})
	require.ErrorIs(t, err, errs.ErrFailedPrecondition)
	require.ErrorContains(t, err, "orange")
	require.ErrorContains(t, err, h.spec.Model)

	for _, alpha := range []uint8{0, 0x80, 0xFF} {
		got, err := resolve.Color(render.Paint{RGB: color.RGBA{R: 10, G: 20, B: 30, A: alpha}})
		require.NoError(t, err)
		require.Equal(t, color.RGBA{R: 10, G: 20, B: 30, A: 0xFF}, got)
	}
}

func TestResolverFonts(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false)
	h.assets.put("go-regular", assets.KindFont, goregular.TTF)
	h.assets.put("dot", assets.KindImage, solidPNG(t, image.Pt(2, 2), color.RGBA{A: 0xFF}))
	resolve := h.manager.resolver

	builtin, err := resolve.Font(render.FontRef{Builtin: render.FontMonoBold})
	require.NoError(t, err)
	require.NotNil(t, builtin)

	_, err = resolve.Font(render.FontRef{})
	require.ErrorIs(t, err, errs.ErrInvalidArgument)

	stored, err := resolve.Font(render.FontRef{AssetID: "go-regular", Builtin: render.FontBold})
	require.NoError(t, err)
	require.Equal(t, "font/ttf", stored.MediaType())

	_, err = resolve.Font(render.FontRef{AssetID: "dot"})
	require.ErrorIs(t, err, errs.ErrInvalidArgument)
	require.ErrorContains(t, err, `asset "dot" is not a font`)

	_, err = resolve.Font(render.FontRef{AssetID: "absent"})
	require.ErrorIs(t, err, errs.ErrNotFound)
	require.ErrorContains(t, err, "absent")
}

func TestResolverImages(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false, func(c *Config) { c.MaxImagePixels = 100 })
	h.assets.put("go-regular", assets.KindFont, goregular.TTF)
	h.assets.put("strip", assets.KindImage, solidPNG(t, image.Pt(10, 4), color.RGBA{R: 0xFF, A: 0xFF}))
	h.assets.put("broken", assets.KindImage, []byte("not an image"))
	resolve := h.manager.resolver

	stored, err := resolve.Image(render.ImageRef{AssetID: "strip", Data: []byte("ignored")})
	require.NoError(t, err)
	require.Equal(t, image.Pt(10, 4), stored.Size())
	require.Equal(t, "image/png", stored.MediaType())

	inline, err := resolve.Image(render.ImageRef{Data: solidPNG(t, image.Pt(10, 10), color.RGBA{A: 0xFF})})
	require.NoError(t, err)
	require.Equal(t, image.Pt(10, 10), inline.Size())

	_, err = resolve.Image(render.ImageRef{Data: solidPNG(t, image.Pt(10, 11), color.RGBA{A: 0xFF})})
	require.ErrorIs(t, err, errs.ErrInvalidArgument)
	require.ErrorContains(t, err, "100 pixels")

	_, err = resolve.Image(render.ImageRef{AssetID: "go-regular"})
	require.ErrorIs(t, err, errs.ErrInvalidArgument)
	require.ErrorContains(t, err, `asset "go-regular" is not an image`)

	_, err = resolve.Image(render.ImageRef{AssetID: "absent"})
	require.ErrorIs(t, err, errs.ErrNotFound)

	for name, ref := range map[string]render.ImageRef{
		"undecodable asset": {AssetID: "broken"},
		"undecodable bytes": {Data: []byte("not an image")},
		"no source at all":  {},
	} {
		_, err = resolve.Image(ref)
		require.ErrorIs(t, err, errs.ErrInvalidArgument, name)
	}
}
