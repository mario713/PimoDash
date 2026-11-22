package display

import (
	"context"
	"fmt"
	"image"

	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/render"
)

func (m *Manager) Clear(ctx context.Context, p render.Paint) error {
	return m.Draw(ctx, []render.Op{render.Fill{Paint: p}}, false)
}

func (m *Manager) Draw(ctx context.Context, ops []render.Op, antialias bool) error {
	m.canvasMu.Lock()
	defer m.canvasMu.Unlock()
	if err := m.checkOpen(); err != nil {
		return err
	}
	return m.canvas.Draw(ctx, ops, antialias, m.resolver)
}

func (m *Manager) SetOrientation(o imaging.Orientation) (image.Point, error) {
	if err := o.Validate(); err != nil {
		return image.Point{}, err
	}
	m.canvasMu.Lock()
	defer m.canvasMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkOpenLocked(); err != nil {
		return image.Point{}, err
	}
	if o != m.orientation {
		m.orientation = o
		m.canvas = render.NewCanvas(imaging.CanvasSize(m.spec, o))
	}
	return m.canvas.Size(), nil
}

func (m *Manager) Preview(opts RenderOptions) (Preview, error) {
	options, err := m.quantizeOptions(opts)
	if err != nil {
		return Preview{}, err
	}
	m.canvasMu.Lock()
	snapshot := m.canvas.Snapshot()
	m.canvasMu.Unlock()

	frame, err := imaging.Quantize(snapshot, m.spec, options)
	if err != nil {
		return Preview{}, fmt.Errorf("display: preview: %w", err)
	}
	encoded, err := imaging.EncodePNG(frame)
	if err != nil {
		return Preview{}, fmt.Errorf("display: preview: %w", err)
	}
	return Preview{PNG: encoded, Size: frame.Rect.Size()}, nil
}

func (m *Manager) Refresh(ctx context.Context, req RefreshRequest) (RefreshResult, error) {
	if err := m.checkSpeed(req.Speed); err != nil {
		return RefreshResult{}, err
	}
	if req.Region != nil && !m.spec.PartialRefresh {
		return RefreshResult{}, fmt.Errorf("%w: %s does not support partial refresh", errs.ErrFailedPrecondition, m.spec.Model)
	}
	options, err := m.quantizeOptions(req.Render)
	if err != nil {
		return RefreshResult{}, err
	}
	queued, err := m.queueCanvas(ctx, req.Region, req.Speed, options)
	if err != nil {
		return RefreshResult{}, err
	}
	return outcome(ctx, queued, req.Wait)
}

func (m *Manager) queueCanvas(ctx context.Context, region *image.Rectangle, speed inky.Speed, options imaging.QuantizeOptions) (*job, error) {
	m.canvasMu.Lock()
	defer m.canvasMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("display: %w", err)
	}
	if region != nil {
		size := m.canvas.Size()
		if region.Empty() || !region.In(image.Rectangle{Max: size}) {
			return nil, fmt.Errorf("%w: region %v must be a non-empty rectangle inside the %dx%d canvas", errs.ErrInvalidArgument, *region, size.X, size.Y)
		}
		inside := *region
		region = &inside
	}
	return m.enqueue(m.canvas.Snapshot(), region, speed, options)
}

func (m *Manager) ShowImage(ctx context.Context, req ShowImageRequest) (RefreshResult, error) {
	if err := m.checkSpeed(req.Speed); err != nil {
		return RefreshResult{}, err
	}
	options, err := m.quantizeOptions(req.Render)
	if err != nil {
		return RefreshResult{}, err
	}
	size, err := m.canvasSize()
	if err != nil {
		return RefreshResult{}, err
	}
	picture := []render.Op{
		render.Fill{Paint: req.Background},
		render.Image{Source: req.Source, Fit: req.Fit},
	}
	composed, err := m.compose(ctx, picture, size)
	if err != nil {
		return RefreshResult{}, err
	}
	queued, err := m.queuePicture(ctx, composed, picture, req.Speed, options)
	if err != nil {
		return RefreshResult{}, err
	}
	return outcome(ctx, queued, req.Wait)
}

func (m *Manager) canvasSize() (image.Point, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkOpenLocked(); err != nil {
		return image.Point{}, err
	}
	return imaging.CanvasSize(m.spec, m.orientation), nil
}

func (m *Manager) compose(ctx context.Context, picture []render.Op, size image.Point) (*render.Canvas, error) {
	composed := render.NewCanvas(size)
	if err := composed.Draw(ctx, picture, false, m.resolver); err != nil {
		return nil, err
	}
	return composed, nil
}

func (m *Manager) queuePicture(ctx context.Context, composed *render.Canvas, picture []render.Op, speed inky.Speed, options imaging.QuantizeOptions) (*job, error) {
	m.canvasMu.Lock()
	defer m.canvasMu.Unlock()
	if size := m.canvas.Size(); composed.Size() != size {
		var err error
		if composed, err = m.compose(ctx, picture, size); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("display: %w", err)
	}
	queued, err := m.enqueue(composed.Snapshot(), nil, speed, options)
	if err != nil {
		return nil, err
	}
	m.canvas = composed
	return queued, nil
}
