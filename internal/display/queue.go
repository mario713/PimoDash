package display

import (
	"context"
	"errors"
	"fmt"
	"image"
	"time"

	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
)

type job struct {
	id          uint64
	snapshot    *image.RGBA
	orientation imaging.Orientation
	border      inky.Ink
	region      *image.Rectangle
	speed       inky.Speed
	options     imaging.QuantizeOptions
	started     time.Time

	done       chan struct{}
	failure    error
	replacedBy *job
}

func (m *Manager) enqueue(snapshot *image.RGBA, region *image.Rectangle, speed inky.Speed, options imaging.QuantizeOptions) (*job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkOpenLocked(); err != nil {
		return nil, err
	}
	m.lastQueuedID++
	queued := &job{
		id:          m.lastQueuedID,
		snapshot:    snapshot,
		orientation: m.orientation,
		border:      m.border,
		region:      region,
		speed:       speed,
		options:     options,
		done:        make(chan struct{}),
	}
	now := time.Now()
	m.hub.Publish(Event{RefreshID: queued.id, State: StateQueued, Time: now})
	replaced := m.pending
	m.pending = queued
	if replaced == nil {
		m.wake <- struct{}{}
		return queued, nil
	}
	queued.region = mergedRegion(replaced, queued)
	replaced.snapshot = nil
	replaced.replacedBy = queued
	close(replaced.done)
	m.hub.Publish(Event{RefreshID: replaced.id, State: StateSuperseded, Time: now, SupersededBy: queued.id})
	return queued, nil
}

func mergedRegion(replaced, queued *job) *image.Rectangle {
	if replaced.region == nil || queued.region == nil || replaced.orientation != queued.orientation {
		return nil
	}
	union := replaced.region.Union(*queued.region)
	return &union
}

func outcome(ctx context.Context, queued *job, wait bool) (RefreshResult, error) {
	if !wait {
		return RefreshResult{RefreshID: queued.id, State: StateQueued}, nil
	}
	final := queued
	for {
		select {
		case <-ctx.Done():
			return RefreshResult{}, fmt.Errorf("display: waiting for refresh %d: %w", final.id, ctx.Err())
		case <-final.done:
		}
		if final.replacedBy == nil {
			break
		}
		final = final.replacedBy
	}
	if final.failure != nil {
		return RefreshResult{}, fmt.Errorf("%w: refresh %d failed: %v", errs.ErrUnavailable, final.id, final.failure)
	}
	return RefreshResult{RefreshID: final.id, State: StateCompleted}, nil
}

func (m *Manager) Run(ctx context.Context) error {
	if err := m.begin(); err != nil {
		return err
	}
	defer m.stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-m.wake:
		}
		if ctx.Err() != nil {
			return nil
		}
		next := m.start()
		err := m.present(ctx, next)
		took := m.finish(next, err)
		if err != nil {
			m.logger.Error("refresh failed", "refresh_id", next.id, "duration", took, "error", err)
		} else {
			m.logger.Debug("refresh completed", "refresh_id", next.id, "duration", took)
		}
		if !pause(ctx, m.interval) {
			return nil
		}
	}
}

func (m *Manager) begin() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.phase != phaseIdle {
		return errors.New("display: the manager can be run only once")
	}
	m.phase = phaseRunning
	return nil
}

func (m *Manager) start() *job {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.pending
	m.pending = nil
	m.refreshing = true
	next.started = time.Now()
	m.hub.Publish(Event{RefreshID: next.id, State: StateStarted, Time: next.started})
	return next
}

func (m *Manager) present(ctx context.Context, next *job) error {
	frame, err := imaging.Quantize(next.snapshot, m.spec, next.options)
	if err != nil {
		return err
	}
	options := inky.ShowOptions{Speed: next.speed, Border: next.border}
	if next.region != nil {
		region := imaging.NativeRegion(*next.region, next.snapshot.Rect.Size(), next.orientation)
		options.Region = &region
	}
	return m.driver.Show(context.WithoutCancel(ctx), imaging.ToNative(frame, next.orientation), options)
}

func (m *Manager) finish(finished *job, failure error) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	took := now.Sub(finished.started)
	m.refreshing = false
	finished.snapshot = nil
	finished.failure = failure
	if failure != nil {
		m.hub.Publish(Event{RefreshID: finished.id, State: StateFailed, Time: now, Error: failure.Error()})
	} else {
		m.lastRefreshID, m.lastRefreshTime = finished.id, now
		m.hub.Publish(Event{RefreshID: finished.id, State: StateCompleted, Time: now, Duration: took})
	}
	close(finished.done)
	return took
}

func (m *Manager) stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.phase = phaseStopped
	if abandoned := m.pending; abandoned != nil {
		m.pending = nil
		abandoned.snapshot = nil
		abandoned.failure = errors.New("the display shut down before the refresh started")
		m.hub.Publish(Event{RefreshID: abandoned.id, State: StateFailed, Time: time.Now(), Error: abandoned.failure.Error()})
		close(abandoned.done)
	}
	m.hub.Close()
}

func pause(ctx context.Context, interval time.Duration) bool {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
