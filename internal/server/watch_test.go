package server_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
	"github.com/mario713/pimodash/internal/display"
	"github.com/mario713/pimodash/internal/events"
	"github.com/mario713/pimodash/internal/peripherals"
)

const testShortDeadline = 250 * time.Millisecond

type watchCase[E, R any] struct {
	events func(*fixture) *fakeEvents[E]
	open   func(context.Context, *grpc.ClientConn) (grpc.ServerStreamingClient[R], error)
	sent   []E
	want   []*R
}

func TestWatchDisplay(t *testing.T) {
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	runWatchSuite(t, watchCase[display.Event, pimodashv1.WatchDisplayResponse]{
		events: func(f *fixture) *fakeEvents[display.Event] { return f.display.events },
		open: func(ctx context.Context, conn *grpc.ClientConn) (grpc.ServerStreamingClient[pimodashv1.WatchDisplayResponse], error) {
			return pimodashv1.NewDisplayServiceClient(conn).WatchDisplay(ctx, &pimodashv1.WatchDisplayRequest{})
		},
		sent: []display.Event{
			{RefreshID: 5, State: display.StateQueued, Time: at},
			{RefreshID: 5, State: display.StateStarted, Time: at.Add(time.Second)},
			{RefreshID: 5, State: display.StateCompleted, Time: at.Add(13 * time.Second), Duration: 12*time.Second + 345*time.Millisecond},
			{RefreshID: 6, State: display.StateFailed, Time: at.Add(20 * time.Second), Error: "spi: transfer failed", Duration: 2 * time.Second},
			{RefreshID: 7, State: display.StateSuperseded, Time: at.Add(21*time.Second + 5*time.Nanosecond), SupersededBy: 8},
		},
		want: []*pimodashv1.WatchDisplayResponse{
			{Event: &pimodashv1.DisplayEvent{
				RefreshId: 5,
				State:     pimodashv1.RefreshState_REFRESH_STATE_QUEUED,
				Time:      timestamppb.New(at),
			}},
			{Event: &pimodashv1.DisplayEvent{
				RefreshId: 5,
				State:     pimodashv1.RefreshState_REFRESH_STATE_STARTED,
				Time:      timestamppb.New(at.Add(time.Second)),
			}},
			{Event: &pimodashv1.DisplayEvent{
				RefreshId: 5,
				State:     pimodashv1.RefreshState_REFRESH_STATE_COMPLETED,
				Time:      timestamppb.New(at.Add(13 * time.Second)),
				Duration:  durationpb.New(12*time.Second + 345*time.Millisecond),
			}},
			{Event: &pimodashv1.DisplayEvent{
				RefreshId: 6,
				State:     pimodashv1.RefreshState_REFRESH_STATE_FAILED,
				Time:      timestamppb.New(at.Add(20 * time.Second)),
				Error:     "spi: transfer failed",
			}},
			{Event: &pimodashv1.DisplayEvent{
				RefreshId:    7,
				State:        pimodashv1.RefreshState_REFRESH_STATE_SUPERSEDED,
				Time:         timestamppb.New(at.Add(21*time.Second + 5*time.Nanosecond)),
				SupersededBy: 8,
			}},
		},
	})
}

func TestWatchButtons(t *testing.T) {
	at := time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC)
	runWatchSuite(t, watchCase[peripherals.ButtonEvent, pimodashv1.WatchButtonsResponse]{
		events: func(f *fixture) *fakeEvents[peripherals.ButtonEvent] { return f.peripherals.events },
		open: func(ctx context.Context, conn *grpc.ClientConn) (grpc.ServerStreamingClient[pimodashv1.WatchButtonsResponse], error) {
			return pimodashv1.NewPeripheralServiceClient(conn).WatchButtons(ctx, &pimodashv1.WatchButtonsRequest{})
		},
		sent: []peripherals.ButtonEvent{
			{Button: "A", Action: peripherals.ButtonPressed, Time: at},
			{Button: "A", Action: peripherals.ButtonReleased, Time: at.Add(120 * time.Millisecond)},
			{Button: "B", Action: peripherals.ButtonPressed, Time: at.Add(time.Second)},
			{Button: "C", Action: peripherals.ButtonReleased, Time: at.Add(2 * time.Second)},
			{Button: "D", Action: peripherals.ButtonPressed, Time: at.Add(3 * time.Second)},
		},
		want: []*pimodashv1.WatchButtonsResponse{
			{Event: &pimodashv1.ButtonEvent{
				Button: pimodashv1.Button_BUTTON_A,
				Action: pimodashv1.ButtonAction_BUTTON_ACTION_PRESSED,
				Time:   timestamppb.New(at),
			}},
			{Event: &pimodashv1.ButtonEvent{
				Button: pimodashv1.Button_BUTTON_A,
				Action: pimodashv1.ButtonAction_BUTTON_ACTION_RELEASED,
				Time:   timestamppb.New(at.Add(120 * time.Millisecond)),
			}},
			{Event: &pimodashv1.ButtonEvent{
				Button: pimodashv1.Button_BUTTON_B,
				Action: pimodashv1.ButtonAction_BUTTON_ACTION_PRESSED,
				Time:   timestamppb.New(at.Add(time.Second)),
			}},
			{Event: &pimodashv1.ButtonEvent{
				Button: pimodashv1.Button_BUTTON_C,
				Action: pimodashv1.ButtonAction_BUTTON_ACTION_RELEASED,
				Time:   timestamppb.New(at.Add(2 * time.Second)),
			}},
			{Event: &pimodashv1.ButtonEvent{
				Button: pimodashv1.Button_BUTTON_D,
				Action: pimodashv1.ButtonAction_BUTTON_ACTION_PRESSED,
				Time:   timestamppb.New(at.Add(3 * time.Second)),
			}},
		},
	})
}

func runWatchSuite[E, R any](t *testing.T, tc watchCase[E, R]) {
	message := func(response *R) proto.Message { return any(response).(proto.Message) }
	subscribed := func(t *testing.T, ctx context.Context, conn *grpc.ClientConn) grpc.ServerStreamingClient[R] {
		t.Helper()
		stream, err := tc.open(ctx, conn)
		require.NoError(t, err)
		_, err = stream.Header()
		require.NoError(t, err)
		return stream
	}
	requireNext := func(t *testing.T, stream grpc.ServerStreamingClient[R], want *R) {
		t.Helper()
		got, err := stream.Recv()
		require.NoError(t, err)
		requireProto(t, message(want), message(got))
	}

	t.Run("delivers events in order", func(t *testing.T) {
		f := newFixture()
		stream := subscribed(t, testContext(t), f.connect(t))
		for _, event := range tc.sent {
			tc.events(f).hub.Publish(event)
		}
		for _, want := range tc.want {
			requireNext(t, stream, want)
		}
	})

	t.Run("every watcher receives every event", func(t *testing.T) {
		f := newFixture()
		conn := f.connect(t)
		first := subscribed(t, testContext(t), conn)
		second := subscribed(t, testContext(t), conn)
		for _, event := range tc.sent {
			tc.events(f).hub.Publish(event)
		}
		for _, want := range tc.want {
			requireNext(t, first, want)
			requireNext(t, second, want)
		}
	})

	t.Run("slow client is dropped with resource exhausted", func(t *testing.T) {
		f := newFixture()
		hub := events.NewHub[E](1)
		overflowed := hub.Subscribe()
		hub.Publish(tc.sent[0])
		hub.Publish(tc.sent[1])
		require.True(t, overflowed.Overflowed())
		tc.events(f).prepared = overflowed

		stream, err := tc.open(testContext(t), f.connect(t))
		require.NoError(t, err)
		requireNext(t, stream, tc.want[0])
		_, err = stream.Recv()
		requireCode(t, codes.ResourceExhausted, err)
		require.Equal(t, "client is not reading events fast enough", status.Convert(err).Message())
	})

	t.Run("hub shutdown ends the stream with unavailable", func(t *testing.T) {
		f := newFixture()
		conn := f.connect(t)
		stream := subscribed(t, testContext(t), conn)
		hub := tc.events(f).hub
		hub.Publish(tc.sent[0])
		hub.Publish(tc.sent[1])
		hub.Close()

		requireNext(t, stream, tc.want[0])
		requireNext(t, stream, tc.want[1])
		_, err := stream.Recv()
		requireCode(t, codes.Unavailable, err)
		require.Equal(t, "server is shutting down", status.Convert(err).Message())

		late, err := tc.open(testContext(t), conn)
		require.NoError(t, err)
		_, err = late.Recv()
		requireCode(t, codes.Unavailable, err)
	})

	t.Run("client cancel releases the subscription", func(t *testing.T) {
		f := newFixture()
		ctx, cancel := context.WithCancel(testContext(t))
		stream := subscribed(t, ctx, f.connect(t))
		sub := requireHanded(t, tc.events(f))

		cancel()
		_, err := stream.Recv()
		requireCode(t, codes.Canceled, err)
		requireReleased(t, sub)
		requireFinishedWith(t, f, codes.Canceled)
	})

	t.Run("client deadline releases the subscription", func(t *testing.T) {
		f := newFixture()
		ctx, cancel := context.WithTimeout(testContext(t), testShortDeadline)
		defer cancel()
		stream := subscribed(t, ctx, f.connect(t))
		sub := requireHanded(t, tc.events(f))

		_, err := stream.Recv()
		requireCode(t, codes.DeadlineExceeded, err)
		requireReleased(t, sub)
	})
}

func requireHanded[E any](t *testing.T, source *fakeEvents[E]) *events.Subscription[E] {
	t.Helper()
	select {
	case sub := <-source.handed:
		return sub
	case <-time.After(testTimeout):
		require.FailNow(t, "no subscription was handed out")
		return nil
	}
}

func requireReleased[E any](t *testing.T, sub *events.Subscription[E]) {
	t.Helper()
	select {
	case _, open := <-sub.C():
		require.False(t, open)
	case <-time.After(testTimeout):
		require.FailNow(t, "subscription was not released")
	}
}

func requireFinishedWith(t *testing.T, f *fixture, code codes.Code) {
	t.Helper()
	require.Eventually(t, func() bool {
		return strings.Contains(f.logs.String(), `"grpc.code":"`+code.String()+`"`)
	}, testTimeout, time.Millisecond)
}
