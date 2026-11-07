package render

import (
	"errors"
	"fmt"
	"image"
)

const (
	coordinateLimit = 1 << 20
	maxTextSize     = 2048
	maxLineSpacing  = 100
)

func validate(op Op) error {
	switch op := op.(type) {
	case Fill, Image:
		return nil
	case Rect:
		if !(op.CornerRadius >= 0 && op.CornerRadius <= coordinateLimit) {
			return fmt.Errorf("rect corner radius %v is not between 0 and %d", op.CornerRadius, coordinateLimit)
		}
		return errors.Join(checkBounds("rect", op.Bounds), checkPaints("rect", op.Fill, op.Stroke))
	case Ellipse:
		return errors.Join(checkBounds("ellipse", op.Bounds), checkPaints("ellipse", op.Fill, op.Stroke))
	case Line:
		return errors.Join(checkPoints("line", op.Points, 2), checkStroke("line", op.Stroke))
	case Polygon:
		return errors.Join(checkPoints("polygon", op.Points, 3), checkPaints("polygon", op.Fill, op.Stroke))
	case Text:
		return checkText(op)
	}
	return fmt.Errorf("unsupported operation %T", op)
}

func inRange(p image.Point) bool {
	return p.X >= -coordinateLimit && p.X <= coordinateLimit && p.Y >= -coordinateLimit && p.Y <= coordinateLimit
}

func checkBounds(shape string, bounds image.Rectangle) error {
	if bounds.Empty() {
		return fmt.Errorf("%s bounds %v are empty", shape, bounds)
	}
	if !inRange(bounds.Min) || !inRange(bounds.Max) {
		return fmt.Errorf("%s bounds %v reach beyond ±%d", shape, bounds, coordinateLimit)
	}
	return nil
}

func checkPoints(shape string, points []image.Point, minimum int) error {
	if len(points) < minimum {
		return fmt.Errorf("%s has %d points, it needs at least %d", shape, len(points), minimum)
	}
	for _, point := range points {
		if !inRange(point) {
			return fmt.Errorf("%s point %v reaches beyond ±%d", shape, point, coordinateLimit)
		}
	}
	return nil
}

func checkStroke(shape string, stroke Stroke) error {
	if !(stroke.Width > 0 && stroke.Width <= coordinateLimit) {
		return fmt.Errorf("%s stroke width %v is not above 0 and at most %d", shape, stroke.Width, coordinateLimit)
	}
	return nil
}

func checkPaints(shape string, fill *Paint, stroke *Stroke) error {
	if fill == nil && stroke == nil {
		return fmt.Errorf("%s has neither a fill nor a stroke", shape)
	}
	if stroke == nil {
		return nil
	}
	return checkStroke(shape, *stroke)
}

func checkText(op Text) error {
	switch {
	case op.HAlign < HAlignLeft || op.HAlign > HAlignRight:
		return fmt.Errorf("text has unknown horizontal alignment %d", op.HAlign)
	case op.VAlign < VAlignTop || op.VAlign > VAlignBottom:
		return fmt.Errorf("text has unknown vertical alignment %d", op.VAlign)
	case !(op.Size > 0 && op.Size <= maxTextSize):
		return fmt.Errorf("text size %v is not above 0 and at most %d", op.Size, maxTextSize)
	case !(op.LineSpacing > 0 && op.LineSpacing <= maxLineSpacing):
		return fmt.Errorf("text line spacing %v is not above 0 and at most %d", op.LineSpacing, maxLineSpacing)
	case !(op.MaxWidth >= 0 && op.MaxWidth <= coordinateLimit):
		return fmt.Errorf("text max width %v is not between 0 and %d", op.MaxWidth, coordinateLimit)
	case !inRange(op.Position):
		return fmt.Errorf("text position %v reaches beyond ±%d", op.Position, coordinateLimit)
	}
	return nil
}
