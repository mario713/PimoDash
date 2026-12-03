package server_test

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
)

const (
	undefinedEnum = 99
	maxIDLength   = 64
)

func black() *pimodashv1.Paint {
	return inkPaint(pimodashv1.Ink_INK_BLACK)
}

func validText() *pimodashv1.DrawText {
	return &pimodashv1.DrawText{Text: "x", Position: pbPoint(0, 0), Size: 12, Paint: black()}
}

func text(change func(*pimodashv1.DrawText)) *pimodashv1.DrawOp {
	t := validText()
	change(t)
	return textOp(t)
}

func manyPoints(count int) []*pimodashv1.Point {
	points := make([]*pimodashv1.Point, count)
	for i := range points {
		points[i] = pbPoint(int32(i%100), int32(i%7))
	}
	return points
}

func manyOps(count int) []*pimodashv1.DrawOp {
	ops := make([]*pimodashv1.DrawOp, count)
	for i := range ops {
		ops[i] = rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 1, 1), Fill: black()})
	}
	return ops
}

func invalidDrawOps() map[string]*pimodashv1.DrawOp {
	triangle := manyPoints(3)
	nan := float32(math.NaN())
	infinity := float32(math.Inf(1))
	return map[string]*pimodashv1.DrawOp{
		"op without kind":               {},
		"rect without bounds":           rectOp(&pimodashv1.DrawRect{Fill: black()}),
		"rect with zero width":          rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 0, 5), Fill: black()}),
		"rect with zero height":         rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 5, 0), Fill: black()}),
		"rect too wide":                 rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 32768, 5), Fill: black()}),
		"rect x out of range":           rectOp(&pimodashv1.DrawRect{Bounds: pbRect(32768, 0, 5, 5), Fill: black()}),
		"rect y out of range":           rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, -32769, 5, 5), Fill: black()}),
		"rect without fill or stroke":   rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 5, 5)}),
		"rect negative corner radius":   rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 5, 5), Fill: black(), CornerRadius: -1}),
		"rect nan corner radius":        rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 5, 5), Fill: black(), CornerRadius: nan}),
		"rect fill without kind":        rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 5, 5), Fill: &pimodashv1.Paint{}}),
		"rect fill rgb above 255":       rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 5, 5), Fill: rgbPaint(0, 256, 0)}),
		"rect fill ink unspecified":     rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 5, 5), Fill: inkPaint(pimodashv1.Ink_INK_UNSPECIFIED)}),
		"rect fill ink undefined":       rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 5, 5), Fill: inkPaint(undefinedEnum)}),
		"rect stroke without paint":     rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 5, 5), Stroke: pbStroke(nil, 1)}),
		"rect stroke with zero width":   rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 5, 5), Stroke: pbStroke(black(), 0)}),
		"rect stroke too wide":          rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 5, 5), Stroke: pbStroke(black(), 1025)}),
		"rect stroke infinite width":    rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 5, 5), Stroke: pbStroke(black(), infinity)}),
		"ellipse without bounds":        ellipseOp(&pimodashv1.DrawEllipse{Fill: black()}),
		"ellipse without fill, stroke":  ellipseOp(&pimodashv1.DrawEllipse{Bounds: pbRect(0, 0, 5, 5)}),
		"ellipse with zero size":        ellipseOp(&pimodashv1.DrawEllipse{Bounds: pbRect(0, 0, 0, 0), Fill: black()}),
		"line with one point":           lineOp(&pimodashv1.DrawLine{Points: manyPoints(1), Stroke: pbStroke(black(), 1)}),
		"line with too many points":     lineOp(&pimodashv1.DrawLine{Points: manyPoints(4097), Stroke: pbStroke(black(), 1)}),
		"line without stroke":           lineOp(&pimodashv1.DrawLine{Points: manyPoints(2)}),
		"line point out of range":       lineOp(&pimodashv1.DrawLine{Points: []*pimodashv1.Point{pbPoint(0, 0), pbPoint(40000, 0)}, Stroke: pbStroke(black(), 1)}),
		"polygon with two points":       polygonOp(&pimodashv1.DrawPolygon{Points: manyPoints(2), Fill: black()}),
		"polygon with too many points":  polygonOp(&pimodashv1.DrawPolygon{Points: manyPoints(4097), Fill: black()}),
		"polygon without fill, stroke":  polygonOp(&pimodashv1.DrawPolygon{Points: triangle}),
		"text empty":                    text(func(t *pimodashv1.DrawText) { t.Text = "" }),
		"text too long":                 text(func(t *pimodashv1.DrawText) { t.Text = strings.Repeat("x", 16385) }),
		"text without position":         text(func(t *pimodashv1.DrawText) { t.Position = nil }),
		"text position out of range":    text(func(t *pimodashv1.DrawText) { t.Position = pbPoint(0, 32768) }),
		"text with zero size":           text(func(t *pimodashv1.DrawText) { t.Size = 0 }),
		"text too large":                text(func(t *pimodashv1.DrawText) { t.Size = 2049 }),
		"text with nan size":            text(func(t *pimodashv1.DrawText) { t.Size = nan }),
		"text without paint":            text(func(t *pimodashv1.DrawText) { t.Paint = nil }),
		"text undefined horizontal":     text(func(t *pimodashv1.DrawText) { t.HorizontalAlign = undefinedEnum }),
		"text undefined vertical":       text(func(t *pimodashv1.DrawText) { t.VerticalAlign = undefinedEnum }),
		"text negative max width":       text(func(t *pimodashv1.DrawText) { t.MaxWidth = -1 }),
		"text max width too large":      text(func(t *pimodashv1.DrawText) { t.MaxWidth = 32768 }),
		"text negative line spacing":    text(func(t *pimodashv1.DrawText) { t.LineSpacing = -0.5 }),
		"text line spacing too large":   text(func(t *pimodashv1.DrawText) { t.LineSpacing = 10.5 }),
		"text font without source":      text(func(t *pimodashv1.DrawText) { t.Font = &pimodashv1.Font{} }),
		"text font builtin unspecified": text(func(t *pimodashv1.DrawText) { t.Font = &pimodashv1.Font{Source: &pimodashv1.Font_Builtin{}} }),
		"text font builtin undefined": text(func(t *pimodashv1.DrawText) {
			t.Font = &pimodashv1.Font{Source: &pimodashv1.Font_Builtin{Builtin: undefinedEnum}}
		}),
		"text font asset id invalid": text(func(t *pimodashv1.DrawText) {
			t.Font = &pimodashv1.Font{Source: &pimodashv1.Font_AssetId{AssetId: "Inter Bold.ttf"}}
		}),
		"text font asset id empty": text(func(t *pimodashv1.DrawText) {
			t.Font = &pimodashv1.Font{Source: &pimodashv1.Font_AssetId{}}
		}),
		"image without source":       imageOp(&pimodashv1.DrawImage{}),
		"image asset id invalid":     imageOp(&pimodashv1.DrawImage{Source: &pimodashv1.DrawImage_AssetId{AssetId: "../photo.png"}}),
		"image asset id empty":       imageOp(&pimodashv1.DrawImage{Source: &pimodashv1.DrawImage_AssetId{}}),
		"image data empty":           imageOp(&pimodashv1.DrawImage{Source: &pimodashv1.DrawImage_Data{}}),
		"image dest with zero width": imageOp(&pimodashv1.DrawImage{Source: &pimodashv1.DrawImage_AssetId{AssetId: "a"}, Dest: pbRect(0, 0, 0, 5)}),
		"image fit undefined":        imageOp(&pimodashv1.DrawImage{Source: &pimodashv1.DrawImage_AssetId{AssetId: "a"}, Fit: undefinedEnum}),
	}
}

func TestInvalidRequestsAreRejectedBeforeReachingTheDevice(t *testing.T) {
	f := newFixture()
	conn := f.connect(t)
	displayClient := pimodashv1.NewDisplayServiceClient(conn)
	assetClient := pimodashv1.NewAssetServiceClient(conn)
	peripheral := pimodashv1.NewPeripheralServiceClient(conn)
	photo := &pimodashv1.ShowImageRequest_AssetId{AssetId: "photo.png"}
	blink := func(on, off *durationpb.Duration, count uint32) *pimodashv1.BlinkLedRequest {
		return &pimodashv1.BlinkLedRequest{OnTime: on, OffTime: off, Count: count}
	}
	second := durationpb.New(time.Second)

	clearCanvas := func(request *pimodashv1.ClearRequest) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := displayClient.Clear(ctx, request)
			return err
		}
	}
	draw := func(request *pimodashv1.DrawRequest) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := displayClient.Draw(ctx, request)
			return err
		}
	}
	refresh := func(request *pimodashv1.RefreshRequest) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := displayClient.Refresh(ctx, request)
			return err
		}
	}
	showImage := func(request *pimodashv1.ShowImageRequest) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := displayClient.ShowImage(ctx, request)
			return err
		}
	}
	setOrientation := func(request *pimodashv1.SetOrientationRequest) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := displayClient.SetOrientation(ctx, request)
			return err
		}
	}
	setBorder := func(request *pimodashv1.SetBorderRequest) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := displayClient.SetBorder(ctx, request)
			return err
		}
	}
	getPreview := func(request *pimodashv1.GetPreviewRequest) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := displayClient.GetPreview(ctx, request)
			return err
		}
	}
	listAssets := func(request *pimodashv1.ListAssetsRequest) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := assetClient.ListAssets(ctx, request)
			return err
		}
	}
	deleteAsset := func(id string) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := assetClient.DeleteAsset(ctx, &pimodashv1.DeleteAssetRequest{Id: id})
			return err
		}
	}
	blinkLed := func(request *pimodashv1.BlinkLedRequest) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := peripheral.BlinkLed(ctx, request)
			return err
		}
	}

	calls := map[string]func(context.Context) error{
		"clear paint without kind":  clearCanvas(&pimodashv1.ClearRequest{Paint: &pimodashv1.Paint{}}),
		"clear rgb red above 255":   clearCanvas(&pimodashv1.ClearRequest{Paint: rgbPaint(256, 0, 0)}),
		"clear rgb blue above 255":  clearCanvas(&pimodashv1.ClearRequest{Paint: rgbPaint(0, 0, 1000)}),
		"clear ink unspecified":     clearCanvas(&pimodashv1.ClearRequest{Paint: inkPaint(pimodashv1.Ink_INK_UNSPECIFIED)}),
		"clear ink undefined":       clearCanvas(&pimodashv1.ClearRequest{Paint: inkPaint(undefinedEnum)}),
		"draw without ops":          draw(&pimodashv1.DrawRequest{}),
		"draw with too many ops":    draw(&pimodashv1.DrawRequest{Ops: manyOps(1025)}),
		"refresh speed undefined":   refresh(&pimodashv1.RefreshRequest{Speed: undefinedEnum}),
		"refresh region zero size":  refresh(&pimodashv1.RefreshRequest{Region: pbRect(0, 0, 0, 0)}),
		"refresh region too tall":   refresh(&pimodashv1.RefreshRequest{Region: pbRect(0, 0, 1, 32768)}),
		"refresh saturation high":   refresh(&pimodashv1.RefreshRequest{Render: &pimodashv1.RenderOptions{Saturation: proto.Float32(1.5)}}),
		"refresh saturation low":    refresh(&pimodashv1.RefreshRequest{Render: &pimodashv1.RenderOptions{Saturation: proto.Float32(-0.1)}}),
		"refresh dither undefined":  refresh(&pimodashv1.RefreshRequest{Render: &pimodashv1.RenderOptions{Dither: undefinedEnum}}),
		"show image without source": showImage(&pimodashv1.ShowImageRequest{}),
		"show image asset id bad":   showImage(&pimodashv1.ShowImageRequest{Source: &pimodashv1.ShowImageRequest_AssetId{AssetId: "Photo.PNG"}}),
		"show image data empty":     showImage(&pimodashv1.ShowImageRequest{Source: &pimodashv1.ShowImageRequest_Data{}}),
		"show image fit undefined":  showImage(&pimodashv1.ShowImageRequest{Source: photo, Fit: undefinedEnum}),
		"show image speed bad":      showImage(&pimodashv1.ShowImageRequest{Source: photo, Speed: undefinedEnum}),
		"show image background bad": showImage(&pimodashv1.ShowImageRequest{Source: photo, Background: rgbPaint(0, 300, 0)}),
		"show image saturation nan": showImage(&pimodashv1.ShowImageRequest{Source: photo, Render: &pimodashv1.RenderOptions{Saturation: proto.Float32(float32(math.NaN()))}}),
		"orientation unspecified":   setOrientation(&pimodashv1.SetOrientationRequest{FlipHorizontal: true}),
		"orientation undefined":     setOrientation(&pimodashv1.SetOrientationRequest{Rotation: undefinedEnum}),
		"border unspecified":        setBorder(&pimodashv1.SetBorderRequest{}),
		"border undefined":          setBorder(&pimodashv1.SetBorderRequest{Ink: undefinedEnum}),
		"preview saturation high":   getPreview(&pimodashv1.GetPreviewRequest{Render: &pimodashv1.RenderOptions{Saturation: proto.Float32(2)}}),
		"preview dither undefined":  getPreview(&pimodashv1.GetPreviewRequest{Render: &pimodashv1.RenderOptions{Dither: undefinedEnum}}),
		"list kind undefined":       listAssets(&pimodashv1.ListAssetsRequest{Kind: undefinedEnum}),
		"delete id empty":           deleteAsset(""),
		"delete id uppercase":       deleteAsset("Photo.png"),
		"delete id with slash":      deleteAsset("dir/photo.png"),
		"delete id traversal":       deleteAsset(".."),
		"delete id leading dot":     deleteAsset(".hidden"),
		"delete id with space":      deleteAsset("my photo.png"),
		"delete id with newline":    deleteAsset("photo.png\n"),
		"delete id too long":        deleteAsset(strings.Repeat("a", maxIDLength+1)),
		"delete id not ascii":       deleteAsset("фото.png"),
		"blink without on time":     blinkLed(blink(nil, second, 1)),
		"blink without off time":    blinkLed(blink(second, nil, 1)),
		"blink on time too short":   blinkLed(blink(durationpb.New(9*time.Millisecond), second, 1)),
		"blink off time too short":  blinkLed(blink(second, durationpb.New(0), 1)),
		"blink on time negative":    blinkLed(blink(durationpb.New(-time.Second), second, 1)),
		"blink on time too long":    blinkLed(blink(durationpb.New(time.Hour+time.Nanosecond), second, 1)),
		"blink off time too long":   blinkLed(blink(second, durationpb.New(2*time.Hour), 1)),
		"blink count too large":     blinkLed(blink(second, second, 100001)),
	}
	for name, op := range invalidDrawOps() {
		calls["draw "+name] = draw(&pimodashv1.DrawRequest{Ops: []*pimodashv1.DrawOp{op}})
		calls["draw valid op then "+name] = draw(&pimodashv1.DrawRequest{Ops: append(manyOps(1), op)})
	}

	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			requireCode(t, codes.InvalidArgument, call(testContext(t)))
		})
	}
	require.Empty(t, f.display.takeCalls())
	require.Empty(t, f.assets.takeCalls())
	require.Empty(t, f.peripherals.takeCalls())
}

func TestBoundaryValuesAreAccepted(t *testing.T) {
	f := newFixture()
	conn := f.connect(t)
	displayClient := pimodashv1.NewDisplayServiceClient(conn)

	_, err := displayClient.Draw(testContext(t), &pimodashv1.DrawRequest{Ops: manyOps(1024)})
	require.NoError(t, err)

	_, err = displayClient.Draw(testContext(t), &pimodashv1.DrawRequest{Ops: []*pimodashv1.DrawOp{
		rectOp(&pimodashv1.DrawRect{
			Bounds:       pbRect(32767, -32768, 32767, 32767),
			Fill:         rgbPaint(255, 255, 255),
			Stroke:       pbStroke(black(), 1024),
			CornerRadius: 16384,
		}),
		lineOp(&pimodashv1.DrawLine{Points: manyPoints(4096), Stroke: pbStroke(black(), 0.001)}),
		polygonOp(&pimodashv1.DrawPolygon{Points: manyPoints(4096), Stroke: pbStroke(black(), 1)}),
		text(func(t *pimodashv1.DrawText) {
			t.Text = strings.Repeat("x", 16384)
			t.Size = 2048
			t.MaxWidth = 32767
			t.LineSpacing = 10
			t.Font = &pimodashv1.Font{Source: &pimodashv1.Font_AssetId{AssetId: strings.Repeat("f", maxIDLength)}}
		}),
	}})
	require.NoError(t, err)

	_, err = displayClient.Refresh(testContext(t), &pimodashv1.RefreshRequest{
		Region: pbRect(-32768, 32767, 1, 1),
		Render: &pimodashv1.RenderOptions{Saturation: proto.Float32(1)},
	})
	require.NoError(t, err)

	require.Len(t, f.display.takeCalls(), 3)
}
