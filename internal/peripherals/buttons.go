package peripherals

import (
	"context"
	"time"

	"github.com/mario713/pimodash/internal/inky"
)

const edgePoll = 100 * time.Millisecond

func (s *Service) watch(ctx context.Context, button inky.ButtonPin) {
	pressed := false
	level, err := button.Pin.Read()
	if err != nil {
		s.logger.Warn("reading the initial button level failed", "button", button.Name, "error", err)
	} else {
		pressed = !level
	}

	for ctx.Err() == nil {
		if !button.Pin.WaitForEdge(edgePoll) {
			continue
		}
		edgeTime := time.Now()
		if !sleep(ctx, s.debounce) {
			return
		}
		level, err := button.Pin.Read()
		if err != nil {
			s.logger.Warn("reading the button level failed", "button", button.Name, "error", err)
			continue
		}
		settled := !level
		if settled == pressed {
			continue
		}
		pressed = settled
		action := ButtonReleased
		if pressed {
			action = ButtonPressed
		}
		s.hub.Publish(ButtonEvent{Button: button.Name, Action: action, Time: edgeTime})
	}
}
