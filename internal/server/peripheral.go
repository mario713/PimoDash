package server

import (
	"context"

	"google.golang.org/grpc"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
	"github.com/mario713/pimodash/internal/peripherals"
)

type peripheralService struct {
	pimodashv1.UnimplementedPeripheralServiceServer
	peripherals Peripherals
}

func (s *peripheralService) SetLed(_ context.Context, req *pimodashv1.SetLedRequest) (*pimodashv1.SetLedResponse, error) {
	if err := s.peripherals.SetLED(req.GetOn()); err != nil {
		return nil, statusError(err)
	}
	return &pimodashv1.SetLedResponse{}, nil
}

func (s *peripheralService) BlinkLed(_ context.Context, req *pimodashv1.BlinkLedRequest) (*pimodashv1.BlinkLedResponse, error) {
	err := s.peripherals.BlinkLED(req.GetOnTime().AsDuration(), req.GetOffTime().AsDuration(), req.GetCount())
	if err != nil {
		return nil, statusError(err)
	}
	return &pimodashv1.BlinkLedResponse{}, nil
}

func (s *peripheralService) WatchButtons(_ *pimodashv1.WatchButtonsRequest, stream grpc.ServerStreamingServer[pimodashv1.WatchButtonsResponse]) error {
	return forward(stream, s.peripherals.SubscribeButtons(), func(event peripherals.ButtonEvent) *pimodashv1.WatchButtonsResponse {
		return &pimodashv1.WatchButtonsResponse{Event: &pimodashv1.ButtonEvent{
			Button: buttonToProto(event.Button),
			Action: pimodashv1.ButtonAction(event.Action),
			Time:   timestampToProto(event.Time),
		}}
	})
}
