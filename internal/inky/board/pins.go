package board

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"periph.io/x/conn/v3/gpio"

	"github.com/mario713/pimodash/internal/errs"
)

const haltRetryInterval = time.Millisecond

type outputPin struct {
	number int
	role   string

	mu     sync.Mutex
	line   gpioLine
	closed bool
}

func (p *outputPin) Set(high bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return fmt.Errorf("board: set GPIO %d (%s): %w: the board is closed", p.number, p.role, errs.ErrUnavailable)
	}
	if err := p.line.Out(gpio.Level(high)); err != nil {
		return fmt.Errorf("board: set GPIO %d (%s): %w", p.number, p.role, err)
	}
	return nil
}

func (p *outputPin) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	p.line.Close()
}

type inputPin struct {
	number int
	role   string
	line   gpioLine

	closed atomic.Bool
	readMu sync.Mutex
	waitMu sync.Mutex
}

func (p *inputPin) Read() (bool, error) {
	p.readMu.Lock()
	defer p.readMu.Unlock()
	if p.closed.Load() {
		return false, fmt.Errorf("board: read GPIO %d (%s): %w: the board is closed", p.number, p.role, errs.ErrUnavailable)
	}
	return bool(p.line.Read()), nil
}

func (p *inputPin) WaitForEdge(timeout time.Duration) bool {
	p.waitMu.Lock()
	defer p.waitMu.Unlock()
	if p.closed.Load() {
		return false
	}
	return p.line.WaitForEdge(timeout)
}

func (p *inputPin) close() error {
	p.closed.Store(true)
	for !p.waitMu.TryLock() {
		if err := p.line.Halt(); err != nil {
			return fmt.Errorf("board: interrupt the edge wait on GPIO %d (%s): %w", p.number, p.role, err)
		}
		time.Sleep(haltRetryInterval)
	}
	defer p.waitMu.Unlock()
	p.readMu.Lock()
	defer p.readMu.Unlock()
	p.line.Close()
	return nil
}
