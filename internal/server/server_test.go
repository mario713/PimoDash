package server_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	reflectionpb "google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/grpc/status"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
	"github.com/mario713/pimodash/internal/events"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/peripherals"
	"github.com/mario713/pimodash/internal/render"
	"github.com/mario713/pimodash/internal/server"
)

var serviceNames = []string{
	"pimodash.v1.DeviceService",
	"pimodash.v1.DisplayService",
	"pimodash.v1.AssetService",
	"pimodash.v1.PeripheralService",
}

func TestNewRequiresEveryDependency(t *testing.T) {
	cases := map[string]struct {
		breakIt func(*fixture)
		want    string
	}{
		"logger":      {func(f *fixture) { f.deps.Logger = nil }, "logger"},
		"host":        {func(f *fixture) { f.deps.Host = nil }, "host"},
		"display":     {func(f *fixture) { f.deps.Display = nil }, "display"},
		"assets":      {func(f *fixture) { f.deps.Assets = nil }, "assets"},
		"peripherals": {func(f *fixture) { f.deps.Peripherals = nil }, "peripherals"},
		"spec":        {func(f *fixture) { f.deps.Spec = inky.Spec{} }, "spec"},
		"zero limit":  {func(f *fixture) { f.options.MaxMessageBytes = 0 }, "max message bytes"},
		"negative":    {func(f *fixture) { f.options.MaxMessageBytes = -1 }, "max message bytes"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture()
			tc.breakIt(f)
			srv, err := server.New(f.deps, f.options)
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, srv)
		})
	}
}

func TestNewRegistersTheFourServices(t *testing.T) {
	f := newFixture()
	srv, err := server.New(f.deps, f.options)
	require.NoError(t, err)
	registered := srv.GetServiceInfo()
	for _, name := range serviceNames {
		require.Contains(t, registered, name)
	}
	require.Contains(t, registered, "grpc.health.v1.Health")
	require.Len(t, registered, len(serviceNames)+1)
}

func TestHealthReportsServing(t *testing.T) {
	f := newFixture()
	client := healthpb.NewHealthClient(f.connect(t))
	for _, service := range append([]string{""}, serviceNames...) {
		response, err := client.Check(testContext(t), &healthpb.HealthCheckRequest{Service: service})
		require.NoError(t, err, service)
		require.Equal(t, healthpb.HealthCheckResponse_SERVING, response.GetStatus(), service)
	}
	_, err := client.Check(testContext(t), &healthpb.HealthCheckRequest{Service: "pimodash.v1.Unknown"})
	requireCode(t, codes.NotFound, err)
}

func TestReflectionIsOptional(t *testing.T) {
	listServices := func(t *testing.T, enabled bool) ([]string, error) {
		f := newFixture()
		f.options.Reflection = enabled
		stream, err := reflectionpb.NewServerReflectionClient(f.connect(t)).ServerReflectionInfo(testContext(t))
		require.NoError(t, err)
		require.NoError(t, stream.Send(&reflectionpb.ServerReflectionRequest{
			MessageRequest: &reflectionpb.ServerReflectionRequest_ListServices{},
		}))
		response, err := stream.Recv()
		if err != nil {
			return nil, err
		}
		var names []string
		for _, service := range response.GetListServicesResponse().GetService() {
			names = append(names, service.GetName())
		}
		return names, nil
	}

	t.Run("enabled", func(t *testing.T) {
		names, err := listServices(t, true)
		require.NoError(t, err)
		for _, name := range serviceNames {
			require.Contains(t, names, name)
		}
	})
	t.Run("disabled", func(t *testing.T) {
		_, err := listServices(t, false)
		requireCode(t, codes.Unimplemented, err)
	})
}

func TestTLSCredentialsAreApplied(t *testing.T) {
	certificate, pool := selfSignedCertificate(t, "pimodash.test")
	f := newFixture()
	f.options.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS13}
	listener := f.serve(t)

	t.Run("tls client is served", func(t *testing.T) {
		conn := dial(t, listener, credentials.NewTLS(&tls.Config{RootCAs: pool, ServerName: "pimodash.test", MinVersion: tls.VersionTLS13}))
		response, err := healthpb.NewHealthClient(conn).Check(testContext(t), &healthpb.HealthCheckRequest{})
		require.NoError(t, err)
		require.Equal(t, healthpb.HealthCheckResponse_SERVING, response.GetStatus())
	})
	t.Run("plaintext client is refused", func(t *testing.T) {
		conn := dial(t, listener, insecure.NewCredentials())
		_, err := healthpb.NewHealthClient(conn).Check(testContext(t), &healthpb.HealthCheckRequest{})
		requireCode(t, codes.Unavailable, err)
	})
}

func selfSignedCertificate(t *testing.T, name string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: name},
		DNSNames:              []string{name},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	parsed, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

func TestMessageSizeLimit(t *testing.T) {
	const limit = 2048
	f := newFixture()
	f.options.MaxMessageBytes = limit
	conn := f.connect(t)

	t.Run("unary request above the limit is rejected", func(t *testing.T) {
		_, err := pimodashv1.NewDisplayServiceClient(conn).ShowImage(testContext(t), &pimodashv1.ShowImageRequest{
			Source: &pimodashv1.ShowImageRequest_Data{Data: bytes.Repeat([]byte{1}, 2*limit)},
		})
		requireCode(t, codes.ResourceExhausted, err)
		require.Empty(t, f.display.takeCalls())
	})
	t.Run("unary request below the limit is served", func(t *testing.T) {
		_, err := pimodashv1.NewDisplayServiceClient(conn).ShowImage(testContext(t), &pimodashv1.ShowImageRequest{
			Source: &pimodashv1.ShowImageRequest_Data{Data: bytes.Repeat([]byte{1}, limit/2)},
		})
		require.NoError(t, err)
		require.Len(t, f.display.takeCalls(), 1)
	})
	t.Run("stream message above the limit aborts the upload", func(t *testing.T) {
		stream, err := pimodashv1.NewAssetServiceClient(conn).UploadAsset(testContext(t))
		require.NoError(t, err)
		require.NoError(t, stream.Send(uploadHeader("big.png")))
		require.NoError(t, stream.Send(uploadChunk(bytes.Repeat([]byte{1}, 2*limit))))
		_, err = stream.CloseAndRecv()
		requireCode(t, codes.ResourceExhausted, err)
		require.Equal(t, []any{putCall{ID: "big.png", Content: []byte{}, ReadCode: codes.ResourceExhausted}}, f.assets.takeCalls())
	})
}

type panickingDisplay struct {
	*fakeDisplay
}

func (panickingDisplay) Clear(context.Context, render.Paint) error {
	panic("display exploded")
}

type panickingPeripherals struct {
	*fakePeripherals
}

func (panickingPeripherals) SubscribeButtons() *events.Subscription[peripherals.ButtonEvent] {
	panic("buttons exploded")
}

func TestHandlerPanicBecomesInternal(t *testing.T) {
	f := newFixture()
	f.deps.Display = panickingDisplay{f.display}
	f.deps.Peripherals = panickingPeripherals{f.peripherals}
	conn := f.connect(t)

	t.Run("unary", func(t *testing.T) {
		_, err := pimodashv1.NewDisplayServiceClient(conn).Clear(testContext(t), &pimodashv1.ClearRequest{})
		requireCode(t, codes.Internal, err)
		require.Equal(t, "internal error", status.Convert(err).Message())
		panicRecord := findRecord(t, f.logs, "panic", "display exploded")
		require.Equal(t, "grpc handler panicked", panicRecord["msg"])
		require.Equal(t, "ERROR", panicRecord["level"])
		require.Equal(t, pimodashv1.DisplayService_Clear_FullMethodName, panicRecord["method"])
		require.Contains(t, panicRecord["stack"], "panickingDisplay")
	})
	t.Run("stream", func(t *testing.T) {
		stream, err := pimodashv1.NewPeripheralServiceClient(conn).WatchButtons(testContext(t), &pimodashv1.WatchButtonsRequest{})
		require.NoError(t, err)
		_, err = stream.Recv()
		requireCode(t, codes.Internal, err)
		require.Equal(t, "internal error", status.Convert(err).Message())
		panicRecord := findRecord(t, f.logs, "panic", "buttons exploded")
		require.Equal(t, pimodashv1.PeripheralService_WatchButtons_FullMethodName, panicRecord["method"])
	})
	t.Run("server keeps serving", func(t *testing.T) {
		_, err := pimodashv1.NewDisplayServiceClient(conn).SetBorder(testContext(t), &pimodashv1.SetBorderRequest{Ink: pimodashv1.Ink_INK_BLACK})
		require.NoError(t, err)
	})
}

func findRecord(t *testing.T, logs *logBuffer, key string, value any) map[string]any {
	t.Helper()
	for _, record := range logs.records(t) {
		if record[key] == value {
			return record
		}
	}
	require.Failf(t, "log record not found", "%s=%v in:\n%s", key, value, logs.String())
	return nil
}

func TestCallsAreLoggedWithoutPayloads(t *testing.T) {
	const marker = "PAYLOAD-MARKER-7f3a"
	f := newFixture()
	conn := f.connect(t)
	client := pimodashv1.NewDisplayServiceClient(conn)

	_, err := client.Draw(testContext(t), &pimodashv1.DrawRequest{Ops: []*pimodashv1.DrawOp{textOp(&pimodashv1.DrawText{
		Text:     marker,
		Position: pbPoint(1, 2),
		Size:     12,
		Paint:    inkPaint(pimodashv1.Ink_INK_BLACK),
	})}})
	require.NoError(t, err)

	f.display.failWith(errNotFound)
	_, err = client.ShowImage(testContext(t), &pimodashv1.ShowImageRequest{
		Source: &pimodashv1.ShowImageRequest_Data{Data: []byte(marker)},
	})
	requireCode(t, codes.NotFound, err)

	f.display.failWith(errUnclassified)
	_, err = client.SetBorder(testContext(t), &pimodashv1.SetBorderRequest{Ink: pimodashv1.Ink_INK_RED})
	requireCode(t, codes.Internal, err)

	succeeded := findRecord(t, f.logs, "grpc.method", "Draw")
	require.Equal(t, "finished call", succeeded["msg"])
	require.Equal(t, "INFO", succeeded["level"])
	require.Equal(t, "pimodash.v1.DisplayService", succeeded["grpc.service"])
	require.Equal(t, "OK", succeeded["grpc.code"])
	require.Contains(t, succeeded, "grpc.time_ms")

	rejected := findRecord(t, f.logs, "grpc.method", "ShowImage")
	require.Equal(t, "NotFound", rejected["grpc.code"])
	require.Equal(t, "INFO", rejected["level"])

	failed := findRecord(t, f.logs, "grpc.method", "SetBorder")
	require.Equal(t, "Internal", failed["grpc.code"])
	require.Equal(t, "ERROR", failed["level"])

	require.Len(t, f.logs.records(t), 3)
	require.NotContains(t, f.logs.String(), marker)
}
