package app

import (
	"fmt"

	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/inky/acep"
	"github.com/mario713/pimodash/internal/inky/spectra6"
)

func NewDriver(spec inky.Spec, bus inky.Bus) (inky.Driver, error) {
	switch spec.Controller {
	case inky.ControllerUC8159, inky.ControllerAC073TC1A:
		return acep.New(spec, bus)
	case inky.ControllerE673, inky.ControllerE640, inky.ControllerEL133UF1:
		return spectra6.New(spec, bus)
	}
	return nil, fmt.Errorf("app: no driver for controller %s", spec.Controller)
}
