package server_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	reflectionpb "google.golang.org/grpc/reflection/grpc_reflection_v1"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
	"github.com/mario713/pimodash/internal/peripherals"
)

const testToken = "test-token-5c1d9e"

func withAuthorization(ctx context.Context, value string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "authorization", value)
}

func TestBearerTokenIsRequired(t *testing.T) {
	cases := map[string]struct {
		authorization []string
		want          codes.Code
	}{
		"no header":             {nil, codes.Unauthenticated},
		"wrong token":           {[]string{"Bearer not-the-token"}, codes.Unauthenticated},
		"token prefix":          {[]string{"Bearer " + testToken[:len(testToken)-1]}, codes.Unauthenticated},
		"token with suffix":     {[]string{"Bearer " + testToken + "x"}, codes.Unauthenticated},
		"empty token":           {[]string{"Bearer "}, codes.Unauthenticated},
		"wrong scheme":          {[]string{"Basic " + testToken}, codes.Unauthenticated},
		"token without scheme":  {[]string{testToken}, codes.Unauthenticated},
		"right token":           {[]string{"Bearer " + testToken}, codes.OK},
		"lowercase scheme":      {[]string{"bearer " + testToken}, codes.OK},
		"first header decides":  {[]string{"Bearer not-the-token", "Bearer " + testToken}, codes.Unauthenticated},
		"wrong case in a token": {[]string{"Bearer TEST-TOKEN-5C1D9E"}, codes.Unauthenticated},
	}
	f := newFixture()
	f.options.AuthToken = testToken
	conn := f.connect(t)
	displayClient := pimodashv1.NewDisplayServiceClient(conn)
	peripheral := pimodashv1.NewPeripheralServiceClient(conn)
	assetClient := pimodashv1.NewAssetServiceClient(conn)

	for name, tc := range cases {
		authorized := func(t *testing.T) context.Context {
			ctx := testContext(t)
			for _, value := range tc.authorization {
				ctx = withAuthorization(ctx, value)
			}
			return ctx
		}
		t.Run(name+"/unary", func(t *testing.T) {
			_, err := displayClient.SetBorder(authorized(t), &pimodashv1.SetBorderRequest{Ink: pimodashv1.Ink_INK_BLACK})
			requireCode(t, tc.want, err)
			require.Len(t, f.display.takeCalls(), callsWhen(tc.want))
		})
		t.Run(name+"/client stream", func(t *testing.T) {
			err := upload(authorized(t), assetClient, uploadHeader("photo.png"), uploadChunk([]byte("data")))
			requireCode(t, tc.want, err)
			require.Len(t, f.assets.takeCalls(), callsWhen(tc.want))
		})
		t.Run(name+"/server stream", func(t *testing.T) {
			ctx, cancel := context.WithCancel(authorized(t))
			defer cancel()
			stream, err := peripheral.WatchButtons(ctx, &pimodashv1.WatchButtonsRequest{})
			require.NoError(t, err)
			if tc.want == codes.OK {
				_, err = stream.Header()
				require.NoError(t, err)
				f.peripherals.events.hub.Publish(peripherals.ButtonEvent{Button: "A", Action: peripherals.ButtonPressed})
			}
			_, err = stream.Recv()
			requireCode(t, tc.want, err)
		})
	}

	require.NotContains(t, f.logs.String(), testToken)
}

func TestRequestsAreNotReadBeforeTheTokenIsChecked(t *testing.T) {
	const limit = 2048
	f := newFixture()
	f.options.AuthToken = testToken
	f.options.MaxMessageBytes = limit
	conn := f.connect(t)
	client := pimodashv1.NewDisplayServiceClient(conn)
	oversized := &pimodashv1.ShowImageRequest{
		Source: &pimodashv1.ShowImageRequest_Data{Data: bytes.Repeat([]byte{1}, 2*limit)},
	}

	_, err := client.ShowImage(testContext(t), oversized)
	requireCode(t, codes.Unauthenticated, err)

	_, err = client.ShowImage(withAuthorization(testContext(t), "Bearer "+testToken), oversized)
	requireCode(t, codes.ResourceExhausted, err)

	_, err = client.SetBorder(testContext(t), &pimodashv1.SetBorderRequest{})
	requireCode(t, codes.Unauthenticated, err)

	require.Empty(t, f.display.takeCalls())
}

func callsWhen(code codes.Code) int {
	if code == codes.OK {
		return 1
	}
	return 0
}

func TestHealthIsExemptFromAuth(t *testing.T) {
	f := newFixture()
	f.options.AuthToken = testToken
	f.options.Reflection = true
	conn := f.connect(t)

	response, err := healthpb.NewHealthClient(conn).Check(testContext(t), &healthpb.HealthCheckRequest{})
	require.NoError(t, err)
	require.Equal(t, healthpb.HealthCheckResponse_SERVING, response.GetStatus())

	watch, err := healthpb.NewHealthClient(conn).Watch(testContext(t), &healthpb.HealthCheckRequest{Service: "pimodash.v1.DisplayService"})
	require.NoError(t, err)
	update, err := watch.Recv()
	require.NoError(t, err)
	require.Equal(t, healthpb.HealthCheckResponse_SERVING, update.GetStatus())

	reflectionStream, err := reflectionpb.NewServerReflectionClient(conn).ServerReflectionInfo(testContext(t))
	require.NoError(t, err)
	_, err = reflectionStream.Recv()
	requireCode(t, codes.Unauthenticated, err)
}

func TestNoAuthWithoutAToken(t *testing.T) {
	f := newFixture()
	conn := f.connect(t)

	_, err := pimodashv1.NewDisplayServiceClient(conn).SetBorder(testContext(t), &pimodashv1.SetBorderRequest{Ink: pimodashv1.Ink_INK_BLACK})
	require.NoError(t, err)

	_, err = pimodashv1.NewDisplayServiceClient(conn).SetBorder(withAuthorization(testContext(t), "Bearer anything"), &pimodashv1.SetBorderRequest{Ink: pimodashv1.Ink_INK_BLACK})
	require.NoError(t, err)

	require.Len(t, f.display.takeCalls(), 2)
}
