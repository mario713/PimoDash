package board

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"syscall"
	"time"

	"periph.io/x/conn/v3/gpio"

	"github.com/mario713/pimodash/internal/inky"
)

const (
	i2cBusNumber  = 1
	spiBusNumber  = 0
	spiChipSelect = 0
	spiCE0GPIO    = 8
)

type i2cBus interface {
	Tx(addr uint16, w, r []byte) error
	Close() error
}

type spiPort interface {
	Tx(w, r []byte) error
	MaxTxSize() int
	Close() error
}

type gpioLine interface {
	Out(level gpio.Level) error
	In(pull gpio.Pull, edge gpio.Edge) error
	Read() gpio.Level
	WaitForEdge(timeout time.Duration) bool
	Halt() error
	Close()
}

type host interface {
	openI2C() (i2cBus, error)
	openSPI(hz int64) (spiPort, error)
	line(number int) (gpioLine, error)
}

type hardware struct {
	spi     *spiWriter
	outputs []*outputPin
	inputs  []*inputPin
	bus     *bus
	led     *outputPin
	buttons []*inputPin

	closeOnce sync.Once
	closeErr  error
}

func openHardware(spec inky.Spec, h host) (*hardware, error) {
	hw := &hardware{}
	if err := hw.open(spec, h); err != nil {
		return nil, errors.Join(err, hw.close())
	}
	return hw, nil
}

func (hw *hardware) open(spec inky.Spec, h host) error {
	port, err := h.openSPI(spec.SPIHz)
	if err != nil {
		return fmt.Errorf("board: open SPI bus %d chip-select %d: %w (SPI must be enabled: run raspi-config, Interface Options, SPI, then reboot)", spiBusNumber, spiChipSelect, err)
	}
	hw.spi = newSPIWriter(port)

	lines := map[inky.Line]*outputPin{}
	if lines[inky.LineReset], err = hw.output(h, spec.Pins.Reset, inky.LineReset.String(), gpio.High); err != nil {
		return err
	}
	if lines[inky.LineDC], err = hw.output(h, spec.Pins.DC, inky.LineDC.String(), gpio.Low); err != nil {
		return err
	}
	for i, number := range spec.Pins.CS {
		line := inky.LineCS0 + inky.Line(i)
		if lines[line], err = hw.output(h, number, line.String(), gpio.High); err != nil {
			return err
		}
	}

	pull := gpio.Float
	if spec.Pins.BusyPullUp {
		pull = gpio.PullUp
	}
	busy, err := hw.input(h, spec.Pins.Busy, "busy", pull, gpio.NoEdge)
	if err != nil {
		return err
	}
	hw.bus = &bus{lines: lines, busy: busy, spi: hw.spi}

	if spec.LED != inky.NoPin {
		if hw.led, err = hw.output(h, spec.LED, "led", gpio.Low); err != nil {
			return err
		}
	}
	for _, button := range spec.Buttons {
		pin, err := hw.input(h, button.GPIO, "button "+button.Name, gpio.PullUp, gpio.BothEdges)
		if err != nil {
			return err
		}
		hw.buttons = append(hw.buttons, pin)
	}
	return nil
}

func (hw *hardware) output(h host, number int, role string, level gpio.Level) (*outputPin, error) {
	line, err := h.line(number)
	if err != nil {
		return nil, claimError(number, role, err)
	}
	if err := line.Out(level); err != nil {
		line.Close()
		return nil, claimError(number, role, err)
	}
	pin := &outputPin{number: number, role: role, line: line}
	hw.outputs = append(hw.outputs, pin)
	return pin, nil
}

func (hw *hardware) input(h host, number int, role string, pull gpio.Pull, edge gpio.Edge) (*inputPin, error) {
	line, err := h.line(number)
	if err != nil {
		return nil, claimError(number, role, err)
	}
	if err := line.In(pull, edge); err != nil {
		line.Close()
		return nil, claimError(number, role, err)
	}
	if edge != gpio.NoEdge {
		createEdgeReader(line)
	}
	pin := &inputPin{number: number, role: role, line: line}
	hw.inputs = append(hw.inputs, pin)
	return pin, nil
}

func createEdgeReader(line gpioLine) {
	line.WaitForEdge(time.Nanosecond)
}

func claimError(number int, role string, err error) error {
	if number == spiCE0GPIO && strings.Contains(err.Error(), syscall.EBUSY.Error()) {
		return fmt.Errorf("board: claim GPIO %d (%s): %w (either the SPI driver holds this line as its chip-select, in which case add dtoverlay=spi0-0cs to /boot/firmware/config.txt and reboot, or another program is using the display)", number, role, err)
	}
	return fmt.Errorf("board: claim GPIO %d (%s): %w", number, role, err)
}

func (hw *hardware) close() error {
	hw.closeOnce.Do(func() {
		hw.closeErr = hw.release()
	})
	return hw.closeErr
}

func (hw *hardware) release() error {
	var failures []error
	if hw.led != nil {
		failures = append(failures, hw.led.Set(false))
	}
	for _, pin := range hw.outputs {
		pin.close()
	}
	for _, pin := range hw.inputs {
		failures = append(failures, pin.close())
	}
	if hw.spi != nil {
		failures = append(failures, hw.spi.close())
	}
	return errors.Join(failures...)
}
