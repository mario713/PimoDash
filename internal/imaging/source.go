package imaging

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"sync"

	disintegration "github.com/disintegration/imaging"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"

	"github.com/mario713/pimodash/internal/errs"
)

const (
	svgMediaType = "image/svg+xml"
	maxSide      = 32767
)

func rasterMediaType(format string) (string, bool) {
	switch format {
	case "png":
		return "image/png", true
	case "jpeg":
		return "image/jpeg", true
	case "gif":
		return "image/gif", true
	case "bmp":
		return "image/bmp", true
	case "tiff":
		return "image/tiff", true
	case "webp":
		return "image/webp", true
	}
	return "", false
}

func Load(data []byte, limits Limits) (Source, error) {
	if limits.MaxPixels <= 0 {
		return nil, fmt.Errorf("imaging: pixel limit %d is not positive", limits.MaxPixels)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if errors.Is(err, image.ErrFormat) {
		return loadSVG(data, limits)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: read %s header: %v", errs.ErrInvalidArgument, format, err)
	}
	mediaType, ok := rasterMediaType(format)
	if !ok {
		return nil, fmt.Errorf("%w: unsupported image format %q", errs.ErrInvalidArgument, format)
	}
	size := image.Pt(config.Width, config.Height)
	if err := checkSize(size, limits); err != nil {
		return nil, err
	}
	img, err := disintegration.Decode(bytes.NewReader(data), disintegration.AutoOrientation(true))
	if err != nil {
		return nil, fmt.Errorf("%w: decode %s: %v", errs.ErrInvalidArgument, format, err)
	}
	if img.Bounds().Empty() {
		return nil, fmt.Errorf("%w: %s image has no pixels", errs.ErrInvalidArgument, format)
	}
	if img.Bounds().Min != (image.Point{}) {
		img = disintegration.Clone(img)
	}
	return &rasterSource{mediaType: mediaType, image: img, limits: limits}, nil
}

func checkSize(size image.Point, limits Limits) error {
	if size.X <= 0 || size.Y <= 0 {
		return fmt.Errorf("%w: image size %dx%d is not positive", errs.ErrInvalidArgument, size.X, size.Y)
	}
	if size.X > maxSide || size.Y > maxSide {
		return fmt.Errorf("%w: image size %dx%d exceeds the limit of %d pixels per side", errs.ErrInvalidArgument, size.X, size.Y, maxSide)
	}
	if size.X > limits.MaxPixels/size.Y {
		return fmt.Errorf("%w: image size %dx%d exceeds the limit of %d pixels", errs.ErrInvalidArgument, size.X, size.Y, limits.MaxPixels)
	}
	return nil
}

type rasterSource struct {
	mediaType string
	image     image.Image
	limits    Limits
}

func (s *rasterSource) MediaType() string {
	return s.mediaType
}

func (s *rasterSource) Size() image.Point {
	return s.image.Bounds().Size()
}

func (s *rasterSource) Render(size image.Point) (image.Image, error) {
	if err := checkSize(size, s.limits); err != nil {
		return nil, err
	}
	natural := s.Size()
	first := image.Pt(size.X, natural.Y)
	if natural.X*size.Y < size.X*natural.Y {
		first = image.Pt(natural.X, size.Y)
	}
	resized := s.image
	for _, step := range [...]image.Point{first, size} {
		if step != resized.Bounds().Size() {
			resized = disintegration.Resize(resized, step.X, step.Y, disintegration.Lanczos)
		}
	}
	return resized, nil
}

const (
	maxDashes     = 32
	maxDashLength = 1 << 18
)

func normalizeDashes(icon *oksvg.SvgIcon) error {
	for i := range icon.SVGPaths {
		path := &icon.SVGPaths[i]
		if len(path.Dash) > maxDashes {
			return fmt.Errorf("%w: svg dash pattern has %d lengths, the limit is %d", errs.ErrInvalidArgument, len(path.Dash), maxDashes)
		}
		var period fixed.Int26_6
		for _, dash := range path.Dash {
			if !(dash >= 0 && dash <= maxDashLength) {
				return fmt.Errorf("%w: svg dash length %v is outside 0 to %d", errs.ErrInvalidArgument, dash, maxDashLength)
			}
			period += fixed.Int26_6(dash * 64)
		}
		if period == 0 {
			continue
		}
		if len(path.Dash)%2 == 1 {
			period *= 2
		}
		length := float64(period) / 64
		offset := math.Mod(path.DashOffset, length)
		if math.IsNaN(offset) {
			return fmt.Errorf("%w: svg dash offset %v is not a usable number", errs.ErrInvalidArgument, path.DashOffset)
		}
		if offset < 0 {
			offset += length
		}
		path.DashOffset = offset
	}
	return nil
}

func readSVG(clean []byte) (icon *oksvg.SvgIcon, err error) {
	defer func() {
		if failure := recover(); failure != nil {
			err = fmt.Errorf("%w: svg cannot be read: %v", errs.ErrInvalidArgument, failure)
		}
	}()
	if icon, err = oksvg.ReadIconStream(bytes.NewReader(clean)); err != nil {
		return nil, fmt.Errorf("%w: parse svg: %v", errs.ErrInvalidArgument, err)
	}
	return icon, nil
}

func loadSVG(data []byte, limits Limits) (Source, error) {
	clean, err := sanitizeSVG(data)
	if err != nil {
		return nil, err
	}
	weight, stops, err := weighSVG(clean)
	if err != nil {
		return nil, err
	}
	if weight > maxSVGWeight {
		return nil, fmt.Errorf("%w: svg is too large: with everything its use elements and style rules repeat, it exceeds the limit of %d bytes", errs.ErrInvalidArgument, maxSVGWeight)
	}
	icon, err := readSVG(clean)
	if err != nil {
		return nil, err
	}
	if err := normalizeDashes(icon); err != nil {
		return nil, err
	}
	width, height := math.Ceil(icon.ViewBox.W), math.Ceil(icon.ViewBox.H)
	if !(width >= 1 && width <= math.MaxInt32 && height >= 1 && height <= math.MaxInt32) {
		return nil, fmt.Errorf("%w: svg has no usable size, it needs a viewBox or a width and height", errs.ErrInvalidArgument)
	}
	return &svgSource{icon: icon, size: image.Pt(int(width), int(height)), stops: stops, limits: limits}, nil
}

type svgSource struct {
	mu     sync.Mutex
	icon   *oksvg.SvgIcon
	size   image.Point
	stops  int64
	limits Limits
}

func (s *svgSource) MediaType() string {
	return svgMediaType
}

func (s *svgSource) Size() image.Point {
	return s.size
}

func (s *svgSource) Render(size image.Point) (image.Image, error) {
	if err := checkSize(size, s.limits); err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rectangle{Max: size})
	if err := s.draw(img); err != nil {
		return nil, err
	}
	return img, nil
}

func (s *svgSource) draw(img *image.RGBA) (err error) {
	size := img.Rect.Size()
	defer func() {
		switch failure := recover(); failure {
		case nil:
		case errSVGBudget:
			err = fmt.Errorf("%w: svg is too complex to draw at %dx%d", errs.ErrInvalidArgument, size.X, size.Y)
		default:
			err = fmt.Errorf("%w: svg cannot be drawn: %v", errs.ErrInvalidArgument, failure)
		}
	}()
	scanner := newMeteredScanner(rasterx.NewScannerGV(size.X, size.Y, img, img.Rect), img.Rect, s.stops)
	dasher := rasterx.NewDasher(size.X, size.Y, scanner)
	box := s.icon.ViewBox
	s.mu.Lock()
	defer s.mu.Unlock()
	s.icon.Transform = strokeScalingTransform(float64(size.X)/box.W, float64(size.Y)/box.H).Translate(-box.X, -box.Y)
	s.icon.Draw(dasher, 1)
	return nil
}

const strokeScalingNudge = 1e-6

func strokeScalingTransform(horizontal, vertical float64) rasterx.Matrix2D {
	if horizontal >= vertical {
		horizontal *= 1 + strokeScalingNudge
	} else {
		vertical *= 1 + strokeScalingNudge
	}
	return rasterx.Identity.Scale(horizontal, vertical)
}
