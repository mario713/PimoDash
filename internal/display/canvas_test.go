package display

import (
	"context"
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/image/font/gofont/goregular"

	"github.com/mario713/pimodash/internal/assets"
	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/render"
)

func TestDrawingArrivesAtTheDriverInThePanelsInks(t *testing.T) {
	h := newHarness(t, panel(t, inky.ModelImpression73Spectra), false, func(c *Config) { c.Border = inky.InkBlack })
	h.run()

	require.NoError(t, h.manager.Clear(context.Background(), render.Paint{Ink: inky.InkYellow}))
	marked := image.Rect(100, 50, 300, 200)
	require.NoError(t, h.manager.Draw(context.Background(), []render.Op{inkRect(marked, inky.InkRed)}, false))

	result, err := h.manager.Refresh(context.Background(), RefreshRequest{Speed: inky.SpeedMedium, Wait: true})
	require.NoError(t, err)
	require.Equal(t, RefreshResult{RefreshID: 1, State: StateCompleted}, result)

	shows := h.driver.shown()
	require.Len(t, shows, 1)
	frame := shows[0].frame
	require.Equal(t, h.spec.Bounds(), frame.Rect)
	require.Equal(t, h.spec.NominalPalette(), frame.Palette)
	require.Equal(t, inky.ShowOptions{Speed: inky.SpeedMedium, Border: inky.InkBlack}, shows[0].options)
	for y := range h.spec.Height {
		for x := range h.spec.Width {
			want := inky.InkYellow
			if image.Pt(x, y).In(marked) {
				want = inky.InkRed
			}
			if got := h.ink(frame, x, y); got != want {
				require.FailNow(t, "wrong ink", "pixel (%d,%d) is %s, want %s", x, y, got, want)
			}
		}
	}
}

func TestAbandonedDrawingIsNotApplied(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false)
	require.NoError(t, h.manager.Clear(context.Background(), render.Paint{Ink: inky.InkGreen}))
	before, err := h.manager.Preview(RenderOptions{})
	require.NoError(t, err)

	abandoned, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, h.manager.Clear(abandoned, render.Paint{Ink: inky.InkRed}), context.Canceled)
	err = h.manager.Draw(abandoned, []render.Op{inkRect(image.Rect(0, 0, 20, 20), inky.InkRed)}, false)
	require.ErrorIs(t, err, context.Canceled)
	_, err = h.manager.ShowImage(abandoned, ShowImageRequest{
		Source:     render.ImageRef{Data: solidPNG(t, image.Pt(8, 8), color.RGBA{R: 255, A: 255})},
		Fit:        imaging.FitContain,
		Background: render.Paint{Ink: inky.InkWhite},
		Speed:      inky.SpeedNormal,
	})
	require.ErrorIs(t, err, context.Canceled)
	_, err = h.manager.Refresh(abandoned, RefreshRequest{Speed: inky.SpeedNormal})
	require.ErrorIs(t, err, context.Canceled)

	after, err := h.manager.Preview(RenderOptions{})
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.Zero(t, h.manager.State().LastRefreshID)
	require.False(t, h.manager.State().RefreshPending)
}

func TestDrawingGivenUpDuringItsLastOperationIsNotApplied(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false)
	h.assets.put("sky", assets.KindImage, solidPNG(t, image.Pt(8, 8), h.nominal(inky.InkBlue)))
	require.NoError(t, h.manager.Clear(context.Background(), render.Paint{Ink: inky.InkGreen}))
	before := h.preview(RenderOptions{})

	ctx, cancel := context.WithCancel(context.Background())
	h.assets.beforeRead = cancel
	err := h.manager.Draw(ctx, []render.Op{render.Image{Source: render.ImageRef{AssetID: "sky"}, Fit: imaging.FitStretch}}, false)
	require.ErrorIs(t, err, context.Canceled)

	ctx, cancel = context.WithCancel(context.Background())
	h.assets.beforeRead = cancel
	_, err = h.manager.ShowImage(ctx, ShowImageRequest{
		Source:     render.ImageRef{AssetID: "sky"},
		Fit:        imaging.FitStretch,
		Background: render.Paint{Ink: inky.InkWhite},
		Speed:      inky.SpeedNormal,
	})
	require.ErrorIs(t, err, context.Canceled)

	require.Equal(t, before, h.preview(RenderOptions{}))
	require.False(t, h.manager.State().RefreshPending)
}

func TestFailedDrawAndClearLeaveTheCanvasAlone(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false)
	require.NoError(t, h.manager.Clear(context.Background(), render.Paint{Ink: inky.InkGreen}))

	err := h.manager.Draw(context.Background(), []render.Op{
		inkRect(image.Rect(0, 0, 20, 20), inky.InkRed),
		render.Text{
			Text: "x", Font: render.FontRef{AssetID: "absent"}, Size: 12, Paint: render.Paint{Ink: inky.InkBlack},
			HAlign: render.HAlignLeft, VAlign: render.VAlignTop, LineSpacing: 1,
		},
	}, false)
	require.ErrorIs(t, err, errs.ErrNotFound)
	h.requireUniform(h.preview(RenderOptions{}), inky.InkGreen)

	err = h.manager.Draw(context.Background(), []render.Op{render.Rect{Bounds: image.Rect(0, 0, 5, 5)}}, false)
	require.ErrorIs(t, err, errs.ErrInvalidArgument)

	err = h.manager.Clear(context.Background(), render.Paint{Ink: inky.InkOrange})
	require.ErrorIs(t, err, errs.ErrFailedPrecondition)
	h.requireUniform(h.preview(RenderOptions{}), inky.InkGreen)

	require.NoError(t, h.manager.Clear(context.Background(), render.Paint{RGB: color.RGBA{}}))
	h.requireUniform(h.preview(RenderOptions{}), inky.InkBlack)
	h.expectQuiet()
}

func TestDrawUsesStoredFontsAndImages(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false)
	h.assets.put("go-regular", assets.KindFont, goregular.TTF)
	h.assets.put("tile", assets.KindImage, solidPNG(t, image.Pt(8, 8), h.nominal(inky.InkBlue)))

	tile := image.Rect(60, 30, 68, 38)
	require.NoError(t, h.manager.Draw(context.Background(), []render.Op{
		render.Text{
			Text: "Hi", Position: image.Pt(2, 2), Font: render.FontRef{AssetID: "go-regular"}, Size: 30,
			Paint: render.Paint{Ink: inky.InkRed}, HAlign: render.HAlignLeft, VAlign: render.VAlignTop, LineSpacing: 1,
		},
		render.Image{Source: render.ImageRef{AssetID: "tile"}, Dest: &tile, Fit: imaging.FitStretch},
	}, false))

	canvas := h.preview(RenderOptions{})
	red := 0
	for y := range 40 {
		for x := range 50 {
			if h.ink(canvas, x, y) == inky.InkRed {
				red++
			}
		}
	}
	require.Greater(t, red, 50)
	require.Equal(t, inky.InkBlue, h.ink(canvas, 60, 30))
	require.Equal(t, inky.InkBlue, h.ink(canvas, 67, 37))
	require.Equal(t, inky.InkWhite, h.ink(canvas, 68, 38))
	require.Equal(t, inky.InkWhite, h.ink(canvas, 59, 30))
}

func TestRotatedCanvasIsTurnedForThePanel(t *testing.T) {
	orientation := imaging.Orientation{Rotation: 90}
	h := newHarness(t, compactSpectra(t), false, func(c *Config) { c.Orientation = orientation })
	h.run()
	canvasSize := image.Pt(48, 80)
	require.Equal(t, canvasSize, h.manager.State().CanvasSize)

	mark := image.Rect(0, 0, 10, 5)
	require.NoError(t, h.manager.Draw(context.Background(), []render.Op{inkRect(mark, inky.InkBlue)}, false))
	region := image.Rect(0, 0, 12, 8)
	_, err := h.manager.Refresh(context.Background(), RefreshRequest{Region: &region, Speed: inky.SpeedFast, Wait: true})
	require.NoError(t, err)

	upright := image.NewPaletted(image.Rectangle{Max: canvasSize}, h.spec.NominalPalette())
	white, _ := h.spec.InkIndex(inky.InkWhite)
	blue, _ := h.spec.InkIndex(inky.InkBlue)
	for y := range canvasSize.Y {
		for x := range canvasSize.X {
			index := white
			if image.Pt(x, y).In(mark) {
				index = blue
			}
			upright.SetColorIndex(x, y, index)
		}
	}

	shows := h.driver.shown()
	require.Len(t, shows, 1)
	require.Equal(t, h.spec.Bounds(), shows[0].frame.Rect)
	require.Equal(t, imaging.ToNative(upright, orientation).Pix, shows[0].frame.Pix)
	require.Equal(t, inky.InkBlue, h.ink(shows[0].frame, 0, 47))
	require.Equal(t, inky.InkBlue, h.ink(shows[0].frame, 4, 38))
	require.Equal(t, inky.InkWhite, h.ink(shows[0].frame, 5, 47))
	require.Equal(t, inky.InkWhite, h.ink(shows[0].frame, 0, 37))
	want := imaging.NativeRegion(region, canvasSize, orientation)
	require.Equal(t, image.Rect(0, 36, 8, 48), want)
	require.Equal(t, &want, shows[0].options.Region)

	canvas := h.preview(RenderOptions{})
	require.Equal(t, image.Rectangle{Max: canvasSize}, canvas.Rect)
	require.Equal(t, upright.Pix, canvas.Pix)
}

func TestSetOrientation(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false)
	h.run()
	require.NoError(t, h.manager.Draw(context.Background(), []render.Op{inkRect(image.Rect(0, 0, 4, 4), inky.InkRed)}, false))

	size, err := h.manager.SetOrientation(imaging.Orientation{})
	require.NoError(t, err)
	require.Equal(t, image.Pt(80, 48), size)
	require.Equal(t, inky.InkRed, h.ink(h.preview(RenderOptions{}), 0, 0))

	_, err = h.manager.SetOrientation(imaging.Orientation{Rotation: 30})
	require.ErrorIs(t, err, errs.ErrInvalidArgument)
	require.Equal(t, imaging.Orientation{}, h.manager.State().Orientation)
	require.Equal(t, inky.InkRed, h.ink(h.preview(RenderOptions{}), 0, 0))

	mirrored := imaging.Orientation{FlipHorizontal: true}
	size, err = h.manager.SetOrientation(mirrored)
	require.NoError(t, err)
	require.Equal(t, image.Pt(80, 48), size)
	require.Equal(t, mirrored, h.manager.State().Orientation)
	h.requireUniform(h.preview(RenderOptions{}), inky.InkWhite)

	require.NoError(t, h.manager.Draw(context.Background(), []render.Op{inkRect(image.Rect(0, 0, 4, 4), inky.InkGreen)}, false))
	_, err = h.manager.Refresh(context.Background(), RefreshRequest{Speed: inky.SpeedNormal, Wait: true})
	require.NoError(t, err)
	frame := h.driver.shown()[0].frame
	require.Equal(t, inky.InkGreen, h.ink(frame, 79, 0))
	require.Equal(t, inky.InkGreen, h.ink(frame, 76, 3))
	require.Equal(t, inky.InkWhite, h.ink(frame, 75, 3))
	require.Equal(t, inky.InkWhite, h.ink(frame, 0, 0))

	turned := imaging.Orientation{Rotation: 270, FlipVertical: true}
	size, err = h.manager.SetOrientation(turned)
	require.NoError(t, err)
	require.Equal(t, image.Pt(48, 80), size)
	state := h.manager.State()
	require.Equal(t, turned, state.Orientation)
	require.Equal(t, image.Pt(48, 80), state.CanvasSize)
	canvas := h.preview(RenderOptions{})
	require.Equal(t, image.Rect(0, 0, 48, 80), canvas.Rect)
	h.requireUniform(canvas, inky.InkWhite)
}

func TestSetBorderAppliesToLaterRefreshes(t *testing.T) {
	h := newHarness(t, compactSpectra(t), true)
	h.run()

	h.refresh(RefreshRequest{Speed: inky.SpeedNormal})
	h.entered()
	h.refresh(RefreshRequest{Speed: inky.SpeedNormal})
	require.NoError(t, h.manager.SetBorder(inky.InkRed))
	require.Equal(t, inky.InkRed, h.manager.State().Border)

	err := h.manager.SetBorder(inky.InkOrange)
	require.ErrorIs(t, err, errs.ErrFailedPrecondition)
	require.ErrorIs(t, h.manager.SetBorder(0), errs.ErrFailedPrecondition)
	require.Equal(t, inky.InkRed, h.manager.State().Border)

	h.release(nil)
	h.entered()
	h.release(nil)
	result, err := h.manager.Refresh(context.Background(), RefreshRequest{Speed: inky.SpeedNormal})
	require.NoError(t, err)
	require.Equal(t, uint64(3), result.RefreshID)
	h.entered()
	h.release(nil)

	shows := h.driver.shown()
	require.Len(t, shows, 3)
	require.Equal(t, inky.InkWhite, shows[0].options.Border)
	require.Equal(t, inky.InkWhite, shows[1].options.Border)
	require.Equal(t, inky.InkRed, shows[2].options.Border)
}

func TestShowImageReplacesTheCanvasAndRefreshes(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false)
	h.assets.put("sky", assets.KindImage, solidPNG(t, image.Pt(20, 10), h.nominal(inky.InkBlue)))
	h.run()
	require.NoError(t, h.manager.Draw(context.Background(), []render.Op{inkRect(image.Rect(0, 0, 80, 48), inky.InkRed)}, false))

	result, err := h.manager.ShowImage(context.Background(), ShowImageRequest{
		Source:     render.ImageRef{AssetID: "sky"},
		Fit:        imaging.FitNone,
		Background: render.Paint{Ink: inky.InkYellow},
		Speed:      inky.SpeedFast,
		Wait:       true,
	})
	require.NoError(t, err)
	require.Equal(t, RefreshResult{RefreshID: 1, State: StateCompleted}, result)

	shows := h.driver.shown()
	require.Len(t, shows, 1)
	require.Equal(t, inky.ShowOptions{Speed: inky.SpeedFast, Border: inky.InkWhite}, shows[0].options)
	placed := image.Rect(30, 19, 50, 29)
	for y := range h.spec.Height {
		for x := range h.spec.Width {
			want := inky.InkYellow
			if image.Pt(x, y).In(placed) {
				want = inky.InkBlue
			}
			require.Equal(t, want, h.ink(shows[0].frame, x, y), "pixel (%d,%d)", x, y)
		}
	}
	require.Equal(t, shows[0].frame.Pix, h.preview(RenderOptions{}).Pix)

	result, err = h.manager.ShowImage(context.Background(), ShowImageRequest{
		Source:     render.ImageRef{Data: solidPNG(t, image.Pt(3, 3), h.nominal(inky.InkGreen))},
		Fit:        imaging.FitStretch,
		Background: render.Paint{Ink: inky.InkWhite},
		Speed:      inky.SpeedNormal,
	})
	require.NoError(t, err)
	require.Equal(t, RefreshResult{RefreshID: 2, State: StateQueued}, result)
	h.expect(StateQueued, 1)
	h.expect(StateStarted, 1)
	h.expect(StateCompleted, 1)
	h.expect(StateQueued, 2)
	h.expect(StateStarted, 2)
	h.expect(StateCompleted, 2)
	shows = h.driver.shown()
	require.Len(t, shows, 2)
	require.Nil(t, shows[1].options.Region)
	h.requireUniform(shows[1].frame, inky.InkGreen)
	h.requireUniform(h.preview(RenderOptions{}), inky.InkGreen)
}

func TestShowImageHonoursRenderOptions(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false)
	h.run()
	grey := solidPNG(t, image.Pt(4, 4), color.RGBA{R: 0x80, G: 0x80, B: 0x80, A: 0xFF})

	_, err := h.manager.ShowImage(context.Background(), ShowImageRequest{
		Source: render.ImageRef{Data: grey}, Fit: imaging.FitCover, Speed: inky.SpeedNormal, Wait: true,
		Render: RenderOptions{Dither: imaging.DitherNone},
	})
	require.NoError(t, err)
	_, err = h.manager.ShowImage(context.Background(), ShowImageRequest{
		Source: render.ImageRef{Data: grey}, Fit: imaging.FitCover, Speed: inky.SpeedNormal, Wait: true,
	})
	require.NoError(t, err)

	shows := h.driver.shown()
	require.Len(t, shows, 2)
	require.Len(t, inksUsed(shows[0].frame), 1)
	require.Greater(t, len(inksUsed(shows[1].frame)), 1)
}

func inksUsed(frame *image.Paletted) map[uint8]bool {
	used := map[uint8]bool{}
	for _, index := range frame.Pix {
		used[index] = true
	}
	return used
}

func TestShowImageFailuresLeaveCanvasAndQueueUntouched(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false, func(c *Config) { c.MaxImagePixels = 400 })
	h.assets.put("go-regular", assets.KindFont, goregular.TTF)
	require.NoError(t, h.manager.Clear(context.Background(), render.Paint{Ink: inky.InkRed}))
	valid := solidPNG(t, image.Pt(4, 4), color.RGBA{A: 0xFF})
	negative, notANumber := -0.5, math.NaN()

	cases := map[string]struct {
		request ShowImageRequest
		want    error
	}{
		"undecodable bytes": {
			request: ShowImageRequest{Source: render.ImageRef{Data: []byte("not an image")}, Fit: imaging.FitContain, Speed: inky.SpeedNormal},
			want:    errs.ErrInvalidArgument,
		},
		"missing asset": {
			request: ShowImageRequest{Source: render.ImageRef{AssetID: "absent"}, Fit: imaging.FitContain, Speed: inky.SpeedNormal},
			want:    errs.ErrNotFound,
		},
		"asset is a font": {
			request: ShowImageRequest{Source: render.ImageRef{AssetID: "go-regular"}, Fit: imaging.FitContain, Speed: inky.SpeedNormal},
			want:    errs.ErrInvalidArgument,
		},
		"image above the pixel limit": {
			request: ShowImageRequest{Source: render.ImageRef{Data: solidPNG(t, image.Pt(21, 20), color.RGBA{A: 0xFF})}, Fit: imaging.FitContain, Speed: inky.SpeedNormal},
			want:    errs.ErrInvalidArgument,
		},
		"unknown fit": {
			request: ShowImageRequest{Source: render.ImageRef{Data: valid}, Fit: imaging.FitNone + 1, Speed: inky.SpeedNormal},
			want:    errs.ErrInvalidArgument,
		},
		"background ink not on the panel": {
			request: ShowImageRequest{Source: render.ImageRef{Data: valid}, Fit: imaging.FitContain, Speed: inky.SpeedNormal, Background: render.Paint{Ink: inky.InkOrange}},
			want:    errs.ErrFailedPrecondition,
		},
		"unset speed": {
			request: ShowImageRequest{Source: render.ImageRef{Data: valid}, Fit: imaging.FitContain},
			want:    errs.ErrFailedPrecondition,
		},
		"unknown dither": {
			request: ShowImageRequest{Source: render.ImageRef{Data: valid}, Fit: imaging.FitContain, Speed: inky.SpeedNormal, Render: RenderOptions{Dither: 77}},
			want:    errs.ErrInvalidArgument,
		},
		"negative saturation": {
			request: ShowImageRequest{Source: render.ImageRef{Data: valid}, Fit: imaging.FitContain, Speed: inky.SpeedNormal, Render: RenderOptions{Saturation: &negative}},
			want:    errs.ErrInvalidArgument,
		},
		"saturation not a number": {
			request: ShowImageRequest{Source: render.ImageRef{Data: valid}, Fit: imaging.FitContain, Speed: inky.SpeedNormal, Render: RenderOptions{Saturation: &notANumber}},
			want:    errs.ErrInvalidArgument,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			tc.request.Wait = true
			result, err := h.manager.ShowImage(context.Background(), tc.request)
			require.ErrorIs(t, err, tc.want)
			require.Zero(t, result)
			h.expectQuiet()
			require.False(t, h.manager.State().RefreshPending)
			h.requireUniform(h.preview(RenderOptions{}), inky.InkRed)
		})
	}
}

func TestShowImageFitsTheCanvasThatExistsWhenItLands(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false)
	h.assets.put("sky", assets.KindImage, solidPNG(t, image.Pt(8, 8), h.nominal(inky.InkBlue)))
	h.run()

	turned := imaging.Orientation{Rotation: 90}
	h.assets.beforeRead = func() {
		_, err := h.manager.SetOrientation(turned)
		require.NoError(t, err)
	}
	result, err := h.manager.ShowImage(context.Background(), ShowImageRequest{
		Source:     render.ImageRef{AssetID: "sky"},
		Fit:        imaging.FitContain,
		Background: render.Paint{Ink: inky.InkYellow},
		Speed:      inky.SpeedNormal,
		Wait:       true,
	})
	require.NoError(t, err)
	require.Equal(t, StateCompleted, result.State)

	canvas := h.preview(RenderOptions{})
	require.Equal(t, image.Rect(0, 0, 48, 80), canvas.Rect)
	square := image.Rect(0, 16, 48, 64)
	for y := range 80 {
		for x := range 48 {
			want := inky.InkYellow
			if image.Pt(x, y).In(square) {
				want = inky.InkBlue
			}
			require.Equal(t, want, h.ink(canvas, x, y), "pixel (%d,%d)", x, y)
		}
	}
	shows := h.driver.shown()
	require.Len(t, shows, 1)
	require.Equal(t, imaging.ToNative(canvas, turned).Pix, shows[0].frame.Pix)
}

func TestShowImageThatLosesItsSourceWhileTheCanvasIsTurnedChangesNothing(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false)
	h.assets.put("sky", assets.KindImage, solidPNG(t, image.Pt(8, 8), h.nominal(inky.InkBlue)))

	h.assets.beforeRead = func() {
		_, err := h.manager.SetOrientation(imaging.Orientation{Rotation: 90})
		require.NoError(t, err)
		require.NoError(t, h.manager.Clear(context.Background(), render.Paint{Ink: inky.InkRed}))
		h.assets.remove("sky")
	}
	result, err := h.manager.ShowImage(context.Background(), ShowImageRequest{
		Source: render.ImageRef{AssetID: "sky"},
		Fit:    imaging.FitContain,
		Speed:  inky.SpeedNormal,
		Wait:   true,
	})
	require.ErrorIs(t, err, errs.ErrNotFound)
	require.Zero(t, result)
	h.expectQuiet()
	require.False(t, h.manager.State().RefreshPending)
	canvas := h.preview(RenderOptions{})
	require.Equal(t, image.Rect(0, 0, 48, 80), canvas.Rect)
	h.requireUniform(canvas, inky.InkRed)
}

func TestShowImageThatLandsAfterShutdownIsRejected(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false)
	h.assets.put("sky", assets.KindImage, solidPNG(t, image.Pt(8, 8), h.nominal(inky.InkBlue)))
	h.run()

	h.assets.beforeRead = h.shutdown
	result, err := h.manager.ShowImage(context.Background(), ShowImageRequest{
		Source: render.ImageRef{AssetID: "sky"},
		Fit:    imaging.FitContain,
		Speed:  inky.SpeedNormal,
	})
	require.ErrorIs(t, err, errs.ErrUnavailable)
	require.Zero(t, result)
	h.expectClosed()
	require.Empty(t, h.driver.shown())
	h.requireUniform(h.preview(RenderOptions{}), inky.InkWhite)
}

func TestPreviewShowsTheCanvasInItsOwnOrientation(t *testing.T) {
	orientation := imaging.Orientation{Rotation: 180, FlipVertical: true}
	h := newHarness(t, compactSevenColour(t), false, func(c *Config) { c.Orientation = orientation })
	h.run()
	require.NoError(t, h.manager.Draw(context.Background(), []render.Op{
		inkRect(image.Rect(0, 0, 6, 3), inky.InkOrange),
		render.Rect{Bounds: image.Rect(20, 10, 60, 40), Fill: &render.Paint{RGB: color.RGBA{R: 0x80, G: 0x80, B: 0x80}}},
	}, false))

	preview, err := h.manager.Preview(RenderOptions{})
	require.NoError(t, err)
	require.Equal(t, image.Pt(80, 48), preview.Size)
	dithered := h.preview(RenderOptions{})
	require.Equal(t, h.spec.NominalPalette(), dithered.Palette)
	require.Equal(t, inky.InkOrange, h.ink(dithered, 0, 0))
	require.Equal(t, inky.InkOrange, h.ink(dithered, 5, 2))
	require.Equal(t, inky.InkWhite, h.ink(dithered, 6, 3))
	require.Equal(t, inky.InkWhite, h.ink(dithered, 79, 47))
	grey := image.Rect(20, 10, 60, 40)

	flat := h.preview(RenderOptions{Dither: imaging.DitherNone})
	require.Len(t, inksUsedIn(flat, grey), 1)
	require.Greater(t, len(inksUsedIn(dithered, grey)), 1)

	dull, vivid := 0.0, 1.0
	require.NotEqual(t,
		h.preview(RenderOptions{Saturation: &dull}).Pix,
		h.preview(RenderOptions{Saturation: &vivid}).Pix,
	)

	for name, opts := range map[string]RenderOptions{
		"unknown dither":       {Dither: 9},
		"saturation above one": {Saturation: func() *float64 { v := 1.5; return &v }()},
	} {
		_, err := h.manager.Preview(opts)
		require.ErrorIs(t, err, errs.ErrInvalidArgument, name)
	}

	require.Empty(t, h.driver.shown())
	h.expectQuiet()
	require.Zero(t, h.manager.State().LastRefreshID)
}

func inksUsedIn(frame *image.Paletted, area image.Rectangle) map[uint8]bool {
	used := map[uint8]bool{}
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			used[frame.ColorIndexAt(x, y)] = true
		}
	}
	return used
}
