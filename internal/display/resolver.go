package display

import (
	"fmt"
	"image/color"

	"github.com/mario713/pimodash/internal/assets"
	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/render"
)

type resolver struct {
	spec   inky.Spec
	assets AssetReader
	limits imaging.Limits
}

func (r resolver) Color(p render.Paint) (color.RGBA, error) {
	if p.Ink == 0 {
		return color.RGBA{R: p.RGB.R, G: p.RGB.G, B: p.RGB.B, A: 0xFF}, nil
	}
	index, ok := r.spec.InkIndex(p.Ink)
	if !ok {
		return color.RGBA{}, fmt.Errorf("%w: %s has no %s ink", errs.ErrFailedPrecondition, r.spec.Model, p.Ink)
	}
	return r.spec.Palette[index].Nominal, nil
}

func (r resolver) Font(ref render.FontRef) (*render.Font, error) {
	if ref.AssetID == "" {
		return render.Builtin(ref.Builtin)
	}
	data, err := r.read(ref.AssetID, assets.KindFont, "a font")
	if err != nil {
		return nil, err
	}
	return render.ParseFont(data)
}

func (r resolver) Image(ref render.ImageRef) (imaging.Source, error) {
	data := ref.Data
	if ref.AssetID != "" {
		var err error
		if data, err = r.read(ref.AssetID, assets.KindImage, "an image"); err != nil {
			return nil, err
		}
	}
	return imaging.Load(data, r.limits)
}

func (r resolver) read(id string, kind assets.Kind, description string) ([]byte, error) {
	data, asset, err := r.assets.Read(id)
	if err != nil {
		return nil, fmt.Errorf("display: %w", err)
	}
	if asset.Kind != kind {
		return nil, fmt.Errorf("%w: asset %q is not %s", errs.ErrInvalidArgument, id, description)
	}
	return data, nil
}
