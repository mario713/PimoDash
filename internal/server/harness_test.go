package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"io"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
	"github.com/mario713/pimodash/internal/assets"
	"github.com/mario713/pimodash/internal/display"
	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/events"
	"github.com/mario713/pimodash/internal/host"
	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/peripherals"
	"github.com/mario713/pimodash/internal/render"
	"github.com/mario713/pimodash/internal/server"
)

const (
	testTimeout       = 5 * time.Second
	testMessageBytes  = 4 << 20
	testEventBuffer   = 16
	testListenerBytes = 1 << 20
)

type recorder struct {
	mu    sync.Mutex
	calls []any
	err   error
}

func (r *recorder) note(call any) error {
	r.calls = append(r.calls, call)
	return r.err
}

func (r *recorder) record(call any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.note(call)
}

func (r *recorder) failWith(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.err = err
}

func (r *recorder) takeCalls() []any {
	r.mu.Lock()
	defer r.mu.Unlock()
	calls := r.calls
	r.calls = nil
	return calls
}

type fakeEvents[E any] struct {
	hub      *events.Hub[E]
	handed   chan *events.Subscription[E]
	prepared *events.Subscription[E]
}

func newFakeEvents[E any]() *fakeEvents[E] {
	return &fakeEvents[E]{
		hub:    events.NewHub[E](testEventBuffer),
		handed: make(chan *events.Subscription[E], testEventBuffer),
	}
}

func (f *fakeEvents[E]) subscribe() *events.Subscription[E] {
	sub := f.prepared
	if sub == nil {
		sub = f.hub.Subscribe()
	}
	f.handed <- sub
	return sub
}

type clearCall struct {
	Paint render.Paint
}

type drawCall struct {
	Ops       []render.Op
	Antialias bool
}

type setBorderCall struct {
	Ink inky.Ink
}

type previewCall struct {
	Options display.RenderOptions
}

type fakeDisplay struct {
	recorder
	state   display.State
	result  display.RefreshResult
	canvas  image.Point
	preview display.Preview
	events  *fakeEvents[display.Event]
}

func (d *fakeDisplay) set(change func(*fakeDisplay)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	change(d)
}

func (d *fakeDisplay) State() display.State {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.state
}

func (d *fakeDisplay) Clear(_ context.Context, p render.Paint) error {
	return d.record(clearCall{Paint: p})
}

func (d *fakeDisplay) Draw(_ context.Context, ops []render.Op, antialias bool) error {
	return d.record(drawCall{Ops: ops, Antialias: antialias})
}

func (d *fakeDisplay) Refresh(_ context.Context, req display.RefreshRequest) (display.RefreshResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.result, d.note(req)
}

func (d *fakeDisplay) ShowImage(_ context.Context, req display.ShowImageRequest) (display.RefreshResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.result, d.note(req)
}

func (d *fakeDisplay) SetOrientation(o imaging.Orientation) (image.Point, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.canvas, d.note(o)
}

func (d *fakeDisplay) SetBorder(ink inky.Ink) error {
	return d.record(setBorderCall{Ink: ink})
}

func (d *fakeDisplay) Preview(opts display.RenderOptions) (display.Preview, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.preview, d.note(previewCall{Options: opts})
}

func (d *fakeDisplay) Subscribe() *events.Subscription[display.Event] {
	return d.events.subscribe()
}

type putCall struct {
	ID       string
	Content  []byte
	ReadCode codes.Code
}

type deleteCall struct {
	ID string
}

type fakeAssets struct {
	recorder
	stored    []assets.Asset
	put       assets.Asset
	maxBytes  int
	receiving chan struct{}
}

type announcingReader struct {
	source    io.Reader
	receiving chan struct{}
	announced bool
}

func (r *announcingReader) Read(p []byte) (int, error) {
	n, err := r.source.Read(p)
	if n > 0 && !r.announced {
		r.announced = true
		close(r.receiving)
	}
	return n, err
}

func (a *fakeAssets) Put(_ context.Context, id string, r io.Reader) (assets.Asset, error) {
	content, readErr := a.read(r)
	a.mu.Lock()
	defer a.mu.Unlock()
	err := a.note(putCall{ID: id, Content: content, ReadCode: status.Code(readErr)})
	if readErr != nil {
		return assets.Asset{}, fmt.Errorf("fake assets: read upload: %w", readErr)
	}
	if a.maxBytes > 0 && len(content) > a.maxBytes {
		return assets.Asset{}, fmt.Errorf("%w: asset is larger than %d bytes", errs.ErrResourceExhausted, a.maxBytes)
	}
	return a.put, err
}

func (a *fakeAssets) read(r io.Reader) ([]byte, error) {
	if a.receiving != nil {
		r = &announcingReader{source: r, receiving: a.receiving}
	}
	if a.maxBytes > 0 {
		r = io.LimitReader(r, int64(a.maxBytes)+1)
	}
	return io.ReadAll(r)
}

func (a *fakeAssets) List() ([]assets.Asset, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stored, a.err
}

func (a *fakeAssets) Delete(id string) error {
	return a.record(deleteCall{ID: id})
}

type setLEDCall struct {
	On bool
}

type blinkLEDCall struct {
	On    time.Duration
	Off   time.Duration
	Count uint32
}

type fakePeripherals struct {
	recorder
	events *fakeEvents[peripherals.ButtonEvent]
}

func (p *fakePeripherals) SetLED(on bool) error {
	return p.record(setLEDCall{On: on})
}

func (p *fakePeripherals) BlinkLED(on, off time.Duration, count uint32) error {
	return p.record(blinkLEDCall{On: on, Off: off, Count: count})
}

func (p *fakePeripherals) SubscribeButtons() *events.Subscription[peripherals.ButtonEvent] {
	return p.events.subscribe()
}

type fakeHost struct {
	recorder
	info host.Info
}

func (h *fakeHost) Read() (host.Info, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.info, h.err
}

type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *logBuffer) records(t *testing.T) []map[string]any {
	t.Helper()
	var records []map[string]any
	decoder := json.NewDecoder(bytes.NewBufferString(b.String()))
	for decoder.More() {
		var record map[string]any
		require.NoError(t, decoder.Decode(&record))
		records = append(records, record)
	}
	return records
}

type fixture struct {
	deps        server.Deps
	options     server.Options
	display     *fakeDisplay
	assets      *fakeAssets
	peripherals *fakePeripherals
	host        *fakeHost
	logs        *logBuffer
}

func newFixture() *fixture {
	f := &fixture{
		display:     &fakeDisplay{events: newFakeEvents[display.Event]()},
		assets:      &fakeAssets{},
		peripherals: &fakePeripherals{events: newFakeEvents[peripherals.ButtonEvent]()},
		host:        &fakeHost{},
		logs:        &logBuffer{},
	}
	f.deps = server.Deps{
		Spec:        testSpec(),
		Detection:   inky.Detection{Source: inky.DetectedMock},
		Host:        f.host,
		Display:     f.display,
		Assets:      f.assets,
		Peripherals: f.peripherals,
		Build:       server.Build{Version: "1.2.3", Commit: "abc1234", GoVersion: "go1.27.0"},
		Logger:      slog.New(slog.NewJSONHandler(f.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
	f.options = server.Options{MaxMessageBytes: testMessageBytes}
	return f
}

func testSpec() inky.Spec {
	return inky.Spec{
		Model:      "test-panel",
		Name:       "Test Panel",
		Controller: inky.ControllerE673,
		Width:      800,
		Height:     480,
		Palette: []inky.InkColor{
			{Ink: inky.InkBlack, Nominal: color.RGBA{A: 255}, Measured: color.RGBA{R: 10, G: 20, B: 30, A: 255}},
			{Ink: inky.InkWhite, Nominal: color.RGBA{R: 255, G: 255, B: 255, A: 255}, Measured: color.RGBA{R: 161, G: 164, B: 165, A: 255}},
			{Ink: inky.InkRed, Nominal: color.RGBA{R: 255, A: 255}, Measured: color.RGBA{R: 156, G: 72, B: 75, A: 255}},
		},
		PartialRefresh: true,
		Speeds:         []inky.Speed{inky.SpeedNormal, inky.SpeedMedium, inky.SpeedFast},
		LED:            13,
		Buttons: []inky.Button{
			{Name: "A", GPIO: 5},
			{Name: "B", GPIO: 6},
			{Name: "C", GPIO: 16},
			{Name: "D", GPIO: 24},
		},
	}
}

func (f *fixture) serve(t *testing.T) *bufconn.Listener {
	t.Helper()
	srv, err := server.New(f.deps, f.options)
	require.NoError(t, err)
	listener := bufconn.Listen(testListenerBytes)
	served := make(chan error, 1)
	go func() { served <- srv.Serve(listener) }()
	t.Cleanup(func() {
		srv.Stop()
		require.NoError(t, <-served)
	})
	return listener
}

func (f *fixture) connect(t *testing.T) *grpc.ClientConn {
	t.Helper()
	return dial(t, f.serve(t), insecure.NewCredentials())
}

func dial(t *testing.T, listener *bufconn.Listener, creds credentials.TransportCredentials) *grpc.ClientConn {
	t.Helper()
	conn, err := grpc.NewClient("passthrough:///pimodash",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(creds),
	)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	return conn
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	t.Cleanup(cancel)
	return ctx
}

func requireProto(t *testing.T, want, got proto.Message) {
	t.Helper()
	require.Truef(t, proto.Equal(want, got), "want:\n%s\ngot:\n%s", prototext.Format(want), prototext.Format(got))
}

func requireCode(t *testing.T, want codes.Code, err error) {
	t.Helper()
	require.Equalf(t, want, status.Code(err), "error: %v", err)
}

func inkPaint(ink pimodashv1.Ink) *pimodashv1.Paint {
	return &pimodashv1.Paint{Kind: &pimodashv1.Paint_Ink{Ink: ink}}
}

func rgbPaint(red, green, blue uint32) *pimodashv1.Paint {
	return &pimodashv1.Paint{Kind: &pimodashv1.Paint_Rgb{Rgb: &pimodashv1.Rgb{Red: red, Green: green, Blue: blue}}}
}

func pbRect(x, y int32, width, height uint32) *pimodashv1.Rect {
	return &pimodashv1.Rect{X: x, Y: y, Width: width, Height: height}
}

func pbPoint(x, y int32) *pimodashv1.Point {
	return &pimodashv1.Point{X: x, Y: y}
}

func pbStroke(paint *pimodashv1.Paint, width float32) *pimodashv1.Stroke {
	return &pimodashv1.Stroke{Paint: paint, Width: width}
}

func rectOp(r *pimodashv1.DrawRect) *pimodashv1.DrawOp {
	return &pimodashv1.DrawOp{Op: &pimodashv1.DrawOp_Rect{Rect: r}}
}

func ellipseOp(e *pimodashv1.DrawEllipse) *pimodashv1.DrawOp {
	return &pimodashv1.DrawOp{Op: &pimodashv1.DrawOp_Ellipse{Ellipse: e}}
}

func lineOp(l *pimodashv1.DrawLine) *pimodashv1.DrawOp {
	return &pimodashv1.DrawOp{Op: &pimodashv1.DrawOp_Line{Line: l}}
}

func polygonOp(p *pimodashv1.DrawPolygon) *pimodashv1.DrawOp {
	return &pimodashv1.DrawOp{Op: &pimodashv1.DrawOp_Polygon{Polygon: p}}
}

func textOp(t *pimodashv1.DrawText) *pimodashv1.DrawOp {
	return &pimodashv1.DrawOp{Op: &pimodashv1.DrawOp_Text{Text: t}}
}

func imageOp(i *pimodashv1.DrawImage) *pimodashv1.DrawOp {
	return &pimodashv1.DrawOp{Op: &pimodashv1.DrawOp_Image{Image: i}}
}

func uploadHeader(id string) *pimodashv1.UploadAssetRequest {
	return &pimodashv1.UploadAssetRequest{Part: &pimodashv1.UploadAssetRequest_Header{Header: &pimodashv1.UploadAssetHeader{Id: id}}}
}

func uploadChunk(data []byte) *pimodashv1.UploadAssetRequest {
	return &pimodashv1.UploadAssetRequest{Part: &pimodashv1.UploadAssetRequest_Chunk{Chunk: data}}
}
