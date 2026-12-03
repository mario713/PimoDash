package server

import (
	"cmp"
	"context"
	"fmt"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/durationpb"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
	"github.com/mario713/pimodash/internal/display"
	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/render"
)

const degreesPerRotationStep = 90

type displayService struct {
	pimodashv1.UnimplementedDisplayServiceServer
	display Display
}

func (s *displayService) GetDisplayState(context.Context, *pimodashv1.GetDisplayStateRequest) (*pimodashv1.GetDisplayStateResponse, error) {
	state := s.display.State()
	return &pimodashv1.GetDisplayStateResponse{State: &pimodashv1.DisplayState{
		Rotation:        rotationToProto(state.Orientation.Rotation),
		FlipHorizontal:  state.Orientation.FlipHorizontal,
		FlipVertical:    state.Orientation.FlipVertical,
		CanvasWidth:     uint32(state.CanvasSize.X),
		CanvasHeight:    uint32(state.CanvasSize.Y),
		Border:          pimodashv1.Ink(state.Border),
		Refreshing:      state.Refreshing,
		RefreshPending:  state.RefreshPending,
		LastRefreshId:   state.LastRefreshID,
		LastRefreshTime: timestampToProto(state.LastRefreshTime),
	}}, nil
}

func (s *displayService) Clear(ctx context.Context, req *pimodashv1.ClearRequest) (*pimodashv1.ClearResponse, error) {
	if err := s.display.Clear(ctx, paintOrWhite(req.GetPaint())); err != nil {
		return nil, statusError(err)
	}
	return &pimodashv1.ClearResponse{}, nil
}

func (s *displayService) Draw(ctx context.Context, req *pimodashv1.DrawRequest) (*pimodashv1.DrawResponse, error) {
	ops := make([]render.Op, len(req.GetOps()))
	for i, op := range req.GetOps() {
		converted, err := opFromProto(op)
		if err != nil {
			return nil, statusError(err)
		}
		ops[i] = converted
	}
	if err := s.display.Draw(ctx, ops, req.GetAntialias()); err != nil {
		return nil, statusError(err)
	}
	return &pimodashv1.DrawResponse{}, nil
}

func (s *displayService) Refresh(ctx context.Context, req *pimodashv1.RefreshRequest) (*pimodashv1.RefreshResponse, error) {
	result, err := s.display.Refresh(ctx, display.RefreshRequest{
		Region: optional(req.GetRegion(), rectFromProto),
		Speed:  speedFromProto(req.GetSpeed()),
		Render: renderOptionsFromProto(req.GetRender()),
		Wait:   req.GetWait(),
	})
	if err != nil {
		return nil, statusError(err)
	}
	return &pimodashv1.RefreshResponse{
		RefreshId: result.RefreshID,
		State:     pimodashv1.RefreshState(result.State),
	}, nil
}

func (s *displayService) ShowImage(ctx context.Context, req *pimodashv1.ShowImageRequest) (*pimodashv1.ShowImageResponse, error) {
	result, err := s.display.ShowImage(ctx, display.ShowImageRequest{
		Source:     render.ImageRef{AssetID: req.GetAssetId(), Data: req.GetData()},
		Fit:        fitFromProto(req.GetFit()),
		Background: paintOrWhite(req.GetBackground()),
		Render:     renderOptionsFromProto(req.GetRender()),
		Speed:      speedFromProto(req.GetSpeed()),
		Wait:       req.GetWait(),
	})
	if err != nil {
		return nil, statusError(err)
	}
	return &pimodashv1.ShowImageResponse{
		RefreshId: result.RefreshID,
		State:     pimodashv1.RefreshState(result.State),
	}, nil
}

func (s *displayService) SetOrientation(_ context.Context, req *pimodashv1.SetOrientationRequest) (*pimodashv1.SetOrientationResponse, error) {
	canvas, err := s.display.SetOrientation(imaging.Orientation{
		Rotation:       rotationFromProto(req.GetRotation()),
		FlipHorizontal: req.GetFlipHorizontal(),
		FlipVertical:   req.GetFlipVertical(),
	})
	if err != nil {
		return nil, statusError(err)
	}
	return &pimodashv1.SetOrientationResponse{
		CanvasWidth:  uint32(canvas.X),
		CanvasHeight: uint32(canvas.Y),
	}, nil
}

func (s *displayService) SetBorder(_ context.Context, req *pimodashv1.SetBorderRequest) (*pimodashv1.SetBorderResponse, error) {
	if err := s.display.SetBorder(inky.Ink(req.GetInk())); err != nil {
		return nil, statusError(err)
	}
	return &pimodashv1.SetBorderResponse{}, nil
}

func (s *displayService) GetPreview(_ context.Context, req *pimodashv1.GetPreviewRequest) (*pimodashv1.GetPreviewResponse, error) {
	preview, err := s.display.Preview(renderOptionsFromProto(req.GetRender()))
	if err != nil {
		return nil, statusError(err)
	}
	return &pimodashv1.GetPreviewResponse{
		Png:    preview.PNG,
		Width:  uint32(preview.Size.X),
		Height: uint32(preview.Size.Y),
	}, nil
}

func (s *displayService) WatchDisplay(_ *pimodashv1.WatchDisplayRequest, stream grpc.ServerStreamingServer[pimodashv1.WatchDisplayResponse]) error {
	return forward(stream, s.display.Subscribe(), func(event display.Event) *pimodashv1.WatchDisplayResponse {
		response := &pimodashv1.DisplayEvent{
			RefreshId:    event.RefreshID,
			State:        pimodashv1.RefreshState(event.State),
			Time:         timestampToProto(event.Time),
			Error:        event.Error,
			SupersededBy: event.SupersededBy,
		}
		if event.State == display.StateCompleted {
			response.Duration = durationpb.New(event.Duration)
		}
		return &pimodashv1.WatchDisplayResponse{Event: response}
	})
}

func opFromProto(op *pimodashv1.DrawOp) (render.Op, error) {
	switch o := op.GetOp().(type) {
	case *pimodashv1.DrawOp_Rect:
		return render.Rect{
			Bounds:       rectFromProto(o.Rect.GetBounds()),
			Fill:         optional(o.Rect.GetFill(), paintFromProto),
			Stroke:       optional(o.Rect.GetStroke(), strokeFromProto),
			CornerRadius: float64(o.Rect.GetCornerRadius()),
		}, nil
	case *pimodashv1.DrawOp_Ellipse:
		return render.Ellipse{
			Bounds: rectFromProto(o.Ellipse.GetBounds()),
			Fill:   optional(o.Ellipse.GetFill(), paintFromProto),
			Stroke: optional(o.Ellipse.GetStroke(), strokeFromProto),
		}, nil
	case *pimodashv1.DrawOp_Line:
		return render.Line{
			Points: pointsFromProto(o.Line.GetPoints()),
			Stroke: strokeFromProto(o.Line.GetStroke()),
		}, nil
	case *pimodashv1.DrawOp_Polygon:
		return render.Polygon{
			Points: pointsFromProto(o.Polygon.GetPoints()),
			Fill:   optional(o.Polygon.GetFill(), paintFromProto),
			Stroke: optional(o.Polygon.GetStroke(), strokeFromProto),
		}, nil
	case *pimodashv1.DrawOp_Text:
		return textFromProto(o.Text), nil
	case *pimodashv1.DrawOp_Image:
		return render.Image{
			Source: render.ImageRef{AssetID: o.Image.GetAssetId(), Data: o.Image.GetData()},
			Dest:   optional(o.Image.GetDest(), rectFromProto),
			Fit:    fitFromProto(o.Image.GetFit()),
		}, nil
	}
	return nil, fmt.Errorf("server: unsupported draw op %T", op.GetOp())
}

func textFromProto(t *pimodashv1.DrawText) render.Text {
	return render.Text{
		Text:        t.GetText(),
		Position:    pointFromProto(t.GetPosition()),
		Font:        fontFromProto(t.GetFont()),
		Size:        float64(t.GetSize()),
		Paint:       paintFromProto(t.GetPaint()),
		HAlign:      cmp.Or(render.HAlign(t.GetHorizontalAlign()), render.HAlignLeft),
		VAlign:      cmp.Or(render.VAlign(t.GetVerticalAlign()), render.VAlignTop),
		MaxWidth:    float64(t.GetMaxWidth()),
		LineSpacing: cmp.Or(float64(t.GetLineSpacing()), 1),
	}
}

func fontFromProto(f *pimodashv1.Font) render.FontRef {
	if asset, ok := f.GetSource().(*pimodashv1.Font_AssetId); ok {
		return render.FontRef{AssetID: asset.AssetId}
	}
	return render.FontRef{Builtin: cmp.Or(render.BuiltinFont(f.GetBuiltin()), render.FontRegular)}
}

func fitFromProto(f pimodashv1.Fit) imaging.Fit {
	return cmp.Or(imaging.Fit(f), imaging.FitContain)
}

func speedFromProto(s pimodashv1.Speed) inky.Speed {
	return cmp.Or(inky.Speed(s), inky.SpeedNormal)
}

func rotationFromProto(r pimodashv1.Rotation) int {
	return (int(r) - 1) * degreesPerRotationStep
}

func rotationToProto(degrees int) pimodashv1.Rotation {
	return pimodashv1.Rotation(degrees/degreesPerRotationStep + 1)
}
