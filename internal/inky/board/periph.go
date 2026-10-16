package board

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"periph.io/x/conn/v3/driver/driverreg"
	"periph.io/x/conn/v3/physic"
	"periph.io/x/conn/v3/spi"
	"periph.io/x/host/v3/gpioioctl"
	"periph.io/x/host/v3/sysfs"
)

const (
	headerChipBCM2835 = "pinctrl-bcm2835"
	headerChipBCM2711 = "pinctrl-bcm2711"
	headerChipRP1     = "pinctrl-rp1"
)

type periphHost struct{}

func (periphHost) openI2C() (i2cBus, error) {
	bus, err := sysfs.NewI2C(i2cBusNumber)
	if err != nil {
		return nil, err
	}
	return bus, nil
}

func (periphHost) openSPI(hz int64) (spiPort, error) {
	if err := initDrivers(); err != nil {
		return nil, err
	}
	port, err := sysfs.NewSPI(spiBusNumber, spiChipSelect)
	if err != nil {
		return nil, err
	}
	conn, err := port.Connect(physic.Frequency(hz)*physic.Hertz, spi.Mode0, 8)
	if err != nil {
		return nil, errors.Join(err, port.Close())
	}
	return periphSPI{port: port, conn: conn}, nil
}

func (periphHost) line(number int) (gpioLine, error) {
	if err := initDrivers(); err != nil {
		return nil, err
	}
	chip, err := headerChip()
	if err != nil {
		return nil, err
	}
	line := chip.ByNumber(number)
	if line == nil {
		return nil, fmt.Errorf("GPIO chip %s has no line %d", chip.Label(), number)
	}
	return line, nil
}

func initDrivers() error {
	if _, err := driverreg.Init(); err != nil {
		return fmt.Errorf("initialise periph drivers: %w", err)
	}
	return nil
}

func headerChip() (*gpioioctl.GPIOChip, error) {
	labels := make([]string, 0, len(gpioioctl.Chips))
	for _, chip := range gpioioctl.Chips {
		switch chip.Label() {
		case headerChipBCM2835, headerChipBCM2711, headerChipRP1:
			return chip, nil
		}
		labels = append(labels, chip.Label())
	}
	return nil, fmt.Errorf("no Raspberry Pi header GPIO chip (%s, %s or %s) among the GPIO character devices [%s]%s",
		headerChipBCM2835, headerChipBCM2711, headerChipRP1, strings.Join(labels, ", "), driverProblems())
}

func driverProblems() string {
	state, err := driverreg.Init()
	if err != nil {
		return ""
	}
	var problems strings.Builder
	for _, failure := range slices.Concat(state.Failed, state.Skipped) {
		problems.WriteString("; ")
		problems.WriteString(failure.String())
	}
	return problems.String()
}

type periphSPI struct {
	port *sysfs.SPI
	conn spi.Conn
}

func (s periphSPI) Tx(w, r []byte) error {
	return s.conn.Tx(w, r)
}

func (s periphSPI) MaxTxSize() int {
	return s.port.MaxTxSize()
}

func (s periphSPI) Close() error {
	return s.port.Close()
}
