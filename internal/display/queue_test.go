package display

import (
	"context"
	"errors"
	"image"
	"image/color"
	"math"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/assets"
	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/render"
)

func TestRefreshRejectsWhatThePanelCannotDo(t *testing.T) {
	negative, above, notANumber := -0.1, 1.5, math.NaN()
	inside := image.Rect(10, 10, 20, 20)

	cases := map[string]struct {
		sevenColour bool
		request     RefreshRequest
		want        error
	}{
		"unset speed":                {request: RefreshRequest{}, want: errs.ErrFailedPrecondition},
		"unknown speed":              {request: RefreshRequest{Speed: inky.SpeedFast + 1}, want: errs.ErrFailedPrecondition},
		"fast on a seven colour":     {sevenColour: true, request: RefreshRequest{Speed: inky.SpeedFast}, want: errs.ErrFailedPrecondition},
		"region on a seven colour":   {sevenColour: true, request: RefreshRequest{Speed: inky.SpeedNormal, Region: &inside}, want: errs.ErrFailedPrecondition},
		"empty region":               {request: RefreshRequest{Speed: inky.SpeedNormal, Region: &image.Rectangle{Min: image.Pt(5, 5), Max: image.Pt(5, 30)}}, want: errs.ErrInvalidArgument},
		"inverted region":            {request: RefreshRequest{Speed: inky.SpeedNormal, Region: &image.Rectangle{Min: image.Pt(30, 30), Max: image.Pt(10, 10)}}, want: errs.ErrInvalidArgument},
		"region past the right edge": {request: RefreshRequest{Speed: inky.SpeedNormal, Region: &image.Rectangle{Min: image.Pt(70, 10), Max: image.Pt(81, 20)}}, want: errs.ErrInvalidArgument},
		"region past the bottom":     {request: RefreshRequest{Speed: inky.SpeedNormal, Region: &image.Rectangle{Min: image.Pt(0, 40), Max: image.Pt(10, 49)}}, want: errs.ErrInvalidArgument},
		"region before the origin":   {request: RefreshRequest{Speed: inky.SpeedNormal, Region: &image.Rectangle{Min: image.Pt(-1, 0), Max: image.Pt(10, 10)}}, want: errs.ErrInvalidArgument},
		"region outside the canvas":  {request: RefreshRequest{Speed: inky.SpeedNormal, Region: &image.Rectangle{Min: image.Pt(100, 100), Max: image.Pt(110, 110)}}, want: errs.ErrInvalidArgument},
		"unknown dither":             {request: RefreshRequest{Speed: inky.SpeedNormal, Render: RenderOptions{Dither: imaging.DitherNone + 1}}, want: errs.ErrInvalidArgument},
		"negative saturation":        {request: RefreshRequest{Speed: inky.SpeedNormal, Render: RenderOptions{Saturation: &negative}}, want: errs.ErrInvalidArgument},
		"saturation above one":       {request: RefreshRequest{Speed: inky.SpeedNormal, Render: RenderOptions{Saturation: &above}}, want: errs.ErrInvalidArgument},
		"saturation not a number":    {request: RefreshRequest{Speed: inky.SpeedNormal, Render: RenderOptions{Saturation: &notANumber}}, want: errs.ErrInvalidArgument},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			spec := compactSpectra(t)
			if tc.sevenColour {
				spec = compactSevenColour(t)
			}
			h := newHarness(t, spec, false)
			h.run()
			for _, wait := range []bool{false, true} {
				tc.request.Wait = wait
				result, err := h.manager.Refresh(context.Background(), tc.request)
				require.ErrorIs(t, err, tc.want)
				require.Zero(t, result)
			}
			h.shutdown()
			h.expectClosed()
			require.Empty(t, h.driver.shown())
			require.False(t, h.manager.State().RefreshPending)
		})
	}
}

func TestRefreshAcceptsTheWholeCanvasAsARegion(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false)
	h.run()
	whole := image.Rect(0, 0, 80, 48)
	corner := image.Rect(79, 47, 80, 48)

	for _, region := range []image.Rectangle{whole, corner} {
		requested := region
		_, err := h.manager.Refresh(context.Background(), RefreshRequest{Region: &requested, Speed: inky.SpeedNormal, Wait: true})
		require.NoError(t, err)
	}

	shows := h.driver.shown()
	require.Len(t, shows, 2)
	require.Equal(t, &whole, shows[0].options.Region)
	require.Equal(t, &corner, shows[1].options.Region)
}

func TestRefreshShowsTheCanvasAsItWasWhenRequested(t *testing.T) {
	h := newHarness(t, compactSpectra(t), true)
	h.run()
	area := image.Rect(10, 10, 30, 30)

	h.refresh(RefreshRequest{Speed: inky.SpeedNormal})
	h.entered()
	require.NoError(t, h.manager.Draw(context.Background(), []render.Op{inkRect(area, inky.InkRed)}, false))
	h.refresh(RefreshRequest{Speed: inky.SpeedNormal})
	require.NoError(t, h.manager.Draw(context.Background(), []render.Op{inkRect(area, inky.InkBlue)}, false))
	require.NoError(t, h.manager.SetBorder(inky.InkGreen))

	h.release(nil)
	h.entered()
	shows := h.driver.shown()
	require.Len(t, shows, 2)
	h.requireUniform(shows[0].frame, inky.InkWhite)
	require.Equal(t, inky.InkRed, h.ink(shows[1].frame, 10, 10))
	require.Equal(t, inky.InkRed, h.ink(shows[1].frame, 29, 29))
	require.Equal(t, inky.InkWhite, h.ink(shows[1].frame, 30, 30))
	require.Equal(t, inky.InkWhite, shows[1].options.Border)

	waiting := h.refreshing(context.Background(), RefreshRequest{Speed: inky.SpeedNormal, Wait: true})
	h.release(nil)
	h.entered()
	h.release(nil)
	require.Equal(t, call{result: RefreshResult{RefreshID: 3, State: StateCompleted}}, h.returned(waiting))
	shows = h.driver.shown()
	require.Len(t, shows, 3)
	require.Equal(t, inky.InkBlue, h.ink(shows[2].frame, 10, 10))
	require.Equal(t, inky.InkGreen, shows[2].options.Border)
}

func TestPendingRefreshesAreMergedIntoTheNewestOne(t *testing.T) {
	h := newHarness(t, compactSpectra(t), true)
	h.run()
	grey := image.Rect(40, 0, 80, 48)
	require.NoError(t, h.manager.Draw(context.Background(), []render.Op{
		render.Rect{Bounds: grey, Fill: &render.Paint{RGB: color.RGBA{R: 0x80, G: 0x80, B: 0x80}}},
	}, false))

	require.Equal(t, RefreshResult{RefreshID: 1, State: StateQueued}, h.refresh(RefreshRequest{Speed: inky.SpeedNormal}))
	h.expect(StateQueued, 1)
	h.expect(StateStarted, 1)
	h.entered()

	second := h.refreshing(context.Background(), RefreshRequest{
		Region: &image.Rectangle{Min: image.Pt(0, 0), Max: image.Pt(10, 10)},
		Speed:  inky.SpeedMedium,
		Wait:   true,
	})
	h.expect(StateQueued, 2)
	third := h.refreshing(context.Background(), RefreshRequest{
		Region: &image.Rectangle{Min: image.Pt(50, 20), Max: image.Pt(70, 30)},
		Speed:  inky.SpeedFast,
		Render: RenderOptions{Dither: imaging.DitherNone},
		Wait:   true,
	})
	h.expect(StateQueued, 3)
	h.expectSuperseded(2, 3)
	state := h.manager.State()
	require.True(t, state.Refreshing)
	require.True(t, state.RefreshPending)

	h.release(nil)
	h.expect(StateCompleted, 1)
	h.expect(StateStarted, 3)
	h.entered()
	shows := h.driver.shown()
	require.Len(t, shows, 2)
	require.Greater(t, len(inksUsedIn(shows[0].frame, grey)), 1)
	require.Equal(t, inky.ShowOptions{
		Region: &image.Rectangle{Min: image.Pt(0, 0), Max: image.Pt(70, 30)},
		Speed:  inky.SpeedFast,
		Border: inky.InkWhite,
	}, shows[1].options)
	require.Len(t, inksUsedIn(shows[1].frame, grey), 1)

	fourth := h.refreshing(context.Background(), RefreshRequest{
		Region: &image.Rectangle{Min: image.Pt(0, 0), Max: image.Pt(5, 5)},
		Speed:  inky.SpeedFast,
		Wait:   true,
	})
	h.expect(StateQueued, 4)
	require.Equal(t, RefreshResult{RefreshID: 5, State: StateQueued}, h.refresh(RefreshRequest{Speed: inky.SpeedMedium}))
	h.expect(StateQueued, 5)
	h.expectSuperseded(4, 5)
	sixth := h.refreshing(context.Background(), RefreshRequest{
		Region: &image.Rectangle{Min: image.Pt(20, 20), Max: image.Pt(25, 25)},
		Speed:  inky.SpeedNormal,
		Wait:   true,
	})
	h.expect(StateQueued, 6)
	h.expectSuperseded(5, 6)

	h.release(nil)
	h.expect(StateCompleted, 3)
	require.Equal(t, call{result: RefreshResult{RefreshID: 3, State: StateCompleted}}, h.returned(second))
	require.Equal(t, call{result: RefreshResult{RefreshID: 3, State: StateCompleted}}, h.returned(third))

	h.expect(StateStarted, 6)
	h.entered()
	shows = h.driver.shown()
	require.Len(t, shows, 3)
	require.Equal(t, inky.ShowOptions{Speed: inky.SpeedNormal, Border: inky.InkWhite}, shows[2].options)
	h.release(nil)
	h.expect(StateCompleted, 6)
	require.Equal(t, call{result: RefreshResult{RefreshID: 6, State: StateCompleted}}, h.returned(fourth))
	require.Equal(t, call{result: RefreshResult{RefreshID: 6, State: StateCompleted}}, h.returned(sixth))

	h.expectQuiet()
	require.Equal(t, uint64(6), h.manager.State().LastRefreshID)
}

func TestPendingPartialRefreshBecomesFullWhenTheCanvasWasTurned(t *testing.T) {
	h := newHarness(t, compactSpectra(t), true)
	h.run()
	region := image.Rect(0, 0, 10, 10)

	h.refresh(RefreshRequest{Speed: inky.SpeedNormal})
	h.entered()
	h.refresh(RefreshRequest{Region: &region, Speed: inky.SpeedNormal})
	turned := imaging.Orientation{Rotation: 180}
	_, err := h.manager.SetOrientation(turned)
	require.NoError(t, err)
	require.NoError(t, h.manager.Draw(context.Background(), []render.Op{inkRect(image.Rect(0, 0, 2, 2), inky.InkRed)}, false))
	h.refresh(RefreshRequest{Region: &region, Speed: inky.SpeedNormal})

	h.release(nil)
	h.entered()
	shows := h.driver.shown()
	require.Len(t, shows, 2)
	require.Nil(t, shows[1].options.Region)
	require.Equal(t, inky.InkRed, h.ink(shows[1].frame, 79, 47))
	require.Equal(t, inky.InkWhite, h.ink(shows[1].frame, 0, 0))

	h.refresh(RefreshRequest{Region: &region, Speed: inky.SpeedNormal})
	region = image.Rect(40, 40, 41, 41)
	h.release(nil)
	h.entered()
	shows = h.driver.shown()
	require.Len(t, shows, 3)
	require.Equal(t, &image.Rectangle{Min: image.Pt(70, 38), Max: image.Pt(80, 48)}, shows[2].options.Region)
	h.release(nil)
}

func TestFailedRefreshIsReportedAndTheQueueGoesOn(t *testing.T) {
	h := newHarness(t, compactSpectra(t), true)
	h.run()

	first := h.refreshing(context.Background(), RefreshRequest{Speed: inky.SpeedNormal, Wait: true})
	h.expect(StateQueued, 1)
	h.expect(StateStarted, 1)
	h.entered()
	h.release(nil)
	h.expect(StateCompleted, 1)
	require.NoError(t, h.returned(first).err)

	second := h.refreshing(context.Background(), RefreshRequest{Speed: inky.SpeedNormal, Wait: true})
	h.expect(StateQueued, 2)
	h.expect(StateStarted, 2)
	h.entered()
	third := h.refreshing(context.Background(), RefreshRequest{Speed: inky.SpeedNormal, Wait: true})
	h.expect(StateQueued, 3)
	h.release(errors.New("the ribbon cable fell out"))

	failed := h.expect(StateFailed, 2)
	require.Equal(t, "the ribbon cable fell out", failed.Error)
	require.Zero(t, failed.SupersededBy)
	outcome := h.returned(second)
	require.ErrorIs(t, outcome.err, errs.ErrUnavailable)
	require.ErrorContains(t, outcome.err, "refresh 2 failed")
	require.ErrorContains(t, outcome.err, "the ribbon cable fell out")
	require.Zero(t, outcome.result)

	h.expect(StateStarted, 3)
	h.entered()
	state := h.manager.State()
	require.Equal(t, uint64(1), state.LastRefreshID)
	require.True(t, state.Refreshing)
	h.release(nil)
	completed := h.expect(StateCompleted, 3)
	require.Empty(t, completed.Error)
	require.Equal(t, call{result: RefreshResult{RefreshID: 3, State: StateCompleted}}, h.returned(third))
	require.Equal(t, uint64(3), h.manager.State().LastRefreshID)
}

func TestRefreshThatCannotBeTurnedIntoInksFailsBeforeTheDriver(t *testing.T) {
	spec := compactSpectra(t)
	spec.Palette = slices.DeleteFunc(slices.Clone(spec.Palette), func(c inky.InkColor) bool { return c.Ink == inky.InkBlack })
	h := newHarness(t, spec, false)
	h.run()

	result, err := h.manager.Refresh(context.Background(), RefreshRequest{Speed: inky.SpeedNormal, Wait: true})
	require.ErrorIs(t, err, errs.ErrUnavailable)
	require.Zero(t, result)
	h.expect(StateQueued, 1)
	h.expect(StateStarted, 1)
	failed := h.expect(StateFailed, 1)
	require.NotEmpty(t, failed.Error)
	require.Zero(t, failed.Duration)
	require.Empty(t, h.driver.shown())
	state := h.manager.State()
	require.False(t, state.Refreshing)
	require.Zero(t, state.LastRefreshID)
	require.True(t, state.LastRefreshTime.IsZero())

	preview, err := h.manager.Preview(RenderOptions{})
	require.Error(t, err)
	require.Zero(t, preview)
}

func TestWaitingStopsWithTheCallersContextAndTheRefreshGoesOn(t *testing.T) {
	h := newHarness(t, compactSpectra(t), true)
	h.run()

	ctx, cancel := context.WithCancel(context.Background())
	running := h.refreshing(ctx, RefreshRequest{Speed: inky.SpeedNormal, Wait: true})
	h.expect(StateQueued, 1)
	h.expect(StateStarted, 1)
	h.entered()
	queued := h.refreshing(ctx, RefreshRequest{Speed: inky.SpeedNormal, Wait: true})
	h.expect(StateQueued, 2)

	cancel()
	for _, waiting := range []<-chan call{running, queued} {
		outcome := h.returned(waiting)
		require.ErrorIs(t, outcome.err, context.Canceled)
		require.NotErrorIs(t, outcome.err, errs.ErrUnavailable)
		require.Zero(t, outcome.result)
	}
	require.NoError(t, h.driver.shown()[0].ctx.Err())

	h.release(nil)
	h.expect(StateCompleted, 1)
	h.expect(StateStarted, 2)
	h.entered()
	h.release(nil)
	h.expect(StateCompleted, 2)
	require.Equal(t, uint64(2), h.manager.State().LastRefreshID)

	picture := ShowImageRequest{
		Source: render.ImageRef{Data: solidPNG(t, image.Pt(2, 2), color.RGBA{A: 0xFF})},
		Fit:    imaging.FitContain, Speed: inky.SpeedNormal, Wait: true,
	}
	watching, leave := context.WithCancel(context.Background())
	shown := make(chan call, 1)
	go func() {
		result, err := h.manager.ShowImage(watching, picture)
		shown <- call{result: result, err: err}
	}()
	h.expect(StateQueued, 3)
	h.expect(StateStarted, 3)
	h.entered()
	leave()
	require.ErrorIs(t, h.returned(shown).err, context.Canceled)
	h.release(nil)
	h.expect(StateCompleted, 3)

	expired, expire := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer expire()
	_, err := h.manager.ShowImage(expired, picture)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	h.expectQuiet()
	require.Equal(t, uint64(3), h.manager.State().LastRefreshID)
}

func TestRefreshesKeepTheirDistance(t *testing.T) {
	const interval = 60 * time.Millisecond
	h := newHarness(t, compactSpectra(t), false, func(c *Config) { c.MinRefreshInterval = interval })
	h.run()

	for range 3 {
		_, err := h.manager.Refresh(context.Background(), RefreshRequest{Speed: inky.SpeedNormal, Wait: true})
		require.NoError(t, err)
	}

	shows := h.driver.shown()
	require.Len(t, shows, 3)
	for i := 1; i < len(shows); i++ {
		require.GreaterOrEqual(t, shows[i].started.Sub(shows[i-1].ended), interval, "refresh %d", i+1)
	}
}

func TestFailedRefreshAlsoHoldsBackTheNextOne(t *testing.T) {
	const interval = 60 * time.Millisecond
	h := newHarness(t, compactSpectra(t), true, func(c *Config) { c.MinRefreshInterval = interval })
	h.run()

	h.refresh(RefreshRequest{Speed: inky.SpeedNormal})
	h.entered()
	h.refresh(RefreshRequest{Speed: inky.SpeedNormal})
	h.release(errors.New("no answer"))
	h.entered()
	h.release(nil)

	shows := h.driver.shown()
	require.Len(t, shows, 2)
	require.GreaterOrEqual(t, shows[1].started.Sub(shows[0].ended), interval)
}

func TestRefreshWaitingOutThePauseCanStillBeReplacedAndShutdownDoesNotWait(t *testing.T) {
	h := newHarness(t, compactSpectra(t), true, func(c *Config) { c.MinRefreshInterval = time.Hour })
	h.run()

	h.refresh(RefreshRequest{Speed: inky.SpeedNormal})
	h.expect(StateQueued, 1)
	h.expect(StateStarted, 1)
	h.entered()
	h.release(nil)
	h.expect(StateCompleted, 1)

	second := h.refreshing(context.Background(), RefreshRequest{Speed: inky.SpeedNormal, Wait: true})
	h.expect(StateQueued, 2)
	third := h.refreshing(context.Background(), RefreshRequest{Speed: inky.SpeedNormal, Wait: true})
	h.expect(StateQueued, 3)
	h.expectSuperseded(2, 3)
	state := h.manager.State()
	require.False(t, state.Refreshing)
	require.True(t, state.RefreshPending)

	h.shutdown()
	failed := h.expect(StateFailed, 3)
	require.Contains(t, failed.Error, "shut down")
	h.expectClosed()
	for _, waiting := range []<-chan call{second, third} {
		outcome := h.returned(waiting)
		require.ErrorIs(t, outcome.err, errs.ErrUnavailable)
		require.ErrorContains(t, outcome.err, "refresh 3 failed")
	}
	require.Len(t, h.driver.shown(), 1)
}

func TestRefreshQueuedBeforeRunIsShownOnceItRuns(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false)
	require.NoError(t, h.manager.Clear(context.Background(), render.Paint{Ink: inky.InkBlue}))
	h.refresh(RefreshRequest{Speed: inky.SpeedNormal})
	h.refresh(RefreshRequest{Speed: inky.SpeedNormal})
	waiting := h.refreshing(context.Background(), RefreshRequest{Speed: inky.SpeedFast, Wait: true})
	h.expect(StateQueued, 1)
	h.expect(StateQueued, 2)
	h.expectSuperseded(1, 2)
	h.expect(StateQueued, 3)
	h.expectSuperseded(2, 3)
	require.Empty(t, h.driver.shown())

	h.run()
	h.expect(StateStarted, 3)
	h.expect(StateCompleted, 3)
	require.Equal(t, call{result: RefreshResult{RefreshID: 3, State: StateCompleted}}, h.returned(waiting))
	shows := h.driver.shown()
	require.Len(t, shows, 1)
	h.requireUniform(shows[0].frame, inky.InkBlue)
}

func TestShutdownFinishesTheRunningRefreshAndFailsTheWaitingOne(t *testing.T) {
	h := newHarness(t, compactSpectra(t), true)
	h.assets.put("dot", assets.KindImage, solidPNG(t, image.Pt(2, 2), color.RGBA{A: 0xFF}))
	h.run()

	running := h.refreshing(context.Background(), RefreshRequest{Speed: inky.SpeedNormal, Wait: true})
	h.expect(StateQueued, 1)
	h.expect(StateStarted, 1)
	h.entered()
	waiting := h.refreshing(context.Background(), RefreshRequest{Speed: inky.SpeedNormal, Wait: true})
	h.expect(StateQueued, 2)

	h.cancel()
	select {
	case err := <-h.finished:
		require.FailNow(t, "Run returned while the panel was still refreshing", "%v", err)
	case <-time.After(50 * time.Millisecond):
	}
	require.NoError(t, h.driver.shown()[0].ctx.Err())
	h.expectQuiet()

	h.release(nil)
	h.expect(StateCompleted, 1)
	failed := h.expect(StateFailed, 2)
	require.Contains(t, failed.Error, "shut down")
	h.expectClosed()
	require.False(t, h.events.Overflowed())
	require.NoError(t, h.wait())

	require.Equal(t, call{result: RefreshResult{RefreshID: 1, State: StateCompleted}}, h.returned(running))
	outcome := h.returned(waiting)
	require.ErrorIs(t, outcome.err, errs.ErrUnavailable)
	require.Zero(t, outcome.result)
	require.Len(t, h.driver.shown(), 1)

	state := h.manager.State()
	require.False(t, state.Refreshing)
	require.False(t, state.RefreshPending)
	require.Equal(t, uint64(1), state.LastRefreshID)

	require.ErrorIs(t, h.manager.Clear(context.Background(), render.Paint{Ink: inky.InkRed}), errs.ErrUnavailable)
	require.ErrorIs(t, h.manager.Draw(context.Background(), []render.Op{inkRect(image.Rect(0, 0, 4, 4), inky.InkRed)}, false), errs.ErrUnavailable)
	require.ErrorIs(t, h.manager.SetBorder(inky.InkRed), errs.ErrUnavailable)
	_, err := h.manager.SetOrientation(imaging.Orientation{Rotation: 90})
	require.ErrorIs(t, err, errs.ErrUnavailable)
	for _, wait := range []bool{false, true} {
		_, err = h.manager.Refresh(context.Background(), RefreshRequest{Speed: inky.SpeedNormal, Wait: wait})
		require.ErrorIs(t, err, errs.ErrUnavailable)
		_, err = h.manager.ShowImage(context.Background(), ShowImageRequest{
			Source: render.ImageRef{AssetID: "dot"}, Fit: imaging.FitContain, Speed: inky.SpeedNormal, Wait: wait,
		})
		require.ErrorIs(t, err, errs.ErrUnavailable)
	}
	_, err = h.manager.ShowImage(context.Background(), ShowImageRequest{
		Source: render.ImageRef{AssetID: "absent"}, Fit: imaging.FitContain, Speed: inky.SpeedNormal,
	})
	require.ErrorIs(t, err, errs.ErrUnavailable)

	after := h.manager.State()
	require.Equal(t, imaging.Orientation{}, after.Orientation)
	require.Equal(t, inky.InkWhite, after.Border)
	h.requireUniform(h.preview(RenderOptions{}), inky.InkWhite)
	late := h.manager.Subscribe()
	_, open := <-late.C()
	require.False(t, open)
	require.False(t, late.Overflowed())

	require.Error(t, h.manager.Run(context.Background()))
	require.Len(t, h.driver.shown(), 1)
}

func TestRunCanBeCalledOnlyOnce(t *testing.T) {
	h := newHarness(t, compactSpectra(t), false)
	h.run()
	h.refresh(RefreshRequest{Speed: inky.SpeedNormal, Wait: true})

	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	require.Error(t, h.manager.Run(stopped))
	result := h.refresh(RefreshRequest{Speed: inky.SpeedNormal, Wait: true})
	require.Equal(t, RefreshResult{RefreshID: 2, State: StateCompleted}, result)
}

func TestRunWithACancelledContextFailsWhatWasQueued(t *testing.T) {
	for range 20 {
		h := newHarness(t, compactSpectra(t), false)
		waiting := h.refreshing(context.Background(), RefreshRequest{Speed: inky.SpeedNormal, Wait: true})
		h.expect(StateQueued, 1)

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		require.NoError(t, h.manager.Run(ctx))

		h.expect(StateFailed, 1)
		h.expectClosed()
		require.ErrorIs(t, h.returned(waiting).err, errs.ErrUnavailable)
		require.Empty(t, h.driver.shown())
	}
}

type timeline struct {
	queued, started, ended int
	terminal               RefreshState
	supersededBy           uint64
}

func TestConcurrentUseKeepsEveryRefreshConsistent(t *testing.T) {
	const (
		rounds     = 3
		refreshers = 3
		perWorker  = 5
	)
	for round := range rounds {
		h := newHarness(t, compactSpectra(t), false)
		h.assets.put("tile", assets.KindImage, solidPNG(t, image.Pt(6, 6), h.nominal(inky.InkGreen)))
		h.run()

		var seen []Event
		collected := make(chan struct{})
		go func() {
			defer close(collected)
			for event := range h.events.C() {
				seen = append(seen, event)
			}
		}()

		var (
			workers  sync.WaitGroup
			mu       sync.Mutex
			failures []error
			results  []RefreshResult
		)
		note := func(result RefreshResult, err error) {
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failures = append(failures, err)
				return
			}
			results = append(results, result)
		}
		check := func(err error) {
			if err != nil {
				note(RefreshResult{}, err)
			}
		}
		spawn := func(work func()) {
			workers.Add(1)
			go func() {
				defer workers.Done()
				work()
			}()
		}

		for worker := range refreshers {
			spawn(func() {
				for i := range perWorker {
					request := RefreshRequest{Speed: h.spec.Speeds[(worker+i)%len(h.spec.Speeds)], Wait: (worker+i)%2 == 0}
					if i%2 == 1 {
						request.Region = &image.Rectangle{Min: image.Pt(worker, i), Max: image.Pt(20+worker, 20+i)}
					}
					note(h.manager.Refresh(context.Background(), request))
				}
			})
		}
		spawn(func() {
			for i := range perWorker {
				note(h.manager.ShowImage(context.Background(), ShowImageRequest{
					Source:     render.ImageRef{AssetID: "tile"},
					Fit:        imaging.FitContain,
					Background: render.Paint{Ink: inky.InkYellow},
					Speed:      inky.SpeedNormal,
					Wait:       i%2 == 0,
				}))
			}
		})
		for worker := range 2 {
			spawn(func() {
				for i := range 30 {
					check(h.manager.Draw(context.Background(), []render.Op{inkRect(image.Rect(i, worker, i+8, worker+8), h.spec.Palette[i%len(h.spec.Palette)].Ink)}, i%2 == 0))
				}
			})
		}
		spawn(func() {
			for i := range 60 {
				check(h.manager.SetBorder(h.spec.Palette[i%len(h.spec.Palette)].Ink))
				state := h.manager.State()
				if state.CanvasSize != imaging.CanvasSize(h.spec, state.Orientation) {
					check(errors.New("state reported a canvas size that does not fit its orientation"))
				}
			}
		})
		spawn(func() {
			for i := range 6 {
				_, err := h.manager.SetOrientation(imaging.Orientation{Rotation: 90 * (i % 4), FlipHorizontal: i%3 == 0})
				check(err)
			}
		})
		spawn(func() {
			for range 4 {
				_, err := h.manager.Preview(RenderOptions{Dither: imaging.DitherNone})
				check(err)
			}
		})
		spawn(func() {
			for range 40 {
				h.manager.Subscribe().Close()
			}
		})
		workers.Wait()

		last, err := h.manager.Refresh(context.Background(), RefreshRequest{Speed: inky.SpeedNormal, Wait: true})
		require.NoError(t, err)
		require.Equal(t, StateCompleted, last.State)
		final := h.manager.State()
		shows := h.driver.shown()
		canvas := h.preview(RenderOptions{})
		require.Equal(t, imaging.ToNative(canvas, final.Orientation).Pix, shows[len(shows)-1].frame.Pix, "round %d", round)
		require.Nil(t, shows[len(shows)-1].options.Region)
		require.Equal(t, last.RefreshID, final.LastRefreshID)

		h.shutdown()
		<-collected
		require.False(t, h.events.Overflowed())
		require.Empty(t, failures, "round %d", round)
		require.False(t, h.driver.everOverlapped())

		enqueued := uint64(refreshers*perWorker + perWorker + 1)
		require.Equal(t, enqueued, last.RefreshID)
		require.Len(t, results, int(enqueued)-1)
		for _, result := range results {
			require.Contains(t, []RefreshState{StateQueued, StateCompleted}, result.State)
			require.LessOrEqual(t, result.RefreshID, enqueued)
		}

		history := map[uint64]*timeline{}
		var startedOrder []uint64
		completed := 0
		for position, event := range seen {
			line := history[event.RefreshID]
			if line == nil {
				line = &timeline{queued: -1, started: -1, ended: -1}
				history[event.RefreshID] = line
			}
			switch event.State {
			case StateQueued:
				require.Equal(t, -1, line.queued, "refresh %d was queued twice", event.RefreshID)
				line.queued = position
			case StateStarted:
				require.Equal(t, -1, line.started, "refresh %d started twice", event.RefreshID)
				line.started = position
				startedOrder = append(startedOrder, event.RefreshID)
			default:
				require.Equal(t, -1, line.ended, "refresh %d ended twice", event.RefreshID)
				line.ended, line.terminal, line.supersededBy = position, event.State, event.SupersededBy
			}
		}
		require.Len(t, history, int(enqueued))
		for id := uint64(1); id <= enqueued; id++ {
			line := history[id]
			require.NotNil(t, line, "refresh %d left no events", id)
			require.NotEqual(t, -1, line.queued, "refresh %d was never queued", id)
			require.Greater(t, line.ended, line.queued, "refresh %d ended before it was queued", id)
			switch line.terminal {
			case StateCompleted:
				completed++
				require.Greater(t, line.started, line.queued, "refresh %d", id)
				require.Greater(t, line.ended, line.started, "refresh %d", id)
			case StateSuperseded:
				require.Equal(t, -1, line.started, "refresh %d was superseded after it started", id)
				require.Greater(t, line.supersededBy, id)
				require.Less(t, history[line.supersededBy].queued, line.ended, "refresh %d", id)
			default:
				require.FailNow(t, "unexpected end", "refresh %d ended as %d", id, line.terminal)
			}
		}
		require.IsIncreasing(t, startedOrder)
		require.Len(t, shows, completed)
		for i := 1; i < len(startedOrder); i++ {
			require.Greater(t, history[startedOrder[i]].started, history[startedOrder[i-1]].ended)
		}
	}
}
