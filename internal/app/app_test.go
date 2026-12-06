package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
	"github.com/mario713/pimodash/internal/config"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/inky/board"
	"github.com/mario713/pimodash/internal/inky/mock"
	"github.com/mario713/pimodash/internal/server"
)

const (
	testToken   = "correct horse battery staple"
	callTimeout = 20 * time.Second
)

var testBuild = server.Build{Version: "1.2.3", Commit: "abc1234", GoVersion: runtime.Version()}

type instance struct {
	conn   *grpc.ClientConn
	frames string
	stop   func() error
}

func testConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := config.Default()
	cfg.Server.Listen = "127.0.0.1:0"
	cfg.Server.Auth.Token = testToken
	cfg.Display.Driver = board.DriverMock
	cfg.Display.MinRefreshInterval = 0
	cfg.Display.MockDir = filepath.Join(t.TempDir(), "frames")
	cfg.Assets.Dir = filepath.Join(t.TempDir(), "assets")
	require.NoError(t, cfg.Validate())
	return cfg
}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func start(t *testing.T, cfg config.Config) *instance {
	t.Helper()
	application, err := New(cfg, testBuild, quietLogger())
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	go func() { finished <- application.Run(ctx) }()
	stop := sync.OnceValue(func() error {
		cancel()
		return <-finished
	})

	address := application.Addr()
	target := address.String()
	if address.Network() == "unix" {
		target = "unix://" + target
	}
	conn, err := grpc.NewClient(target, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, stop())
		require.NoError(t, conn.Close())
	})
	return &instance{conn: conn, frames: cfg.Display.MockDir, stop: stop}
}

func authorized(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	t.Cleanup(cancel)
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+testToken)
}

func (d *instance) screen(t *testing.T) *image.Paletted {
	t.Helper()
	file, err := os.Open(filepath.Join(d.frames, mock.FrameFile))
	require.NoError(t, err)
	defer file.Close()
	decoded, err := png.Decode(file)
	require.NoError(t, err)
	frame, ok := decoded.(*image.Paletted)
	require.True(t, ok)
	return frame
}

func nominal(t *testing.T, model string, ink inky.Ink) color.RGBA {
	t.Helper()
	spec, ok := inky.SpecByModel(model)
	require.True(t, ok)
	index, ok := spec.InkIndex(ink)
	require.True(t, ok)
	return spec.Palette[index].Nominal
}

func solidPNG(t *testing.T, size image.Point, fill color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rectangle{Max: size})
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = fill.R, fill.G, fill.B, fill.A
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func inkPaint(ink pimodashv1.Ink) *pimodashv1.Paint {
	return &pimodashv1.Paint{Kind: &pimodashv1.Paint_Ink{Ink: ink}}
}

func requireCode(t *testing.T, want codes.Code, err error) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, want, status.Code(err), err.Error())
}

func TestDeviceInfoDescribesTheMockPanel(t *testing.T) {
	d := start(t, testConfig(t))

	info, err := pimodashv1.NewDeviceServiceClient(d.conn).GetDeviceInfo(authorized(t), &pimodashv1.GetDeviceInfoRequest{})
	require.NoError(t, err)

	require.Equal(t, inky.ModelImpression73Spectra, info.GetDisplay().GetModel())
	require.Equal(t, uint32(800), info.GetDisplay().GetWidth())
	require.Equal(t, uint32(480), info.GetDisplay().GetHeight())
	require.Len(t, info.GetDisplay().GetPalette(), 6)
	require.Equal(t, pimodashv1.DetectionSource_DETECTION_SOURCE_MOCK, info.GetDisplay().GetDetectionSource())
	require.True(t, info.GetCapabilities().GetLed())
	require.True(t, info.GetCapabilities().GetPartialRefresh())
	require.Len(t, info.GetCapabilities().GetButtons(), 4)
	require.Equal(t, "1.2.3", info.GetService().GetVersion())
	require.Equal(t, "abc1234", info.GetService().GetCommit())
	require.Equal(t, server.APIVersion, info.GetService().GetApiVersion())
	require.Equal(t, runtime.GOARCH, info.GetHost().GetArchitecture())
}

func TestCallsNeedTheBearerToken(t *testing.T) {
	d := start(t, testConfig(t))
	devices := pimodashv1.NewDeviceServiceClient(d.conn)
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()

	_, err := devices.GetDeviceInfo(ctx, &pimodashv1.GetDeviceInfoRequest{})
	requireCode(t, codes.Unauthenticated, err)

	wrong := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer not the token")
	_, err = devices.GetDeviceInfo(wrong, &pimodashv1.GetDeviceInfoRequest{})
	requireCode(t, codes.Unauthenticated, err)

	stream, err := pimodashv1.NewDisplayServiceClient(d.conn).WatchDisplay(ctx, &pimodashv1.WatchDisplayRequest{})
	require.NoError(t, err)
	_, err = stream.Recv()
	requireCode(t, codes.Unauthenticated, err)

	health, err := healthpb.NewHealthClient(d.conn).Check(ctx, &healthpb.HealthCheckRequest{})
	require.NoError(t, err)
	require.Equal(t, healthpb.HealthCheckResponse_SERVING, health.GetStatus())
}

func TestAuthenticationCanBeTurnedOff(t *testing.T) {
	cfg := testConfig(t)
	cfg.Server.Auth = config.Auth{Mode: config.AuthNone}
	require.NoError(t, cfg.Validate())
	d := start(t, cfg)
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()

	_, err := pimodashv1.NewDeviceServiceClient(d.conn).GetDeviceInfo(ctx, &pimodashv1.GetDeviceInfoRequest{})
	require.NoError(t, err)
}

func TestDrawingReachesThePanel(t *testing.T) {
	d := start(t, testConfig(t))
	ctx := authorized(t)
	display := pimodashv1.NewDisplayServiceClient(d.conn)

	events, err := display.WatchDisplay(ctx, &pimodashv1.WatchDisplayRequest{})
	require.NoError(t, err)
	_, err = events.Header()
	require.NoError(t, err)

	_, err = display.Draw(ctx, &pimodashv1.DrawRequest{Ops: []*pimodashv1.DrawOp{
		{Op: &pimodashv1.DrawOp_Rect{Rect: &pimodashv1.DrawRect{
			Bounds: &pimodashv1.Rect{X: 100, Y: 100, Width: 200, Height: 100},
			Fill:   inkPaint(pimodashv1.Ink_INK_RED),
		}}},
		{Op: &pimodashv1.DrawOp_Text{Text: &pimodashv1.DrawText{
			Text:     "PimoDash",
			Position: &pimodashv1.Point{X: 400, Y: 300},
			Size:     48,
			Paint:    inkPaint(pimodashv1.Ink_INK_BLACK),
		}}},
	}})
	require.NoError(t, err)

	refreshed, err := display.Refresh(ctx, &pimodashv1.RefreshRequest{Wait: true})
	require.NoError(t, err)
	require.Equal(t, pimodashv1.RefreshState_REFRESH_STATE_COMPLETED, refreshed.GetState())
	require.NotZero(t, refreshed.GetRefreshId())

	for _, want := range []pimodashv1.RefreshState{
		pimodashv1.RefreshState_REFRESH_STATE_QUEUED,
		pimodashv1.RefreshState_REFRESH_STATE_STARTED,
		pimodashv1.RefreshState_REFRESH_STATE_COMPLETED,
	} {
		message, err := events.Recv()
		require.NoError(t, err)
		require.Equal(t, want, message.GetEvent().GetState())
		require.Equal(t, refreshed.GetRefreshId(), message.GetEvent().GetRefreshId())
		require.NotNil(t, message.GetEvent().GetTime())
	}

	screen := d.screen(t)
	require.Equal(t, image.Rect(0, 0, 800, 480), screen.Bounds())
	require.Equal(t, nominal(t, inky.ModelImpression73Spectra, inky.InkRed), screen.At(200, 150))
	require.Equal(t, nominal(t, inky.ModelImpression73Spectra, inky.InkWhite), screen.At(10, 10))
	black := 0
	blackIndex := uint8(screen.Palette.Index(nominal(t, inky.ModelImpression73Spectra, inky.InkBlack)))
	for _, index := range screen.Pix {
		if index == blackIndex {
			black++
		}
	}
	require.Greater(t, black, 500)

	state, err := display.GetDisplayState(ctx, &pimodashv1.GetDisplayStateRequest{})
	require.NoError(t, err)
	require.Equal(t, refreshed.GetRefreshId(), state.GetState().GetLastRefreshId())
	require.False(t, state.GetState().GetRefreshing())
	require.False(t, state.GetState().GetRefreshPending())
	require.Equal(t, uint32(800), state.GetState().GetCanvasWidth())
	require.Equal(t, pimodashv1.Ink_INK_WHITE, state.GetState().GetBorder())

	preview, err := display.GetPreview(ctx, &pimodashv1.GetPreviewRequest{})
	require.NoError(t, err)
	require.Equal(t, uint32(800), preview.GetWidth())
	require.Equal(t, uint32(480), preview.GetHeight())
	decoded, err := png.Decode(bytes.NewReader(preview.GetPng()))
	require.NoError(t, err)
	require.Equal(t, nominal(t, inky.ModelImpression73Spectra, inky.InkRed), color.RGBAModel.Convert(decoded.At(200, 150)))

	partial, err := display.Refresh(ctx, &pimodashv1.RefreshRequest{
		Region: &pimodashv1.Rect{X: 96, Y: 96, Width: 208, Height: 108},
		Speed:  pimodashv1.Speed_SPEED_FAST,
		Wait:   true,
	})
	require.NoError(t, err)
	require.Equal(t, pimodashv1.RefreshState_REFRESH_STATE_COMPLETED, partial.GetState())
	require.Greater(t, partial.GetRefreshId(), refreshed.GetRefreshId())
}

func TestRotatedCanvasIsTurnedBackForThePanel(t *testing.T) {
	d := start(t, testConfig(t))
	ctx := authorized(t)
	display := pimodashv1.NewDisplayServiceClient(d.conn)

	canvas, err := display.SetOrientation(ctx, &pimodashv1.SetOrientationRequest{Rotation: pimodashv1.Rotation_ROTATION_90})
	require.NoError(t, err)
	require.Equal(t, uint32(480), canvas.GetCanvasWidth())
	require.Equal(t, uint32(800), canvas.GetCanvasHeight())

	_, err = display.Draw(ctx, &pimodashv1.DrawRequest{Ops: []*pimodashv1.DrawOp{
		{Op: &pimodashv1.DrawOp_Rect{Rect: &pimodashv1.DrawRect{
			Bounds: &pimodashv1.Rect{X: 0, Y: 0, Width: 40, Height: 20},
			Fill:   inkPaint(pimodashv1.Ink_INK_BLUE),
		}}},
	}})
	require.NoError(t, err)
	_, err = display.SetBorder(ctx, &pimodashv1.SetBorderRequest{Ink: pimodashv1.Ink_INK_BLACK})
	require.NoError(t, err)
	_, err = display.Refresh(ctx, &pimodashv1.RefreshRequest{Wait: true})
	require.NoError(t, err)

	screen := d.screen(t)
	require.Equal(t, image.Rect(0, 0, 800, 480), screen.Bounds())
	blue := nominal(t, inky.ModelImpression73Spectra, inky.InkBlue)
	white := nominal(t, inky.ModelImpression73Spectra, inky.InkWhite)
	require.Equal(t, blue, screen.At(10, 479-20))
	require.Equal(t, blue, screen.At(19, 479))
	require.Equal(t, white, screen.At(21, 479))
	require.Equal(t, white, screen.At(10, 479-41))
	require.Equal(t, white, screen.At(10, 10))

	preview, err := display.GetPreview(ctx, &pimodashv1.GetPreviewRequest{})
	require.NoError(t, err)
	require.Equal(t, uint32(480), preview.GetWidth())
	require.Equal(t, uint32(800), preview.GetHeight())
}

func TestAssetsAreStoredShownAndDeleted(t *testing.T) {
	d := start(t, testConfig(t))
	ctx := authorized(t)
	assets := pimodashv1.NewAssetServiceClient(d.conn)
	display := pimodashv1.NewDisplayServiceClient(d.conn)

	blue := nominal(t, inky.ModelImpression73Spectra, inky.InkBlue)
	data := solidPNG(t, image.Pt(40, 24), blue)
	upload, err := assets.UploadAsset(ctx)
	require.NoError(t, err)
	require.NoError(t, upload.Send(&pimodashv1.UploadAssetRequest{
		Part: &pimodashv1.UploadAssetRequest_Header{Header: &pimodashv1.UploadAssetHeader{Id: "sky.png"}},
	}))
	half := len(data) / 2
	require.NoError(t, upload.Send(&pimodashv1.UploadAssetRequest{Part: &pimodashv1.UploadAssetRequest_Chunk{Chunk: data[:half]}}))
	require.NoError(t, upload.Send(&pimodashv1.UploadAssetRequest{Part: &pimodashv1.UploadAssetRequest_Chunk{Chunk: data[half:]}}))
	stored, err := upload.CloseAndRecv()
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	require.Equal(t, "sky.png", stored.GetAsset().GetId())
	require.Equal(t, pimodashv1.AssetKind_ASSET_KIND_IMAGE, stored.GetAsset().GetKind())
	require.Equal(t, "image/png", stored.GetAsset().GetMediaType())
	require.Equal(t, uint64(len(data)), stored.GetAsset().GetSizeBytes())
	require.Equal(t, hex.EncodeToString(sum[:]), stored.GetAsset().GetSha256())

	rejected, err := assets.UploadAsset(ctx)
	require.NoError(t, err)
	require.NoError(t, rejected.Send(&pimodashv1.UploadAssetRequest{
		Part: &pimodashv1.UploadAssetRequest_Header{Header: &pimodashv1.UploadAssetHeader{Id: "notes.txt"}},
	}))
	require.NoError(t, rejected.Send(&pimodashv1.UploadAssetRequest{Part: &pimodashv1.UploadAssetRequest_Chunk{Chunk: []byte("plain text")}}))
	_, err = rejected.CloseAndRecv()
	requireCode(t, codes.InvalidArgument, err)

	listed, err := assets.ListAssets(ctx, &pimodashv1.ListAssetsRequest{})
	require.NoError(t, err)
	require.Len(t, listed.GetAssets(), 1)
	fonts, err := assets.ListAssets(ctx, &pimodashv1.ListAssetsRequest{Kind: pimodashv1.AssetKind_ASSET_KIND_FONT})
	require.NoError(t, err)
	require.Empty(t, fonts.GetAssets())

	shown, err := display.ShowImage(ctx, &pimodashv1.ShowImageRequest{
		Source: &pimodashv1.ShowImageRequest_AssetId{AssetId: "sky.png"},
		Fit:    pimodashv1.Fit_FIT_COVER,
		Wait:   true,
	})
	require.NoError(t, err)
	require.Equal(t, pimodashv1.RefreshState_REFRESH_STATE_COMPLETED, shown.GetState())
	screen := d.screen(t)
	for _, at := range []image.Point{{0, 0}, {400, 240}, {799, 479}} {
		require.Equal(t, blue, screen.At(at.X, at.Y), at.String())
	}

	inline, err := display.ShowImage(ctx, &pimodashv1.ShowImageRequest{
		Source:     &pimodashv1.ShowImageRequest_Data{Data: solidPNG(t, image.Pt(10, 10), nominal(t, inky.ModelImpression73Spectra, inky.InkRed))},
		Fit:        pimodashv1.Fit_FIT_NONE,
		Background: inkPaint(pimodashv1.Ink_INK_YELLOW),
		Wait:       true,
	})
	require.NoError(t, err)
	require.Equal(t, pimodashv1.RefreshState_REFRESH_STATE_COMPLETED, inline.GetState())
	screen = d.screen(t)
	require.Equal(t, nominal(t, inky.ModelImpression73Spectra, inky.InkRed), screen.At(400, 240))
	require.Equal(t, nominal(t, inky.ModelImpression73Spectra, inky.InkYellow), screen.At(20, 20))

	_, err = assets.DeleteAsset(ctx, &pimodashv1.DeleteAssetRequest{Id: "sky.png"})
	require.NoError(t, err)
	_, err = assets.DeleteAsset(ctx, &pimodashv1.DeleteAssetRequest{Id: "sky.png"})
	requireCode(t, codes.NotFound, err)
	_, err = display.ShowImage(ctx, &pimodashv1.ShowImageRequest{
		Source: &pimodashv1.ShowImageRequest_AssetId{AssetId: "sky.png"},
		Wait:   true,
	})
	requireCode(t, codes.NotFound, err)
}

func TestAssetsSurviveARestart(t *testing.T) {
	cfg := testConfig(t)
	first := start(t, cfg)
	ctx := authorized(t)

	upload, err := pimodashv1.NewAssetServiceClient(first.conn).UploadAsset(ctx)
	require.NoError(t, err)
	require.NoError(t, upload.Send(&pimodashv1.UploadAssetRequest{
		Part: &pimodashv1.UploadAssetRequest_Header{Header: &pimodashv1.UploadAssetHeader{Id: "dot"}},
	}))
	require.NoError(t, upload.Send(&pimodashv1.UploadAssetRequest{
		Part: &pimodashv1.UploadAssetRequest_Chunk{Chunk: solidPNG(t, image.Pt(2, 2), color.RGBA{A: 0xFF})},
	}))
	_, err = upload.CloseAndRecv()
	require.NoError(t, err)
	require.NoError(t, first.stop())

	second := start(t, cfg)
	listed, err := pimodashv1.NewAssetServiceClient(second.conn).ListAssets(ctx, &pimodashv1.ListAssetsRequest{})
	require.NoError(t, err)
	require.Len(t, listed.GetAssets(), 1)
	require.Equal(t, "dot", listed.GetAssets()[0].GetId())
	require.Equal(t, pimodashv1.AssetKind_ASSET_KIND_IMAGE, listed.GetAssets()[0].GetKind())
}

func TestInvalidRequestsAreRejectedWithTheirReason(t *testing.T) {
	cfg := testConfig(t)
	cfg.Display.Model = inky.ModelImpression57
	d := start(t, cfg)
	ctx := authorized(t)
	display := pimodashv1.NewDisplayServiceClient(d.conn)
	peripherals := pimodashv1.NewPeripheralServiceClient(d.conn)

	_, err := display.Draw(ctx, &pimodashv1.DrawRequest{})
	requireCode(t, codes.InvalidArgument, err)

	_, err = display.Refresh(ctx, &pimodashv1.RefreshRequest{Region: &pimodashv1.Rect{Width: 10, Height: 10}, Wait: true})
	requireCode(t, codes.FailedPrecondition, err)

	_, err = display.Refresh(ctx, &pimodashv1.RefreshRequest{Speed: pimodashv1.Speed_SPEED_FAST, Wait: true})
	requireCode(t, codes.FailedPrecondition, err)

	_, err = display.ShowImage(ctx, &pimodashv1.ShowImageRequest{
		Source: &pimodashv1.ShowImageRequest_Data{Data: []byte("not an image")},
		Wait:   true,
	})
	requireCode(t, codes.InvalidArgument, err)

	_, err = peripherals.SetLed(ctx, &pimodashv1.SetLedRequest{On: true})
	requireCode(t, codes.FailedPrecondition, err)

	_, err = display.Clear(ctx, &pimodashv1.ClearRequest{Paint: inkPaint(pimodashv1.Ink_INK_ORANGE)})
	require.NoError(t, err)
}

func TestLedAndButtonsOnTheMockBoard(t *testing.T) {
	d := start(t, testConfig(t))
	ctx := authorized(t)
	peripherals := pimodashv1.NewPeripheralServiceClient(d.conn)

	_, err := peripherals.SetLed(ctx, &pimodashv1.SetLedRequest{On: true})
	require.NoError(t, err)
	_, err = peripherals.BlinkLed(ctx, &pimodashv1.BlinkLedRequest{
		OnTime:  durationpb.New(10 * time.Millisecond),
		OffTime: durationpb.New(10 * time.Millisecond),
		Count:   2,
	})
	require.NoError(t, err)
	_, err = peripherals.SetLed(ctx, &pimodashv1.SetLedRequest{})
	require.NoError(t, err)

	_, err = pimodashv1.NewDisplayServiceClient(d.conn).Clear(ctx, &pimodashv1.ClearRequest{Paint: inkPaint(pimodashv1.Ink_INK_ORANGE)})
	requireCode(t, codes.FailedPrecondition, err)

	buttons, err := peripherals.WatchButtons(ctx, &pimodashv1.WatchButtonsRequest{})
	require.NoError(t, err)
	_, err = buttons.Header()
	require.NoError(t, err)

	require.NoError(t, d.stop())
	_, err = buttons.Recv()
	requireCode(t, codes.Unavailable, err)
}

func TestShutdownEndsOpenStreamsAndStopsListening(t *testing.T) {
	d := start(t, testConfig(t))
	ctx := authorized(t)

	events, err := pimodashv1.NewDisplayServiceClient(d.conn).WatchDisplay(ctx, &pimodashv1.WatchDisplayRequest{})
	require.NoError(t, err)
	_, err = events.Header()
	require.NoError(t, err)

	require.NoError(t, d.stop())

	_, err = events.Recv()
	requireCode(t, codes.Unavailable, err)
	_, err = pimodashv1.NewDeviceServiceClient(d.conn).GetDeviceInfo(ctx, &pimodashv1.GetDeviceInfoRequest{})
	requireCode(t, codes.Unavailable, err)
}

func shortSocketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "pd")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(dir)) })
	return filepath.Join(dir, "api.sock")
}

func TestServesOnAUnixSocketAndReplacesAStaleOne(t *testing.T) {
	path := shortSocketPath(t)
	stale, err := net.Listen("unix", path)
	require.NoError(t, err)
	stale.(*net.UnixListener).SetUnlinkOnClose(false)
	require.NoError(t, stale.Close())
	require.FileExists(t, path)

	cfg := testConfig(t)
	cfg.Server.Listen = "unix://" + path
	require.NoError(t, cfg.Validate())
	d := start(t, cfg)

	_, err = pimodashv1.NewDeviceServiceClient(d.conn).GetDeviceInfo(authorized(t), &pimodashv1.GetDeviceInfoRequest{})
	require.NoError(t, err)
}

func TestNewRefusesASocketPathHeldByAnotherFile(t *testing.T) {
	path := shortSocketPath(t)
	require.NoError(t, os.WriteFile(path, []byte("keep me"), 0o600))

	cfg := testConfig(t)
	cfg.Server.Listen = "unix://" + path
	_, err := New(cfg, testBuild, quietLogger())
	require.ErrorContains(t, err, "is not a socket")

	kept, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "keep me", string(kept))
}

func TestNewRefusesASocketThatIsBeingServed(t *testing.T) {
	path := shortSocketPath(t)
	other, err := net.Listen("unix", path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, other.Close()) })

	cfg := testConfig(t)
	cfg.Server.Listen = "unix://" + path
	_, err = New(cfg, testBuild, quietLogger())
	require.ErrorContains(t, err, "is in use by another process")
	require.FileExists(t, path)
}

func TestNewReportsStartUpFailures(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer taken.Close()

	cases := map[string]struct {
		mutate func(*config.Config)
		want   string
	}{
		"address in use": {
			mutate: func(c *config.Config) { c.Server.Listen = taken.Addr().String() },
			want:   "listen on",
		},
		"missing token file": {
			mutate: func(c *config.Config) {
				c.Server.Auth = config.Auth{Mode: config.AuthToken, TokenFile: filepath.Join(t.TempDir(), "absent")}
			},
			want: "absent",
		},
		"unknown model": {
			mutate: func(c *config.Config) { c.Display.Model = "impression-9.9" },
			want:   "impression-9.9",
		},
		"foreign file in the asset directory": {
			mutate: func(c *config.Config) {
				require.NoError(t, os.MkdirAll(c.Assets.Dir, 0o750))
				require.NoError(t, os.WriteFile(filepath.Join(c.Assets.Dir, "notes"), []byte("plain text"), 0o600))
			},
			want: "notes",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := testConfig(t)
			tc.mutate(&cfg)
			_, err := New(cfg, testBuild, quietLogger())
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestRunWithACancelledContextStopsCleanly(t *testing.T) {
	for range 20 {
		application, err := New(testConfig(t), testBuild, quietLogger())
		require.NoError(t, err)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		require.NoError(t, application.Run(ctx))
	}
}
