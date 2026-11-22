package config

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"log/slog"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
)

func serveFlags(t *testing.T, args ...string) *pflag.FlagSet {
	t.Helper()
	flags := pflag.NewFlagSet("serve", pflag.ContinueOnError)
	flags.String("config", "", "")
	flags.String(FlagListen, "", "")
	flags.String(FlagDriver, "", "")
	flags.String(FlagModel, "", "")
	flags.String(FlagLogLevel, "", "")
	require.NoError(t, flags.Parse(args))
	return flags
}

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func withToken(cfg Config) Config {
	cfg.Server.Auth.Token = "secret"
	return cfg
}

func TestDefaultsAreValidAndNeedOnlyAToken(t *testing.T) {
	require.NoError(t, Default().Validate())
	_, err := Default().Server.Auth.ResolveToken()
	require.ErrorContains(t, err, "server.auth.mode is token")

	require.NoError(t, withToken(Default()).Validate())
	token, err := withToken(Default()).Server.Auth.ResolveToken()
	require.NoError(t, err)
	require.Equal(t, "secret", token)
}

func TestLoadAppliesDefaults(t *testing.T) {
	cfg, err := Load("", serveFlags(t), []string{"PIMODASH_SERVER__AUTH__TOKEN=secret"})
	require.NoError(t, err)
	require.Equal(t, withToken(Default()), cfg)
}

func TestLoadLayersFileEnvironmentAndFlags(t *testing.T) {
	path := writeFile(t, "config.yaml", `
server:
  listen: 127.0.0.1:6000
  max_message_bytes: 1048576
  reflection: false
  auth:
    mode: none
display:
  driver: mock
  model: impression-7.3-spectra6
  rotation: 90
  flip_horizontal: true
  border: black
  dither: atkinson
  saturation: 0.25
  min_refresh_interval: 1m30s
  max_image_pixels: 1000000
  mock_dir: /tmp/frames
assets:
  dir: /tmp/assets
  max_asset_bytes: 1024
  max_total_bytes: 4096
peripherals:
  button_debounce: 50ms
log:
  level: debug
  format: json
`)
	environ := []string{
		"PIMODASH_SERVER__LISTEN=127.0.0.1:7000",
		"PIMODASH_DISPLAY__ROTATION=180",
		"PIMODASH_DISPLAY__FLIP_VERTICAL=true",
		"PIMODASH_DISPLAY__MIN_REFRESH_INTERVAL=45s",
		"PIMODASH_ASSETS__MAX_TOTAL_BYTES=8192",
		"UNRELATED=1",
	}
	cfg, err := Load(path, serveFlags(t, "--listen", "127.0.0.1:8000", "--log-level", "warn"), environ)
	require.NoError(t, err)

	require.Equal(t, Config{
		Server: Server{
			Listen:          "127.0.0.1:8000",
			MaxMessageBytes: 1 << 20,
			Reflection:      false,
			Auth:            Auth{Mode: AuthNone},
		},
		Display: Display{
			Driver:             "mock",
			Model:              inky.ModelImpression73Spectra,
			Rotation:           180,
			FlipHorizontal:     true,
			FlipVertical:       true,
			Border:             "black",
			Dither:             "atkinson",
			Saturation:         0.25,
			MinRefreshInterval: 45 * time.Second,
			MaxImagePixels:     1_000_000,
			MockDir:            "/tmp/frames",
		},
		Assets:      Assets{Dir: "/tmp/assets", MaxAssetBytes: 1024, MaxTotalBytes: 8192},
		Peripherals: Peripherals{ButtonDebounce: 50 * time.Millisecond},
		Log:         Log{Level: "warn", Format: LogJSON},
	}, cfg)
}

func TestLoadWithoutATokenLeavesItToTheServer(t *testing.T) {
	cfg, err := Load("", serveFlags(t), nil)
	require.NoError(t, err)
	require.Equal(t, Default(), cfg)
}

func TestLoadTreatsEmptySectionsAndValuesAsUnset(t *testing.T) {
	path := writeFile(t, "config.yaml", "server:\ndisplay:\n  model:\n  rotation: 90\nassets: ~\n")
	cfg, err := Load(path, serveFlags(t), nil)
	require.NoError(t, err)
	want := Default()
	want.Display.Rotation = 90
	require.Equal(t, want, cfg)

	cfg, err = Load(writeFile(t, "empty.yaml", ""), serveFlags(t), nil)
	require.NoError(t, err)
	require.Equal(t, Default(), cfg)
}

func TestLoadConvertsEnvironmentText(t *testing.T) {
	cfg, err := Load("", serveFlags(t), []string{
		"PIMODASH_SERVER__REFLECTION=false",
		"PIMODASH_SERVER__MAX_MESSAGE_BYTES=1048576",
		"PIMODASH_DISPLAY__SATURATION=0.75",
		"PIMODASH_DISPLAY__MODEL=",
	})
	require.NoError(t, err)
	want := Default()
	want.Server.Reflection = false
	want.Server.MaxMessageBytes = 1 << 20
	want.Display.Saturation = 0.75
	require.Equal(t, want, cfg)
}

func TestLoadFlagsOverrideOnlyWhenSet(t *testing.T) {
	environ := []string{"PIMODASH_SERVER__AUTH__TOKEN=secret", "PIMODASH_DISPLAY__DRIVER=mock"}
	cfg, err := Load("", serveFlags(t), environ)
	require.NoError(t, err)
	require.Equal(t, "mock", cfg.Display.Driver)

	cfg, err = Load("", serveFlags(t, "--driver", "auto", "--model", inky.ModelImpression57), environ)
	require.NoError(t, err)
	require.Equal(t, "auto", cfg.Display.Driver)
	require.Equal(t, inky.ModelImpression57, cfg.Display.Model)
}

func TestLoadRejectsBadInput(t *testing.T) {
	token := "PIMODASH_SERVER__AUTH__TOKEN=secret"
	cases := []struct {
		name    string
		file    string
		environ []string
		want    string
	}{
		{name: "unknown file key", file: "server:\n  lisen: 1.2.3.4:5\n", environ: []string{token}, want: "lisen"},
		{name: "unknown section", file: "sever:\n  listen: 1.2.3.4:5\n", environ: []string{token}, want: "sever"},
		{name: "unknown environment key", environ: []string{token, "PIMODASH_DISPLAY__ROTATE=90"}, want: "environment variable PIMODASH_DISPLAY__ROTATE does not name a setting"},
		{name: "environment key naming a section", environ: []string{token, "PIMODASH_SERVER=open"}, want: "environment variable PIMODASH_SERVER does not name a setting"},
		{name: "environment key with one underscore", environ: []string{token, "PIMODASH_LOG_LEVEL=debug"}, want: "PIMODASH_LOG_LEVEL"},
		{name: "fractional number", file: "display:\n  rotation: 90.5\n", environ: []string{token}, want: "90.5 is not a whole number"},
		{name: "fractional number from the environment", environ: []string{token, "PIMODASH_DISPLAY__ROTATION=90.5"}, want: "rotation"},
		{name: "number too large for its setting", file: "server:\n  max_message_bytes: 3000000000\n", environ: []string{token}, want: "does not fit a 32-bit number"},
		{name: "number beyond every setting", file: "assets:\n  max_total_bytes: 18446744073709551615\n", environ: []string{token}, want: "too large"},
		{name: "number in exponent form beyond range", file: "assets:\n  max_total_bytes: 1e30\n", environ: []string{token}, want: "max_total_bytes"},
		{name: "number where text is expected", file: "server:\n  listen: 50051\n", environ: []string{token}, want: "listen"},
		{name: "text where a switch is expected", file: "server:\n  reflection: maybe\n", environ: []string{token}, want: "reflection"},
		{name: "number where a switch is expected", file: "server:\n  reflection: 1\n", environ: []string{token}, want: "reflection"},
		{name: "list where a value is expected", file: "display:\n  model: [impression-7.3]\n", environ: []string{token}, want: "model"},
		{name: "value where a section is expected", file: "server: open\n", environ: []string{token}, want: "server"},
		{name: "duration without unit", file: "display:\n  min_refresh_interval: 30\n", environ: []string{token}, want: "needs a unit"},
		{name: "malformed duration", file: "display:\n  min_refresh_interval: soon\n", environ: []string{token}, want: "soon"},
		{name: "non numeric size", environ: []string{token, "PIMODASH_ASSETS__MAX_ASSET_BYTES=big"}, want: "max_asset_bytes"},
		{name: "malformed yaml", file: "server: [", environ: []string{token}, want: "load"},
		{name: "validation failure", file: "display:\n  rotation: 45\n", environ: []string{token}, want: "display.rotation"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := ""
			if tc.file != "" {
				path = writeFile(t, "config.yaml", tc.file)
			}
			_, err := Load(path, serveFlags(t), tc.environ)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestLoadRejectsMissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "absent.yaml"), serveFlags(t), nil)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestValidateReportsEveryProblem(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{"listen without port", func(c *Config) { c.Server.Listen = "localhost" }, "server.listen"},
		{"named port", func(c *Config) { c.Server.Listen = "localhost:grpc" }, "port number between 0 and 65535"},
		{"port out of range", func(c *Config) { c.Server.Listen = "localhost:70000" }, "port number between 0 and 65535"},
		{"negative port", func(c *Config) { c.Server.Listen = "localhost:-1" }, "port number between 0 and 65535"},
		{"relative socket", func(c *Config) { c.Server.Listen = "unix://run/pimodash.sock" }, "absolute socket path"},
		{"socket with one slash", func(c *Config) { c.Server.Listen = "unix:/run/pimodash.sock" }, "absolute socket path"},
		{"socket without slashes", func(c *Config) { c.Server.Listen = "unix:pimodash.sock" }, "absolute socket path"},
		{"message size", func(c *Config) { c.Server.MaxMessageBytes = 0 }, "server.max_message_bytes"},
		{"auth mode", func(c *Config) { c.Server.Auth.Mode = "basic" }, "server.auth.mode"},
		{"token and file", func(c *Config) { c.Server.Auth.TokenFile = "/etc/pimodash/token" }, "both set"},
		{"token with white space", func(c *Config) { c.Server.Auth.Token = "secret\n" }, "white space"},
		{"blank token", func(c *Config) { c.Server.Auth.Token = " " }, "white space"},
		{"token with mode none", func(c *Config) { c.Server.Auth.Mode = AuthNone }, "mode is none"},
		{"certificate without key", func(c *Config) { c.Server.TLS.CertFile = "cert.pem" }, "set together"},
		{"client ca without certificate", func(c *Config) { c.Server.TLS.ClientCAFile = "ca.pem" }, "client_ca_file needs"},
		{"driver", func(c *Config) { c.Display.Driver = "" }, "display.driver"},
		{"rotation", func(c *Config) { c.Display.Rotation = 45 }, "display.rotation"},
		{"border", func(c *Config) { c.Display.Border = "purple" }, "display.border"},
		{"dither", func(c *Config) { c.Display.Dither = "stucki" }, "display.dither"},
		{"saturation low", func(c *Config) { c.Display.Saturation = -0.1 }, "display.saturation"},
		{"saturation high", func(c *Config) { c.Display.Saturation = 1.1 }, "display.saturation"},
		{"saturation not a number", func(c *Config) { c.Display.Saturation = math.NaN() }, "display.saturation"},
		{"interval", func(c *Config) { c.Display.MinRefreshInterval = -time.Second }, "display.min_refresh_interval"},
		{"pixels", func(c *Config) { c.Display.MaxImagePixels = 0 }, "display.max_image_pixels"},
		{"mock dir", func(c *Config) { c.Display.MockDir = "" }, "display.mock_dir"},
		{"assets dir", func(c *Config) { c.Assets.Dir = "" }, "assets.dir"},
		{"asset size", func(c *Config) { c.Assets.MaxAssetBytes = 0 }, "assets.max_asset_bytes"},
		{"total below asset", func(c *Config) { c.Assets.MaxTotalBytes = c.Assets.MaxAssetBytes - 1 }, "assets.max_total_bytes"},
		{"debounce", func(c *Config) { c.Peripherals.ButtonDebounce = 0 }, "peripherals.button_debounce"},
		{"log level", func(c *Config) { c.Log.Level = "verbose" }, "log.level"},
		{"log format", func(c *Config) { c.Log.Format = "xml" }, "log.format"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := withToken(Default())
			tc.mutate(&cfg)
			require.ErrorContains(t, cfg.Validate(), tc.want)
		})
	}

	cfg := withToken(Default())
	cfg.Display.Rotation = 45
	cfg.Log.Format = "xml"
	err := cfg.Validate()
	require.ErrorContains(t, err, "display.rotation")
	require.ErrorContains(t, err, "log.format")
}

func TestListenAddress(t *testing.T) {
	network, address, err := Default().Server.ListenAddress()
	require.NoError(t, err)
	require.Equal(t, "tcp", network)
	require.Equal(t, ":50051", address)

	network, address, err = Server{Listen: "127.0.0.1:0"}.ListenAddress()
	require.NoError(t, err)
	require.Equal(t, "tcp", network)
	require.Equal(t, "127.0.0.1:0", address)

	network, address, err = Server{Listen: "[::1]:50051"}.ListenAddress()
	require.NoError(t, err)
	require.Equal(t, "tcp", network)
	require.Equal(t, "[::1]:50051", address)

	network, address, err = Server{Listen: "unix:///run/pimodash/pimodash.sock"}.ListenAddress()
	require.NoError(t, err)
	require.Equal(t, "unix", network)
	require.Equal(t, "/run/pimodash/pimodash.sock", address)
}

func TestDisplayAccessors(t *testing.T) {
	display := Display{Rotation: 270, FlipVertical: true, Border: "red"}
	require.Equal(t, imaging.Orientation{Rotation: 270, FlipVertical: true}, display.Orientation())

	ink, err := display.BorderInk()
	require.NoError(t, err)
	require.Equal(t, inky.InkRed, ink)

	modes := map[string]imaging.Dither{
		"floyd-steinberg": imaging.DitherFloydSteinberg,
		"atkinson":        imaging.DitherAtkinson,
		"bayer":           imaging.DitherBayer,
		"none":            imaging.DitherNone,
	}
	for name, want := range modes {
		got, err := Display{Dither: name}.DitherMode()
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
}

func TestSlogLevel(t *testing.T) {
	levels := map[string]slog.Level{
		"debug": slog.LevelDebug,
		"info":  slog.LevelInfo,
		"warn":  slog.LevelWarn,
		"error": slog.LevelError,
	}
	for name, want := range levels {
		got, err := Log{Level: name}.SlogLevel()
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
}

func TestResolveToken(t *testing.T) {
	token, err := Auth{Mode: AuthNone}.ResolveToken()
	require.NoError(t, err)
	require.Empty(t, token)

	token, err = Auth{Mode: AuthToken, Token: "inline"}.ResolveToken()
	require.NoError(t, err)
	require.Equal(t, "inline", token)

	token, err = Auth{Mode: AuthToken, TokenFile: writeFile(t, "token", "  from-file\n")}.ResolveToken()
	require.NoError(t, err)
	require.Equal(t, "from-file", token)

	_, err = Auth{Mode: AuthToken, TokenFile: writeFile(t, "token", " \n")}.ResolveToken()
	require.ErrorContains(t, err, "is empty")

	_, err = Auth{Mode: AuthToken, TokenFile: filepath.Join(t.TempDir(), "absent")}.ResolveToken()
	require.ErrorIs(t, err, os.ErrNotExist)

	_, err = Auth{Mode: AuthToken}.ResolveToken()
	require.ErrorContains(t, err, "set server.auth.token or server.auth.token_file")
}

func certificate(t *testing.T) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "pimodash-test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
}

func TestTLSLoad(t *testing.T) {
	conf, err := TLS{}.Load()
	require.NoError(t, err)
	require.Nil(t, conf)

	certPEM, keyPEM := certificate(t)
	cert := writeFile(t, "cert.pem", string(certPEM))
	key := writeFile(t, "key.pem", string(keyPEM))

	conf, err = TLS{CertFile: cert, KeyFile: key}.Load()
	require.NoError(t, err)
	require.Len(t, conf.Certificates, 1)
	require.Equal(t, uint16(tls.VersionTLS13), conf.MinVersion)
	require.Equal(t, tls.NoClientCert, conf.ClientAuth)

	conf, err = TLS{CertFile: cert, KeyFile: key, ClientCAFile: cert}.Load()
	require.NoError(t, err)
	require.Equal(t, tls.RequireAndVerifyClientCert, conf.ClientAuth)
	require.NotNil(t, conf.ClientCAs)

	_, err = TLS{CertFile: cert, KeyFile: cert}.Load()
	require.ErrorContains(t, err, "certificate")

	_, err = TLS{CertFile: cert, KeyFile: key, ClientCAFile: writeFile(t, "ca.pem", "not pem")}.Load()
	require.ErrorContains(t, err, "holds no PEM certificate")

	_, err = TLS{CertFile: cert, KeyFile: key, ClientCAFile: filepath.Join(t.TempDir(), "absent")}.Load()
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestShippedConfigurationsLoad(t *testing.T) {
	packaged, err := Load(filepath.Join("..", "..", "deploy", "config.example.yaml"), serveFlags(t), nil)
	require.NoError(t, err)
	want := Default()
	want.Server.Auth.TokenFile = "/etc/pimodash/token"
	want.Display.MockDir = "/var/lib/pimodash/mock"
	require.Equal(t, want, packaged)

	development, err := Load(filepath.Join("..", "..", "deploy", "config.dev.yaml"), serveFlags(t), nil)
	require.NoError(t, err)
	require.Equal(t, AuthNone, development.Server.Auth.Mode)
	require.Equal(t, "127.0.0.1:50051", development.Server.Listen)
	require.Equal(t, "mock", development.Display.Driver)
	require.Equal(t, inky.ModelImpression73Spectra, development.Display.Model)
}
