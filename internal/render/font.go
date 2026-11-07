package render

import (
	"bytes"
	"fmt"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"

	"github.com/mario713/pimodash/internal/errs"
)

const (
	mediaTypeTrueType = "font/ttf"
	mediaTypeOpenType = "font/otf"
	postScriptOutline = "OTTO"
)

type Font struct {
	font      *opentype.Font
	mediaType string
}

func ParseFont(data []byte) (*Font, error) {
	return parseFont(bytes.Clone(data))
}

func parseFont(data []byte) (*Font, error) {
	parsed, err := opentype.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%w: parse font: %v", errs.ErrInvalidArgument, err)
	}
	mediaType := mediaTypeTrueType
	if bytes.HasPrefix(data, []byte(postScriptOutline)) {
		mediaType = mediaTypeOpenType
	}
	return &Font{font: parsed, mediaType: mediaType}, nil
}

func Builtin(builtin BuiltinFont) (*Font, error) {
	switch builtin {
	case FontRegular:
		return parseFont(goregular.TTF)
	case FontBold:
		return parseFont(gobold.TTF)
	case FontItalic:
		return parseFont(goitalic.TTF)
	case FontBoldItalic:
		return parseFont(gobolditalic.TTF)
	case FontMono:
		return parseFont(gomono.TTF)
	case FontMonoBold:
		return parseFont(gomonobold.TTF)
	}
	return nil, fmt.Errorf("%w: unknown builtin font %d", errs.ErrInvalidArgument, builtin)
}

func (f *Font) MediaType() string {
	return f.mediaType
}

func (f *Font) face(size float64) (font.Face, error) {
	face, err := opentype.NewFace(f.font, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil, fmt.Errorf("render: create font face: %w", err)
	}
	return face, nil
}
