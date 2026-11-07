package imaging

import (
	"bytes"
	"errors"
	"fmt"
	"image"

	"github.com/mario713/pimodash/internal/errs"
)

func Identify(data []byte) (string, error) {
	_, format, err := image.DecodeConfig(bytes.NewReader(data))
	if errors.Is(err, image.ErrFormat) {
		if hasSVGRoot(data) {
			return svgMediaType, nil
		}
		return "", fmt.Errorf("%w: unrecognised image format", errs.ErrInvalidArgument)
	}
	if err != nil {
		return "", fmt.Errorf("%w: read %s header: %v", errs.ErrInvalidArgument, format, err)
	}
	mediaType, ok := rasterMediaType(format)
	if !ok {
		return "", fmt.Errorf("%w: unsupported image format %q", errs.ErrInvalidArgument, format)
	}
	return mediaType, nil
}
