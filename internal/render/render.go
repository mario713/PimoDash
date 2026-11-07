package render

import (
	"image"
	"image/color"

	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
)

type Paint struct {
	Ink inky.Ink
	RGB color.RGBA
}

type Stroke struct {
	Paint Paint
	Width float64
}

type HAlign uint8

const (
	HAlignLeft HAlign = iota + 1
	HAlignCenter
	HAlignRight
)

type VAlign uint8

const (
	VAlignTop VAlign = iota + 1
	VAlignMiddle
	VAlignBottom
)

type BuiltinFont uint8

const (
	FontRegular BuiltinFont = iota + 1
	FontBold
	FontItalic
	FontBoldItalic
	FontMono
	FontMonoBold
)

type FontRef struct {
	Builtin BuiltinFont
	AssetID string
}

type ImageRef struct {
	AssetID string
	Data    []byte
}

type Fill struct {
	Paint Paint
}

type Rect struct {
	Bounds       image.Rectangle
	Fill         *Paint
	Stroke       *Stroke
	CornerRadius float64
}

type Ellipse struct {
	Bounds image.Rectangle
	Fill   *Paint
	Stroke *Stroke
}

type Line struct {
	Points []image.Point
	Stroke Stroke
}

type Polygon struct {
	Points []image.Point
	Fill   *Paint
	Stroke *Stroke
}

type Text struct {
	Text        string
	Position    image.Point
	Font        FontRef
	Size        float64
	Paint       Paint
	HAlign      HAlign
	VAlign      VAlign
	MaxWidth    float64
	LineSpacing float64
}

type Image struct {
	Source ImageRef
	Dest   *image.Rectangle
	Fit    imaging.Fit
}

type Op interface {
	op()
}

func (Fill) op()    {}
func (Rect) op()    {}
func (Ellipse) op() {}
func (Line) op()    {}
func (Polygon) op() {}
func (Text) op()    {}
func (Image) op()   {}

type Resolver interface {
	Color(p Paint) (color.RGBA, error)
	Font(ref FontRef) (*Font, error)
	Image(ref ImageRef) (imaging.Source, error)
}
