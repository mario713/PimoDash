package board

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/mario713/pimodash/internal/errs"
	"github.com/mario713/pimodash/internal/inky"
)

const defaultMaxTxSize = 4096

type bus struct {
	lines map[inky.Line]*outputPin
	busy  *inputPin
	spi   *spiWriter
}

func (b *bus) Set(line inky.Line, high bool) error {
	pin, ok := b.lines[line]
	if !ok {
		return fmt.Errorf("board: the panel has no %s line", line)
	}
	return pin.Set(high)
}

func (b *bus) Ready() (bool, error) {
	return b.busy.Read()
}

func (b *bus) Tx(data []byte) error {
	return b.spi.write(data)
}

func (b *bus) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type spiWriter struct {
	maxTxSize int

	mu     sync.Mutex
	port   spiPort
	closed bool
}

func newSPIWriter(port spiPort) *spiWriter {
	maxTxSize := port.MaxTxSize()
	if maxTxSize <= 0 {
		maxTxSize = defaultMaxTxSize
	}
	return &spiWriter{maxTxSize: maxTxSize, port: port}
}

func (w *spiWriter) write(data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return fmt.Errorf("board: spi write: %w: the board is closed", errs.ErrUnavailable)
	}
	for len(data) > 0 {
		n := min(len(data), w.maxTxSize)
		if err := w.port.Tx(data[:n], nil); err != nil {
			return fmt.Errorf("board: spi write: %w", err)
		}
		data = data[n:]
	}
	return nil
}

func (w *spiWriter) close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	if err := w.port.Close(); err != nil {
		return fmt.Errorf("board: close SPI bus %d chip-select %d: %w", spiBusNumber, spiChipSelect, err)
	}
	return nil
}
