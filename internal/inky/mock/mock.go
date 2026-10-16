package mock

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/mario713/pimodash/internal/inky"
)

const FrameFile = "latest.png"

type Driver struct {
	spec inky.Spec
	dir  string

	mu     sync.Mutex
	screen *image.Paletted
	shows  int
}

func NewDriver(spec inky.Spec, dir string) (*Driver, error) {
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("mock: create output directory: %w", err)
		}
	}
	screen := image.NewPaletted(spec.Bounds(), spec.NominalPalette())
	white, ok := spec.InkIndex(inky.InkWhite)
	if !ok {
		return nil, fmt.Errorf("mock: %s has no white ink", spec.Model)
	}
	for i := range screen.Pix {
		screen.Pix[i] = white
	}
	return &Driver{spec: spec, dir: dir, screen: screen}, nil
}

func (d *Driver) Show(ctx context.Context, frame *image.Paletted, opts inky.ShowOptions) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := inky.CheckFrame(d.spec, frame); err != nil {
		return fmt.Errorf("mock: %w", err)
	}
	if err := inky.CheckShowOptions(d.spec, opts); err != nil {
		return fmt.Errorf("mock: %w", err)
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	region := d.spec.Bounds()
	if opts.Region != nil {
		region = *opts.Region
	}
	for y := region.Min.Y; y < region.Max.Y; y++ {
		row := frame.Pix[frame.PixOffset(region.Min.X, y):frame.PixOffset(region.Max.X, y)]
		copy(d.screen.Pix[d.screen.PixOffset(region.Min.X, y):], row)
	}
	d.shows++
	if d.dir == "" {
		return nil
	}
	return d.write()
}

func (d *Driver) write() error {
	var buf bytes.Buffer
	if err := png.Encode(&buf, d.screen); err != nil {
		return fmt.Errorf("mock: encode frame: %w", err)
	}
	tmp, err := os.CreateTemp(d.dir, "frame-*.tmp")
	if err != nil {
		return fmt.Errorf("mock: write frame: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		tmp.Close()
		return fmt.Errorf("mock: write frame: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("mock: write frame: %w", err)
	}
	if err := os.Rename(tmp.Name(), filepath.Join(d.dir, FrameFile)); err != nil {
		return fmt.Errorf("mock: write frame: %w", err)
	}
	return nil
}

func (d *Driver) Screen() *image.Paletted {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := image.NewPaletted(d.screen.Rect, d.screen.Palette)
	copy(out.Pix, d.screen.Pix)
	return out
}

func (d *Driver) Shows() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.shows
}

type LED struct {
	logger *slog.Logger

	mu sync.Mutex
	on bool
}

func NewLED(logger *slog.Logger) *LED {
	return &LED{logger: logger}
}

func (l *LED) Set(high bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.on = high
	l.logger.Debug("mock led", "on", high)
	return nil
}

func (l *LED) On() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.on
}

type Button struct{}

func (Button) Read() (bool, error) {
	return true, nil
}

func (Button) WaitForEdge(timeout time.Duration) bool {
	if timeout > 0 {
		time.Sleep(timeout)
	}
	return false
}
