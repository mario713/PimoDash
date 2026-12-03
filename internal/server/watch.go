package server

import (
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mario713/pimodash/internal/events"
)

func forward[E, R any](stream grpc.ServerStreamingServer[R], sub *events.Subscription[E], response func(E) *R) error {
	defer sub.Close()
	if err := stream.SendHeader(nil); err != nil {
		return err
	}
	ctx := stream.Context()
	for {
		select {
		case <-ctx.Done():
			return status.FromContextError(ctx.Err()).Err()
		case event, open := <-sub.C():
			if !open {
				return subscriptionClosed(sub.Overflowed())
			}
			if err := stream.Send(response(event)); err != nil {
				return err
			}
		}
	}
}

func subscriptionClosed(overflowed bool) error {
	if overflowed {
		return status.Error(codes.ResourceExhausted, "client is not reading events fast enough")
	}
	return status.Error(codes.Unavailable, "server is shutting down")
}
