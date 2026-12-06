package main

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/inky/mock"
	"github.com/mario713/pimodash/internal/server"
)

var testBuild = server.Build{Version: "1.2.3", Commit: "abc1234", GoVersion: "go1.27.1"}

func run(t *testing.T, environ []string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	root := newRootCommand(testBuild, environ, io.Discard)
	root.SetOut(&out)
	root.SetErr(io.Discard)
	root.SetArgs(args)
	err := root.ExecuteContext(context.Background())
	return out.String(), err
}

func TestVersion(t *testing.T) {
	out, err := run(t, nil, "version")
	require.NoError(t, err)
	require.Equal(t, "pimodashd 1.2.3 (commit abc1234, go1.27.1, API pimodash.v1)\n", out)
}

func TestCommandLineErrors(t *testing.T) {
	cases := map[string][]string{
		"unknown command":      {"refresh"},
		"unknown flag":         {"serve", "--port", "1"},
		"positional argument":  {"serve", "extra"},
		"detect takes no args": {"detect", "extra"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := run(t, nil, args...)
			require.Error(t, err)
		})
	}
}

func TestServeStopsOnInvalidConfiguration(t *testing.T) {
	_, err := run(t, nil, "serve")
	require.ErrorContains(t, err, "server.auth.mode is token")

	_, err = run(t, []string{"PIMODASH_SERVER__AUTH__MODE=none"}, "serve", "--log-level", "loud")
	require.ErrorContains(t, err, "log.level")

	_, err = run(t, nil, "serve", "--config", filepath.Join(t.TempDir(), "absent.yaml"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestServeStopsOnUnknownDriverAndModel(t *testing.T) {
	environ := []string{
		"PIMODASH_SERVER__AUTH__MODE=none",
		"PIMODASH_SERVER__LISTEN=127.0.0.1:0",
		"PIMODASH_ASSETS__DIR=" + filepath.Join(t.TempDir(), "assets"),
		"PIMODASH_DISPLAY__MOCK_DIR=" + filepath.Join(t.TempDir(), "frames"),
	}
	_, err := run(t, environ, "serve", "--driver", "simulator")
	require.ErrorContains(t, err, "simulator")

	_, err = run(t, environ, "serve", "--driver", "mock", "--model", "impression-9.9")
	require.ErrorContains(t, err, "impression-9.9")
}

func TestTestPatternDrawsOneBandPerInkOnTheMockPanel(t *testing.T) {
	frames := filepath.Join(t.TempDir(), "frames")
	environ := []string{
		"PIMODASH_SERVER__AUTH__MODE=none",
		"PIMODASH_DISPLAY__MOCK_DIR=" + frames,
	}
	_, err := run(t, environ, "test-pattern", "--driver", "mock", "--model", inky.ModelImpression73Spectra)
	require.NoError(t, err)

	file, err := os.Open(filepath.Join(frames, mock.FrameFile))
	require.NoError(t, err)
	defer file.Close()
	decoded, err := png.Decode(file)
	require.NoError(t, err)

	spec, ok := inky.SpecByModel(inky.ModelImpression73Spectra)
	require.True(t, ok)
	require.Equal(t, spec.Bounds(), decoded.Bounds())
	frame, ok := decoded.(*image.Paletted)
	require.True(t, ok)

	bandWidth := spec.Width / len(spec.Palette)
	for band, ink := range spec.Palette {
		x := band*bandWidth + bandWidth/2
		for _, y := range []int{0, spec.Height / 2, spec.Height - 1} {
			require.Equal(t, ink.Nominal, frame.At(x, y), "band %d (%s) at y=%d", band, ink.Ink, y)
		}
	}
}
