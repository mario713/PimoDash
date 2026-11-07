package render

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"

	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/imaging"
)

type Canvas struct {
	image *image.RGBA
}

func NewCanvas(size image.Point) *Canvas {
	img := image.NewRGBA(image.Rectangle{Max: size})
	draw.Draw(img, img.Rect, image.White, image.Point{}, draw.Src)
	return &Canvas{image: img}
}

func (c *Canvas) Size() image.Point {
	return c.image.Rect.Size()
}

func (c *Canvas) Snapshot() *image.RGBA {
	snapshot := image.NewRGBA(c.image.Rect)
	copy(snapshot.Pix, c.image.Pix)
	return snapshot
}

func (c *Canvas) Draw(ctx context.Context, ops []Op, antialias bool, r Resolver) error {
	for i, op := range ops {
		if err := validate(op); err != nil {
			return fmt.Errorf("%w: op %d: %v", errs.ErrInvalidArgument, i, err)
		}
	}
	p := painter{target: c.Snapshot(), antialias: antialias, resolver: r}
	for _, op := range ops {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("render: %w", err)
		}
		if err := p.draw(op); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("render: %w", err)
	}
	c.image = p.target
	return nil
}

type painter struct {
	target    *image.RGBA
	antialias bool
	resolver  Resolver
}

func (p *painter) draw(op Op) error {
	switch op := op.(type) {
	case Fill:
		return p.fill(op)
	case Rect:
		return p.rect(op)
	case Ellipse:
		return p.ellipse(op)
	case Line:
		return p.line(op)
	case Polygon:
		return p.polygon(op)
	case Text:
		return p.text(op)
	case Image:
		return p.image(op)
	}
	return fmt.Errorf("render: unsupported operation %T", op)
}

func (p *painter) fill(op Fill) error {
	c, err := p.resolver.Color(op.Paint)
	if err != nil {
		return err
	}
	draw.Draw(p.target, p.target.Rect, image.NewUniform(c), image.Point{}, draw.Src)
	return nil
}

func (p *painter) image(op Image) error {
	src, err := p.resolver.Image(op.Source)
	if err != nil {
		return err
	}
	dest := p.target.Rect
	if op.Dest != nil {
		dest = *op.Dest
	}
	return imaging.Place(p.target, dest, src, op.Fit)
}

const coverageThreshold = 0x80

func (p *painter) apply(coverage *image.RGBA, c color.RGBA) {
	area := coverage.Rect
	ink := [4]uint32{uint32(c.R), uint32(c.G), uint32(c.B), uint32(c.A)}
	for y := area.Min.Y; y < area.Max.Y; y++ {
		covered := coverage.Pix[coverage.PixOffset(area.Min.X, y):][:area.Dx()*4]
		pixels := p.target.Pix[p.target.PixOffset(area.Min.X, y):][:area.Dx()*4]
		for at := 0; at < len(covered); at += 4 {
			alpha := uint32(covered[at+3])
			if !p.antialias {
				if alpha >= coverageThreshold {
					pixels[at], pixels[at+1], pixels[at+2], pixels[at+3] = c.R, c.G, c.B, c.A
				}
				continue
			}
			for channel, value := range ink {
				under := uint32(pixels[at+channel])
				pixels[at+channel] = uint8((value*alpha + under*(0xFF-alpha) + 0x7F) / 0xFF)
			}
		}
	}
}
