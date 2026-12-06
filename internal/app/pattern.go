package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"

	"github.com/mario713/pimodash/internal/config"
	"github.com/mario713/pimodash/internal/inky"
)

func ShowTestPattern(ctx context.Context, cfg config.Display, logger *slog.Logger) error {
	brd, err := openBoard(cfg, logger)
	if err != nil {
		return err
	}
	logger.Info("drawing one band per ink", "model", brd.Spec.Model, "inks", len(brd.Spec.Palette))
	err = brd.Driver.Show(ctx, inkBands(brd.Spec), inky.ShowOptions{Speed: inky.SpeedNormal, Border: inky.InkWhite})
	if err != nil {
		err = fmt.Errorf("app: show test pattern: %w", err)
	}
	return errors.Join(err, brd.Close())
}

func inkBands(spec inky.Spec) *image.Paletted {
	frame := image.NewPaletted(spec.Bounds(), spec.NominalPalette())
	inks := len(spec.Palette)
	for y := range spec.Height {
		row := frame.Pix[y*frame.Stride : y*frame.Stride+spec.Width]
		for x := range row {
			row[x] = uint8(x * inks / spec.Width)
		}
	}
	return frame
}
