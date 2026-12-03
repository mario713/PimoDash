package server_test

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
	"github.com/mario713/pimodash/internal/display"
	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/render"
)

var (
	whiteInk = render.Paint{Ink: inky.InkWhite}
	blackInk = render.Paint{Ink: inky.InkBlack}
)

func opaque(r, g, b uint8) render.Paint {
	return render.Paint{RGB: color.RGBA{R: r, G: g, B: b, A: 255}}
}

func ptr[T any](v T) *T {
	return &v
}

var protoInks = map[pimodashv1.Ink]inky.Ink{
	pimodashv1.Ink_INK_BLACK:  inky.InkBlack,
	pimodashv1.Ink_INK_WHITE:  inky.InkWhite,
	pimodashv1.Ink_INK_YELLOW: inky.InkYellow,
	pimodashv1.Ink_INK_RED:    inky.InkRed,
	pimodashv1.Ink_INK_BLUE:   inky.InkBlue,
	pimodashv1.Ink_INK_GREEN:  inky.InkGreen,
	pimodashv1.Ink_INK_ORANGE: inky.InkOrange,
}

var protoRotations = map[pimodashv1.Rotation]int{
	pimodashv1.Rotation_ROTATION_0:   0,
	pimodashv1.Rotation_ROTATION_90:  90,
	pimodashv1.Rotation_ROTATION_180: 180,
	pimodashv1.Rotation_ROTATION_270: 270,
}

var protoRefreshStates = map[display.RefreshState]pimodashv1.RefreshState{
	display.StateQueued:     pimodashv1.RefreshState_REFRESH_STATE_QUEUED,
	display.StateStarted:    pimodashv1.RefreshState_REFRESH_STATE_STARTED,
	display.StateCompleted:  pimodashv1.RefreshState_REFRESH_STATE_COMPLETED,
	display.StateFailed:     pimodashv1.RefreshState_REFRESH_STATE_FAILED,
	display.StateSuperseded: pimodashv1.RefreshState_REFRESH_STATE_SUPERSEDED,
}

var protoFits = map[pimodashv1.Fit]imaging.Fit{
	pimodashv1.Fit_FIT_UNSPECIFIED: imaging.FitContain,
	pimodashv1.Fit_FIT_CONTAIN:     imaging.FitContain,
	pimodashv1.Fit_FIT_COVER:       imaging.FitCover,
	pimodashv1.Fit_FIT_STRETCH:     imaging.FitStretch,
	pimodashv1.Fit_FIT_NONE:        imaging.FitNone,
}

var protoSpeeds = map[pimodashv1.Speed]inky.Speed{
	pimodashv1.Speed_SPEED_UNSPECIFIED: inky.SpeedNormal,
	pimodashv1.Speed_SPEED_NORMAL:      inky.SpeedNormal,
	pimodashv1.Speed_SPEED_MEDIUM:      inky.SpeedMedium,
	pimodashv1.Speed_SPEED_FAST:        inky.SpeedFast,
}

var protoDithers = map[pimodashv1.Dither]imaging.Dither{
	pimodashv1.Dither_DITHER_UNSPECIFIED:     0,
	pimodashv1.Dither_DITHER_FLOYD_STEINBERG: imaging.DitherFloydSteinberg,
	pimodashv1.Dither_DITHER_ATKINSON:        imaging.DitherAtkinson,
	pimodashv1.Dither_DITHER_BAYER:           imaging.DitherBayer,
	pimodashv1.Dither_DITHER_NONE:            imaging.DitherNone,
}

func TestGetDisplayState(t *testing.T) {
	refreshed := time.Date(2026, 12, 8, 9, 30, 15, 123456789, time.UTC)
	f := newFixture()
	client := pimodashv1.NewDisplayServiceClient(f.connect(t))

	for wantRotation, degrees := range protoRotations {
		f.display.set(func(d *fakeDisplay) {
			d.state = display.State{
				Orientation:     imaging.Orientation{Rotation: degrees, FlipHorizontal: true},
				CanvasSize:      image.Pt(480, 800),
				Border:          inky.InkYellow,
				Refreshing:      true,
				LastRefreshID:   41,
				LastRefreshTime: refreshed,
			}
		})
		got, err := client.GetDisplayState(testContext(t), &pimodashv1.GetDisplayStateRequest{})
		require.NoError(t, err)
		requireProto(t, &pimodashv1.GetDisplayStateResponse{State: &pimodashv1.DisplayState{
			Rotation:        wantRotation,
			FlipHorizontal:  true,
			CanvasWidth:     480,
			CanvasHeight:    800,
			Border:          pimodashv1.Ink_INK_YELLOW,
			Refreshing:      true,
			LastRefreshId:   41,
			LastRefreshTime: timestamppb.New(refreshed),
		}}, got)
	}

	f.display.set(func(d *fakeDisplay) {
		d.state = display.State{
			Orientation:    imaging.Orientation{FlipVertical: true},
			CanvasSize:     image.Pt(800, 480),
			Border:         inky.InkWhite,
			RefreshPending: true,
		}
	})
	got, err := client.GetDisplayState(testContext(t), &pimodashv1.GetDisplayStateRequest{})
	require.NoError(t, err)
	requireProto(t, &pimodashv1.GetDisplayStateResponse{State: &pimodashv1.DisplayState{
		Rotation:       pimodashv1.Rotation_ROTATION_0,
		FlipVertical:   true,
		CanvasWidth:    800,
		CanvasHeight:   480,
		Border:         pimodashv1.Ink_INK_WHITE,
		RefreshPending: true,
	}}, got)
	require.Nil(t, got.GetState().GetLastRefreshTime())
}

func TestClear(t *testing.T) {
	f := newFixture()
	client := pimodashv1.NewDisplayServiceClient(f.connect(t))

	_, err := client.Clear(testContext(t), &pimodashv1.ClearRequest{})
	require.NoError(t, err)
	require.Equal(t, []any{clearCall{Paint: whiteInk}}, f.display.takeCalls())

	for protoInk, ink := range protoInks {
		_, err := client.Clear(testContext(t), &pimodashv1.ClearRequest{Paint: inkPaint(protoInk)})
		require.NoError(t, err)
		require.Equal(t, []any{clearCall{Paint: render.Paint{Ink: ink}}}, f.display.takeCalls())
	}

	_, err = client.Clear(testContext(t), &pimodashv1.ClearRequest{Paint: rgbPaint(255, 128, 0)})
	require.NoError(t, err)
	_, err = client.Clear(testContext(t), &pimodashv1.ClearRequest{Paint: rgbPaint(0, 0, 0)})
	require.NoError(t, err)
	require.Equal(t, []any{clearCall{Paint: opaque(255, 128, 0)}, clearCall{Paint: opaque(0, 0, 0)}}, f.display.takeCalls())
}

func TestDrawTranslatesEveryOpInOrder(t *testing.T) {
	f := newFixture()
	client := pimodashv1.NewDisplayServiceClient(f.connect(t))

	_, err := client.Draw(testContext(t), &pimodashv1.DrawRequest{
		Antialias: true,
		Ops: []*pimodashv1.DrawOp{
			rectOp(&pimodashv1.DrawRect{
				Bounds:       pbRect(10, -20, 300, 200),
				Fill:         inkPaint(pimodashv1.Ink_INK_RED),
				Stroke:       pbStroke(rgbPaint(1, 2, 3), 2.5),
				CornerRadius: 8,
			}),
			ellipseOp(&pimodashv1.DrawEllipse{
				Bounds: pbRect(-32768, -32768, 32767, 32767),
				Fill:   rgbPaint(255, 255, 255),
				Stroke: pbStroke(inkPaint(pimodashv1.Ink_INK_BLUE), 1024),
			}),
			lineOp(&pimodashv1.DrawLine{
				Points: []*pimodashv1.Point{pbPoint(0, 0), pbPoint(32767, -32768), pbPoint(5, 6)},
				Stroke: pbStroke(inkPaint(pimodashv1.Ink_INK_GREEN), 0.5),
			}),
			polygonOp(&pimodashv1.DrawPolygon{
				Points: []*pimodashv1.Point{pbPoint(1, 1), pbPoint(9, 1), pbPoint(5, 9)},
				Fill:   inkPaint(pimodashv1.Ink_INK_YELLOW),
				Stroke: pbStroke(inkPaint(pimodashv1.Ink_INK_BLACK), 3),
			}),
			textOp(&pimodashv1.DrawText{
				Text:            "Temperature\n21°C",
				Position:        pbPoint(400, 240),
				Font:            &pimodashv1.Font{Source: &pimodashv1.Font_AssetId{AssetId: "inter.ttf"}},
				Size:            36.5,
				Paint:           inkPaint(pimodashv1.Ink_INK_ORANGE),
				HorizontalAlign: pimodashv1.HorizontalAlign_HORIZONTAL_ALIGN_CENTER,
				VerticalAlign:   pimodashv1.VerticalAlign_VERTICAL_ALIGN_MIDDLE,
				MaxWidth:        640,
				LineSpacing:     1.25,
			}),
			imageOp(&pimodashv1.DrawImage{
				Source: &pimodashv1.DrawImage_AssetId{AssetId: "photo.png"},
				Dest:   pbRect(100, 50, 200, 100),
				Fit:    pimodashv1.Fit_FIT_COVER,
			}),
			imageOp(&pimodashv1.DrawImage{
				Source: &pimodashv1.DrawImage_Data{Data: []byte{0x89, 'P', 'N', 'G'}},
				Fit:    pimodashv1.Fit_FIT_NONE,
			}),
		},
	})
	require.NoError(t, err)

	require.Equal(t, []any{drawCall{
		Antialias: true,
		Ops: []render.Op{
			render.Rect{
				Bounds:       image.Rect(10, -20, 310, 180),
				Fill:         ptr(render.Paint{Ink: inky.InkRed}),
				Stroke:       &render.Stroke{Paint: opaque(1, 2, 3), Width: 2.5},
				CornerRadius: 8,
			},
			render.Ellipse{
				Bounds: image.Rect(-32768, -32768, -1, -1),
				Fill:   ptr(opaque(255, 255, 255)),
				Stroke: &render.Stroke{Paint: render.Paint{Ink: inky.InkBlue}, Width: 1024},
			},
			render.Line{
				Points: []image.Point{image.Pt(0, 0), image.Pt(32767, -32768), image.Pt(5, 6)},
				Stroke: render.Stroke{Paint: render.Paint{Ink: inky.InkGreen}, Width: 0.5},
			},
			render.Polygon{
				Points: []image.Point{image.Pt(1, 1), image.Pt(9, 1), image.Pt(5, 9)},
				Fill:   ptr(render.Paint{Ink: inky.InkYellow}),
				Stroke: &render.Stroke{Paint: blackInk, Width: 3},
			},
			render.Text{
				Text:        "Temperature\n21°C",
				Position:    image.Pt(400, 240),
				Font:        render.FontRef{AssetID: "inter.ttf"},
				Size:        36.5,
				Paint:       render.Paint{Ink: inky.InkOrange},
				HAlign:      render.HAlignCenter,
				VAlign:      render.VAlignMiddle,
				MaxWidth:    640,
				LineSpacing: 1.25,
			},
			render.Image{
				Source: render.ImageRef{AssetID: "photo.png"},
				Dest:   ptr(image.Rect(100, 50, 300, 150)),
				Fit:    imaging.FitCover,
			},
			render.Image{
				Source: render.ImageRef{Data: []byte{0x89, 'P', 'N', 'G'}},
				Fit:    imaging.FitNone,
			},
		},
	}}, f.display.takeCalls())
}

func TestDrawFillsDefaults(t *testing.T) {
	f := newFixture()
	client := pimodashv1.NewDisplayServiceClient(f.connect(t))

	_, err := client.Draw(testContext(t), &pimodashv1.DrawRequest{Ops: []*pimodashv1.DrawOp{
		rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 1, 1), Fill: inkPaint(pimodashv1.Ink_INK_BLACK)}),
		rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 1, 1), Stroke: pbStroke(inkPaint(pimodashv1.Ink_INK_BLACK), 1)}),
		ellipseOp(&pimodashv1.DrawEllipse{Bounds: pbRect(2, 3, 4, 5), Stroke: pbStroke(inkPaint(pimodashv1.Ink_INK_BLACK), 1)}),
		polygonOp(&pimodashv1.DrawPolygon{
			Points: []*pimodashv1.Point{pbPoint(0, 0), pbPoint(4, 0), pbPoint(2, 4)},
			Fill:   inkPaint(pimodashv1.Ink_INK_BLACK),
		}),
		textOp(&pimodashv1.DrawText{Text: "x", Position: pbPoint(0, 0), Size: 12, Paint: inkPaint(pimodashv1.Ink_INK_BLACK)}),
		imageOp(&pimodashv1.DrawImage{Source: &pimodashv1.DrawImage_AssetId{AssetId: "a"}}),
	}})
	require.NoError(t, err)

	require.Equal(t, []any{drawCall{Ops: []render.Op{
		render.Rect{Bounds: image.Rect(0, 0, 1, 1), Fill: &blackInk},
		render.Rect{Bounds: image.Rect(0, 0, 1, 1), Stroke: &render.Stroke{Paint: blackInk, Width: 1}},
		render.Ellipse{Bounds: image.Rect(2, 3, 6, 8), Stroke: &render.Stroke{Paint: blackInk, Width: 1}},
		render.Polygon{Points: []image.Point{image.Pt(0, 0), image.Pt(4, 0), image.Pt(2, 4)}, Fill: &blackInk},
		render.Text{
			Text:        "x",
			Font:        render.FontRef{Builtin: render.FontRegular},
			Size:        12,
			Paint:       blackInk,
			HAlign:      render.HAlignLeft,
			VAlign:      render.VAlignTop,
			LineSpacing: 1,
		},
		render.Image{Source: render.ImageRef{AssetID: "a"}, Fit: imaging.FitContain},
	}}}, f.display.takeCalls())
}

func TestDrawTextEnums(t *testing.T) {
	fonts := map[pimodashv1.BuiltinFont]render.BuiltinFont{
		pimodashv1.BuiltinFont_BUILTIN_FONT_REGULAR:     render.FontRegular,
		pimodashv1.BuiltinFont_BUILTIN_FONT_BOLD:        render.FontBold,
		pimodashv1.BuiltinFont_BUILTIN_FONT_ITALIC:      render.FontItalic,
		pimodashv1.BuiltinFont_BUILTIN_FONT_BOLD_ITALIC: render.FontBoldItalic,
		pimodashv1.BuiltinFont_BUILTIN_FONT_MONO:        render.FontMono,
		pimodashv1.BuiltinFont_BUILTIN_FONT_MONO_BOLD:   render.FontMonoBold,
	}
	horizontal := map[pimodashv1.HorizontalAlign]render.HAlign{
		pimodashv1.HorizontalAlign_HORIZONTAL_ALIGN_LEFT:   render.HAlignLeft,
		pimodashv1.HorizontalAlign_HORIZONTAL_ALIGN_CENTER: render.HAlignCenter,
		pimodashv1.HorizontalAlign_HORIZONTAL_ALIGN_RIGHT:  render.HAlignRight,
	}
	vertical := map[pimodashv1.VerticalAlign]render.VAlign{
		pimodashv1.VerticalAlign_VERTICAL_ALIGN_TOP:    render.VAlignTop,
		pimodashv1.VerticalAlign_VERTICAL_ALIGN_MIDDLE: render.VAlignMiddle,
		pimodashv1.VerticalAlign_VERTICAL_ALIGN_BOTTOM: render.VAlignBottom,
	}
	f := newFixture()
	client := pimodashv1.NewDisplayServiceClient(f.connect(t))
	drawn := func(text *pimodashv1.DrawText) render.Text {
		text.Text, text.Position, text.Size, text.Paint = "x", pbPoint(0, 0), 12, inkPaint(pimodashv1.Ink_INK_BLACK)
		_, err := client.Draw(testContext(t), &pimodashv1.DrawRequest{Ops: []*pimodashv1.DrawOp{textOp(text)}})
		require.NoError(t, err)
		calls := f.display.takeCalls()
		require.Len(t, calls, 1)
		return calls[0].(drawCall).Ops[0].(render.Text)
	}

	for protoFont, want := range fonts {
		got := drawn(&pimodashv1.DrawText{Font: &pimodashv1.Font{Source: &pimodashv1.Font_Builtin{Builtin: protoFont}}})
		require.Equal(t, render.FontRef{Builtin: want}, got.Font)
	}
	for protoAlign, want := range horizontal {
		require.Equal(t, want, drawn(&pimodashv1.DrawText{HorizontalAlign: protoAlign}).HAlign)
	}
	for protoAlign, want := range vertical {
		require.Equal(t, want, drawn(&pimodashv1.DrawText{VerticalAlign: protoAlign}).VAlign)
	}
}

func TestDrawImageFits(t *testing.T) {
	f := newFixture()
	client := pimodashv1.NewDisplayServiceClient(f.connect(t))
	for protoFit, want := range protoFits {
		_, err := client.Draw(testContext(t), &pimodashv1.DrawRequest{Ops: []*pimodashv1.DrawOp{
			imageOp(&pimodashv1.DrawImage{Source: &pimodashv1.DrawImage_AssetId{AssetId: "a"}, Fit: protoFit}),
		}})
		require.NoError(t, err)
		require.Equal(t, []any{drawCall{Ops: []render.Op{
			render.Image{Source: render.ImageRef{AssetID: "a"}, Fit: want},
		}}}, f.display.takeCalls())
	}
}

func TestRefresh(t *testing.T) {
	f := newFixture()
	client := pimodashv1.NewDisplayServiceClient(f.connect(t))

	t.Run("defaults", func(t *testing.T) {
		f.display.set(func(d *fakeDisplay) { d.result = display.RefreshResult{RefreshID: 7, State: display.StateQueued} })
		got, err := client.Refresh(testContext(t), &pimodashv1.RefreshRequest{})
		require.NoError(t, err)
		requireProto(t, &pimodashv1.RefreshResponse{RefreshId: 7, State: pimodashv1.RefreshState_REFRESH_STATE_QUEUED}, got)
		require.Equal(t, []any{display.RefreshRequest{Speed: inky.SpeedNormal}}, f.display.takeCalls())
	})
	t.Run("every field", func(t *testing.T) {
		_, err := client.Refresh(testContext(t), &pimodashv1.RefreshRequest{
			Region: pbRect(16, 32, 64, 128),
			Speed:  pimodashv1.Speed_SPEED_FAST,
			Wait:   true,
			Render: &pimodashv1.RenderOptions{Dither: pimodashv1.Dither_DITHER_ATKINSON, Saturation: proto.Float32(0.75)},
		})
		require.NoError(t, err)
		require.Equal(t, []any{display.RefreshRequest{
			Region: ptr(image.Rect(16, 32, 80, 160)),
			Speed:  inky.SpeedFast,
			Render: display.RenderOptions{Dither: imaging.DitherAtkinson, Saturation: ptr(0.75)},
			Wait:   true,
		}}, f.display.takeCalls())
	})
	t.Run("explicit zero saturation is kept", func(t *testing.T) {
		_, err := client.Refresh(testContext(t), &pimodashv1.RefreshRequest{
			Render: &pimodashv1.RenderOptions{Saturation: proto.Float32(0)},
		})
		require.NoError(t, err)
		require.Equal(t, []any{display.RefreshRequest{
			Speed:  inky.SpeedNormal,
			Render: display.RenderOptions{Saturation: ptr(0.0)},
		}}, f.display.takeCalls())
	})
	t.Run("speeds", func(t *testing.T) {
		for protoSpeed, want := range protoSpeeds {
			_, err := client.Refresh(testContext(t), &pimodashv1.RefreshRequest{Speed: protoSpeed})
			require.NoError(t, err)
			require.Equal(t, []any{display.RefreshRequest{Speed: want}}, f.display.takeCalls())
		}
	})
	t.Run("dithers", func(t *testing.T) {
		for protoDither, want := range protoDithers {
			_, err := client.Refresh(testContext(t), &pimodashv1.RefreshRequest{Render: &pimodashv1.RenderOptions{Dither: protoDither}})
			require.NoError(t, err)
			require.Equal(t, []any{display.RefreshRequest{
				Speed:  inky.SpeedNormal,
				Render: display.RenderOptions{Dither: want},
			}}, f.display.takeCalls())
		}
	})
	t.Run("result states", func(t *testing.T) {
		for state, want := range protoRefreshStates {
			f.display.set(func(d *fakeDisplay) { d.result = display.RefreshResult{RefreshID: 99, State: state} })
			got, err := client.Refresh(testContext(t), &pimodashv1.RefreshRequest{})
			require.NoError(t, err)
			requireProto(t, &pimodashv1.RefreshResponse{RefreshId: 99, State: want}, got)
		}
	})
}

func TestShowImage(t *testing.T) {
	f := newFixture()
	client := pimodashv1.NewDisplayServiceClient(f.connect(t))

	t.Run("defaults", func(t *testing.T) {
		f.display.set(func(d *fakeDisplay) { d.result = display.RefreshResult{RefreshID: 3, State: display.StateCompleted} })
		got, err := client.ShowImage(testContext(t), &pimodashv1.ShowImageRequest{
			Source: &pimodashv1.ShowImageRequest_AssetId{AssetId: "photo.png"},
		})
		require.NoError(t, err)
		requireProto(t, &pimodashv1.ShowImageResponse{RefreshId: 3, State: pimodashv1.RefreshState_REFRESH_STATE_COMPLETED}, got)
		require.Equal(t, []any{display.ShowImageRequest{
			Source:     render.ImageRef{AssetID: "photo.png"},
			Fit:        imaging.FitContain,
			Background: whiteInk,
			Speed:      inky.SpeedNormal,
		}}, f.display.takeCalls())
	})
	t.Run("every field", func(t *testing.T) {
		_, err := client.ShowImage(testContext(t), &pimodashv1.ShowImageRequest{
			Source:     &pimodashv1.ShowImageRequest_Data{Data: []byte("jpeg-bytes")},
			Fit:        pimodashv1.Fit_FIT_STRETCH,
			Background: rgbPaint(10, 20, 30),
			Render:     &pimodashv1.RenderOptions{Dither: pimodashv1.Dither_DITHER_BAYER, Saturation: proto.Float32(1)},
			Speed:      pimodashv1.Speed_SPEED_MEDIUM,
			Wait:       true,
		})
		require.NoError(t, err)
		require.Equal(t, []any{display.ShowImageRequest{
			Source:     render.ImageRef{Data: []byte("jpeg-bytes")},
			Fit:        imaging.FitStretch,
			Background: opaque(10, 20, 30),
			Render:     display.RenderOptions{Dither: imaging.DitherBayer, Saturation: ptr(1.0)},
			Speed:      inky.SpeedMedium,
			Wait:       true,
		}}, f.display.takeCalls())
	})
	t.Run("ink background", func(t *testing.T) {
		_, err := client.ShowImage(testContext(t), &pimodashv1.ShowImageRequest{
			Source:     &pimodashv1.ShowImageRequest_AssetId{AssetId: "photo.png"},
			Background: inkPaint(pimodashv1.Ink_INK_BLACK),
		})
		require.NoError(t, err)
		require.Equal(t, blackInk, f.display.takeCalls()[0].(display.ShowImageRequest).Background)
	})
	t.Run("fits", func(t *testing.T) {
		for protoFit, want := range protoFits {
			_, err := client.ShowImage(testContext(t), &pimodashv1.ShowImageRequest{
				Source: &pimodashv1.ShowImageRequest_AssetId{AssetId: "photo.png"},
				Fit:    protoFit,
			})
			require.NoError(t, err)
			require.Equal(t, want, f.display.takeCalls()[0].(display.ShowImageRequest).Fit)
		}
	})
	t.Run("result states", func(t *testing.T) {
		for state, want := range protoRefreshStates {
			f.display.set(func(d *fakeDisplay) { d.result = display.RefreshResult{RefreshID: 12, State: state} })
			got, err := client.ShowImage(testContext(t), &pimodashv1.ShowImageRequest{
				Source: &pimodashv1.ShowImageRequest_AssetId{AssetId: "photo.png"},
			})
			require.NoError(t, err)
			requireProto(t, &pimodashv1.ShowImageResponse{RefreshId: 12, State: want}, got)
		}
	})
}

func TestSetOrientation(t *testing.T) {
	f := newFixture()
	f.display.canvas = image.Pt(480, 800)
	client := pimodashv1.NewDisplayServiceClient(f.connect(t))

	for protoRotation, degrees := range protoRotations {
		got, err := client.SetOrientation(testContext(t), &pimodashv1.SetOrientationRequest{Rotation: protoRotation})
		require.NoError(t, err)
		requireProto(t, &pimodashv1.SetOrientationResponse{CanvasWidth: 480, CanvasHeight: 800}, got)
		require.Equal(t, []any{imaging.Orientation{Rotation: degrees}}, f.display.takeCalls())
	}

	_, err := client.SetOrientation(testContext(t), &pimodashv1.SetOrientationRequest{
		Rotation:       pimodashv1.Rotation_ROTATION_270,
		FlipHorizontal: true,
		FlipVertical:   true,
	})
	require.NoError(t, err)
	require.Equal(t, []any{imaging.Orientation{Rotation: 270, FlipHorizontal: true, FlipVertical: true}}, f.display.takeCalls())
}

func TestSetBorder(t *testing.T) {
	f := newFixture()
	client := pimodashv1.NewDisplayServiceClient(f.connect(t))
	for protoInk, ink := range protoInks {
		_, err := client.SetBorder(testContext(t), &pimodashv1.SetBorderRequest{Ink: protoInk})
		require.NoError(t, err)
		require.Equal(t, []any{setBorderCall{Ink: ink}}, f.display.takeCalls())
	}
}

func TestGetPreview(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}
	f := newFixture()
	f.display.preview = display.Preview{PNG: png, Size: image.Pt(800, 480)}
	client := pimodashv1.NewDisplayServiceClient(f.connect(t))

	got, err := client.GetPreview(testContext(t), &pimodashv1.GetPreviewRequest{})
	require.NoError(t, err)
	requireProto(t, &pimodashv1.GetPreviewResponse{Png: png, Width: 800, Height: 480}, got)
	require.Equal(t, []any{previewCall{}}, f.display.takeCalls())

	_, err = client.GetPreview(testContext(t), &pimodashv1.GetPreviewRequest{
		Render: &pimodashv1.RenderOptions{Dither: pimodashv1.Dither_DITHER_NONE, Saturation: proto.Float32(0.25)},
	})
	require.NoError(t, err)
	require.Equal(t, []any{previewCall{Options: display.RenderOptions{Dither: imaging.DitherNone, Saturation: ptr(0.25)}}}, f.display.takeCalls())
}
