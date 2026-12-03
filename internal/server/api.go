package server

import (
	"context"
	"crypto/tls"
	"image"
	"io"
	"log/slog"
	"time"

	"github.com/mario713/pimodash/internal/assets"
	"github.com/mario713/pimodash/internal/display"
	"github.com/mario713/pimodash/internal/events"
	"github.com/mario713/pimodash/internal/host"
	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/peripherals"
	"github.com/mario713/pimodash/internal/render"
)

const APIVersion = "pimodash.v1"

type Display interface {
	State() display.State
	Clear(ctx context.Context, p render.Paint) error
	Draw(ctx context.Context, ops []render.Op, antialias bool) error
	Refresh(ctx context.Context, req display.RefreshRequest) (display.RefreshResult, error)
	ShowImage(ctx context.Context, req display.ShowImageRequest) (display.RefreshResult, error)
	SetOrientation(o imaging.Orientation) (image.Point, error)
	SetBorder(ink inky.Ink) error
	Preview(opts display.RenderOptions) (display.Preview, error)
	Subscribe() *events.Subscription[display.Event]
}

type Assets interface {
	Put(ctx context.Context, id string, r io.Reader) (assets.Asset, error)
	List() ([]assets.Asset, error)
	Delete(id string) error
}

type Peripherals interface {
	SetLED(on bool) error
	BlinkLED(on, off time.Duration, count uint32) error
	SubscribeButtons() *events.Subscription[peripherals.ButtonEvent]
}

type Host interface {
	Read() (host.Info, error)
}

type Build struct {
	Version   string
	Commit    string
	GoVersion string
}

type Deps struct {
	Spec        inky.Spec
	Detection   inky.Detection
	Host        Host
	Display     Display
	Assets      Assets
	Peripherals Peripherals
	Build       Build
	Logger      *slog.Logger
}

type Options struct {
	MaxMessageBytes int
	Reflection      bool
	AuthToken       string
	TLS             *tls.Config
}
