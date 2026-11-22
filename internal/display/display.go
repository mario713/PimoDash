package display

import (
	"errors"
	"fmt"
	"image"
	"log/slog"
	"sync"
	"time"

	"github.com/mario713/pimodash/internal/assets"
	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/events"
	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/render"
)

type RefreshState uint8

const (
	StateQueued RefreshState = iota + 1
	StateStarted
	StateCompleted
	StateFailed
	StateSuperseded
)

type Event struct {
	RefreshID    uint64
	State        RefreshState
	Time         time.Time
	Error        string
	SupersededBy uint64
	Duration     time.Duration
}

type RenderOptions struct {
	Dither     imaging.Dither
	Saturation *float64
}

type RefreshRequest struct {
	Region *image.Rectangle
	Speed  inky.Speed
	Render RenderOptions
	Wait   bool
}

type RefreshResult struct {
	RefreshID uint64
	State     RefreshState
}

type ShowImageRequest struct {
	Source     render.ImageRef
	Fit        imaging.Fit
	Background render.Paint
	Render     RenderOptions
	Speed      inky.Speed
	Wait       bool
}

type State struct {
	Orientation     imaging.Orientation
	CanvasSize      image.Point
	Border          inky.Ink
	Refreshing      bool
	RefreshPending  bool
	LastRefreshID   uint64
	LastRefreshTime time.Time
}

type Preview struct {
	PNG  []byte
	Size image.Point
}

type AssetReader interface {
	Read(id string) ([]byte, assets.Asset, error)
}

type Config struct {
	Spec               inky.Spec
	Driver             inky.Driver
	Assets             AssetReader
	Orientation        imaging.Orientation
	Border             inky.Ink
	Dither             imaging.Dither
	Saturation         float64
	MinRefreshInterval time.Duration
	MaxImagePixels     int
	Logger             *slog.Logger
}

const eventBuffer = 64

type phase uint8

const (
	phaseIdle phase = iota
	phaseRunning
	phaseStopped
)

type Manager struct {
	spec     inky.Spec
	driver   inky.Driver
	resolver resolver
	defaults imaging.QuantizeOptions
	interval time.Duration
	logger   *slog.Logger
	hub      *events.Hub[Event]
	wake     chan struct{}

	canvasMu sync.Mutex
	canvas   *render.Canvas

	mu              sync.Mutex
	phase           phase
	orientation     imaging.Orientation
	border          inky.Ink
	pending         *job
	refreshing      bool
	lastQueuedID    uint64
	lastRefreshID   uint64
	lastRefreshTime time.Time
}

func New(cfg Config) (*Manager, error) {
	switch {
	case cfg.Logger == nil:
		return nil, errors.New("display: logger is required")
	case cfg.Driver == nil:
		return nil, errors.New("display: driver is required")
	case cfg.Assets == nil:
		return nil, errors.New("display: asset reader is required")
	case cfg.MinRefreshInterval < 0:
		return nil, fmt.Errorf("display: minimum refresh interval %s is negative", cfg.MinRefreshInterval)
	case cfg.MaxImagePixels <= 0:
		return nil, fmt.Errorf("display: image pixel limit %d is not positive", cfg.MaxImagePixels)
	}
	if err := cfg.Orientation.Validate(); err != nil {
		return nil, fmt.Errorf("display: %w", err)
	}
	if _, ok := cfg.Spec.InkIndex(cfg.Border); !ok {
		return nil, fmt.Errorf("display: %s has no %s ink for the border", cfg.Spec.Model, cfg.Border)
	}
	defaults := imaging.QuantizeOptions{Dither: cfg.Dither, Saturation: cfg.Saturation}
	if err := checkQuantizeOptions(defaults); err != nil {
		return nil, fmt.Errorf("display: %w", err)
	}
	return &Manager{
		spec:   cfg.Spec,
		driver: cfg.Driver,
		resolver: resolver{
			spec:   cfg.Spec,
			assets: cfg.Assets,
			limits: imaging.Limits{MaxPixels: cfg.MaxImagePixels},
		},
		defaults:    defaults,
		interval:    cfg.MinRefreshInterval,
		logger:      cfg.Logger,
		hub:         events.NewHub[Event](eventBuffer),
		wake:        make(chan struct{}, 1),
		canvas:      render.NewCanvas(imaging.CanvasSize(cfg.Spec, cfg.Orientation)),
		orientation: cfg.Orientation,
		border:      cfg.Border,
	}, nil
}

func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return State{
		Orientation:     m.orientation,
		CanvasSize:      imaging.CanvasSize(m.spec, m.orientation),
		Border:          m.border,
		Refreshing:      m.refreshing,
		RefreshPending:  m.pending != nil,
		LastRefreshID:   m.lastRefreshID,
		LastRefreshTime: m.lastRefreshTime,
	}
}

func (m *Manager) Subscribe() *events.Subscription[Event] {
	return m.hub.Subscribe()
}

func (m *Manager) SetBorder(ink inky.Ink) error {
	if _, ok := m.spec.InkIndex(ink); !ok {
		return fmt.Errorf("%w: %s has no %s ink for the border", errs.ErrFailedPrecondition, m.spec.Model, ink)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkOpenLocked(); err != nil {
		return err
	}
	m.border = ink
	return nil
}

func (m *Manager) checkOpen() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.checkOpenLocked()
}

func (m *Manager) checkOpenLocked() error {
	if m.phase == phaseStopped {
		return fmt.Errorf("%w: the display has shut down", errs.ErrUnavailable)
	}
	return nil
}

func (m *Manager) quantizeOptions(requested RenderOptions) (imaging.QuantizeOptions, error) {
	options := m.defaults
	if requested.Dither != 0 {
		options.Dither = requested.Dither
	}
	if requested.Saturation != nil {
		options.Saturation = *requested.Saturation
	}
	return options, checkQuantizeOptions(options)
}

func checkQuantizeOptions(options imaging.QuantizeOptions) error {
	if options.Dither < imaging.DitherFloydSteinberg || options.Dither > imaging.DitherNone {
		return fmt.Errorf("%w: unknown dither method %d", errs.ErrInvalidArgument, options.Dither)
	}
	if !(options.Saturation >= 0 && options.Saturation <= 1) {
		return fmt.Errorf("%w: saturation %v is outside 0 to 1", errs.ErrInvalidArgument, options.Saturation)
	}
	return nil
}

func (m *Manager) checkSpeed(speed inky.Speed) error {
	if !m.spec.SupportsSpeed(speed) {
		return fmt.Errorf("%w: %s does not support the %s refresh speed", errs.ErrFailedPrecondition, m.spec.Model, speed)
	}
	return nil
}
