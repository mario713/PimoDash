package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/durationpb"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
)

const (
	testBlinkOn  = 250 * time.Millisecond
	testBlinkOff = 750 * time.Millisecond
)

func TestSetLed(t *testing.T) {
	f := newFixture()
	client := pimodashv1.NewPeripheralServiceClient(f.connect(t))

	_, err := client.SetLed(testContext(t), &pimodashv1.SetLedRequest{On: true})
	require.NoError(t, err)
	_, err = client.SetLed(testContext(t), &pimodashv1.SetLedRequest{})
	require.NoError(t, err)

	require.Equal(t, []any{setLEDCall{On: true}, setLEDCall{On: false}}, f.peripherals.takeCalls())
}

func TestBlinkLed(t *testing.T) {
	cases := map[string]struct {
		request *pimodashv1.BlinkLedRequest
		want    blinkLEDCall
	}{
		"typical": {
			&pimodashv1.BlinkLedRequest{OnTime: durationpb.New(testBlinkOn), OffTime: durationpb.New(testBlinkOff), Count: 5},
			blinkLEDCall{On: testBlinkOn, Off: testBlinkOff, Count: 5},
		},
		"shortest forever": {
			&pimodashv1.BlinkLedRequest{OnTime: durationpb.New(10 * time.Millisecond), OffTime: durationpb.New(10 * time.Millisecond)},
			blinkLEDCall{On: 10 * time.Millisecond, Off: 10 * time.Millisecond},
		},
		"longest and most": {
			&pimodashv1.BlinkLedRequest{OnTime: durationpb.New(time.Hour), OffTime: durationpb.New(time.Hour), Count: 100000},
			blinkLEDCall{On: time.Hour, Off: time.Hour, Count: 100000},
		},
		"sub-millisecond precision": {
			&pimodashv1.BlinkLedRequest{OnTime: durationpb.New(1500*time.Millisecond + 7*time.Nanosecond), OffTime: durationpb.New(testBlinkOff)},
			blinkLEDCall{On: 1500*time.Millisecond + 7*time.Nanosecond, Off: testBlinkOff},
		},
	}
	f := newFixture()
	client := pimodashv1.NewPeripheralServiceClient(f.connect(t))
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := client.BlinkLed(testContext(t), tc.request)
			require.NoError(t, err)
			require.Equal(t, []any{tc.want}, f.peripherals.takeCalls())
		})
	}
}
