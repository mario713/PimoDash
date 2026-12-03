package server_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
	"github.com/mario713/pimodash/internal/errs"
)

var (
	errNotFound     = fmt.Errorf("%w: asset missing.png", errs.ErrNotFound)
	errUnclassified = errors.New("spi: transfer failed")
)

func TestDomainErrorsMapToStatusCodes(t *testing.T) {
	cases := map[string]struct {
		err  error
		want codes.Code
	}{
		"invalid argument":       {fmt.Errorf("%w: region is outside the canvas", errs.ErrInvalidArgument), codes.InvalidArgument},
		"not found":              {errNotFound, codes.NotFound},
		"failed precondition":    {fmt.Errorf("%w: panel has no led", errs.ErrFailedPrecondition), codes.FailedPrecondition},
		"resource exhausted":     {fmt.Errorf("%w: store is full", errs.ErrResourceExhausted), codes.ResourceExhausted},
		"unavailable":            {fmt.Errorf("%w: display is shutting down", errs.ErrUnavailable), codes.Unavailable},
		"canceled":               {fmt.Errorf("display: wait for refresh: %w", context.Canceled), codes.Canceled},
		"deadline exceeded":      {fmt.Errorf("display: wait for refresh: %w", context.DeadlineExceeded), codes.DeadlineExceeded},
		"unclassified":           {errUnclassified, codes.Internal},
		"doubly wrapped":         {fmt.Errorf("display: show image: %w", errNotFound), codes.NotFound},
		"bare sentinel":          {errs.ErrUnavailable, codes.Unavailable},
		"classified beats cause": {fmt.Errorf("%w: %w", errs.ErrFailedPrecondition, context.Canceled), codes.FailedPrecondition},
	}
	f := newFixture()
	client := pimodashv1.NewAssetServiceClient(f.connect(t))
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f.assets.failWith(tc.err)
			_, err := client.DeleteAsset(testContext(t), &pimodashv1.DeleteAssetRequest{Id: "missing.png"})
			requireCode(t, tc.want, err)
			if tc.want != codes.Internal {
				require.Equal(t, tc.err.Error(), status.Convert(err).Message())
			}
		})
	}
}

func TestUnclassifiedErrorsAreLoggedAndNotSentToTheClient(t *testing.T) {
	f := newFixture()
	f.assets.failWith(errUnclassified)
	client := pimodashv1.NewAssetServiceClient(f.connect(t))

	_, err := client.DeleteAsset(testContext(t), &pimodashv1.DeleteAssetRequest{Id: "missing.png"})
	requireCode(t, codes.Internal, err)
	require.Equal(t, "internal error", status.Convert(err).Message())
	require.Empty(t, status.Convert(err).Details())
	require.Eventually(t, func() bool {
		return strings.Contains(f.logs.String(), errUnclassified.Error())
	}, testTimeout, time.Millisecond)
}

func TestEveryHandlerMapsDomainErrors(t *testing.T) {
	failure := fmt.Errorf("%w: not now", errs.ErrFailedPrecondition)
	f := newFixture()
	f.host.failWith(failure)
	f.display.failWith(failure)
	f.assets.failWith(failure)
	f.peripherals.failWith(failure)
	conn := f.connect(t)
	device := pimodashv1.NewDeviceServiceClient(conn)
	displayClient := pimodashv1.NewDisplayServiceClient(conn)
	assetClient := pimodashv1.NewAssetServiceClient(conn)
	peripheral := pimodashv1.NewPeripheralServiceClient(conn)
	imageSource := &pimodashv1.ShowImageRequest_AssetId{AssetId: "photo.png"}

	calls := map[string]func(context.Context) error{
		"GetDeviceInfo": func(ctx context.Context) error {
			_, err := device.GetDeviceInfo(ctx, &pimodashv1.GetDeviceInfoRequest{})
			return err
		},
		"Clear": func(ctx context.Context) error {
			_, err := displayClient.Clear(ctx, &pimodashv1.ClearRequest{})
			return err
		},
		"Draw": func(ctx context.Context) error {
			_, err := displayClient.Draw(ctx, &pimodashv1.DrawRequest{Ops: []*pimodashv1.DrawOp{
				rectOp(&pimodashv1.DrawRect{Bounds: pbRect(0, 0, 1, 1), Fill: inkPaint(pimodashv1.Ink_INK_BLACK)}),
			}})
			return err
		},
		"Refresh": func(ctx context.Context) error {
			_, err := displayClient.Refresh(ctx, &pimodashv1.RefreshRequest{})
			return err
		},
		"ShowImage": func(ctx context.Context) error {
			_, err := displayClient.ShowImage(ctx, &pimodashv1.ShowImageRequest{Source: imageSource})
			return err
		},
		"SetOrientation": func(ctx context.Context) error {
			_, err := displayClient.SetOrientation(ctx, &pimodashv1.SetOrientationRequest{Rotation: pimodashv1.Rotation_ROTATION_90})
			return err
		},
		"SetBorder": func(ctx context.Context) error {
			_, err := displayClient.SetBorder(ctx, &pimodashv1.SetBorderRequest{Ink: pimodashv1.Ink_INK_WHITE})
			return err
		},
		"GetPreview": func(ctx context.Context) error {
			_, err := displayClient.GetPreview(ctx, &pimodashv1.GetPreviewRequest{})
			return err
		},
		"UploadAsset": func(ctx context.Context) error {
			return upload(ctx, assetClient, uploadHeader("photo.png"), uploadChunk([]byte("data")))
		},
		"ListAssets": func(ctx context.Context) error {
			_, err := assetClient.ListAssets(ctx, &pimodashv1.ListAssetsRequest{})
			return err
		},
		"DeleteAsset": func(ctx context.Context) error {
			_, err := assetClient.DeleteAsset(ctx, &pimodashv1.DeleteAssetRequest{Id: "photo.png"})
			return err
		},
		"SetLed": func(ctx context.Context) error {
			_, err := peripheral.SetLed(ctx, &pimodashv1.SetLedRequest{On: true})
			return err
		},
		"BlinkLed": func(ctx context.Context) error {
			_, err := peripheral.BlinkLed(ctx, &pimodashv1.BlinkLedRequest{
				OnTime:  durationpb.New(testBlinkOn),
				OffTime: durationpb.New(testBlinkOff),
			})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			err := call(testContext(t))
			requireCode(t, codes.FailedPrecondition, err)
			require.Equal(t, failure.Error(), status.Convert(err).Message())
		})
	}
}

func upload(ctx context.Context, client pimodashv1.AssetServiceClient, messages ...*pimodashv1.UploadAssetRequest) error {
	_, err := uploadAsset(ctx, client, messages...)
	return err
}

func uploadAsset(ctx context.Context, client pimodashv1.AssetServiceClient, messages ...*pimodashv1.UploadAssetRequest) (*pimodashv1.UploadAssetResponse, error) {
	stream, err := client.UploadAsset(ctx)
	if err != nil {
		return nil, err
	}
	return sendAll(stream, messages)
}

func sendAll(stream grpc.ClientStreamingClient[pimodashv1.UploadAssetRequest, pimodashv1.UploadAssetResponse], messages []*pimodashv1.UploadAssetRequest) (*pimodashv1.UploadAssetResponse, error) {
	for _, message := range messages {
		if err := stream.Send(message); err != nil {
			break
		}
	}
	return stream.CloseAndRecv()
}
