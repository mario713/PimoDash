package app

import (
	"fmt"

	"github.com/mario713/pimodash/internal/assets"
	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/render"
)

func identifyAsset(data []byte) (assets.Kind, string, error) {
	if mediaType, err := imaging.Identify(data); err == nil {
		return assets.KindImage, mediaType, nil
	}
	if font, err := render.ParseFont(data); err == nil {
		return assets.KindFont, font.MediaType(), nil
	}
	return 0, "", fmt.Errorf("%w: content is neither a supported image nor a font", errs.ErrInvalidArgument)
}

func assetVerifier(limits imaging.Limits) assets.Verifier {
	return func(kind assets.Kind, data []byte) error {
		if kind != assets.KindImage {
			return nil
		}
		_, err := imaging.Load(data, limits)
		return err
	}
}
