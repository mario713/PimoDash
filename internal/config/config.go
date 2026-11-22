package config

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mario713/pimodash/internal/imaging"
	"github.com/mario713/pimodash/internal/inky"
)

const (
	AuthToken = "token"
	AuthNone  = "none"

	LogText = "text"
	LogJSON = "json"

	unixScheme       = "unix:"
	unixSocketPrefix = "unix://"
)

type Config struct {
	Server      Server      `koanf:"server"`
	Display     Display     `koanf:"display"`
	Assets      Assets      `koanf:"assets"`
	Peripherals Peripherals `koanf:"peripherals"`
	Log         Log         `koanf:"log"`
}

type Server struct {
	Listen          string `koanf:"listen"`
	MaxMessageBytes int32  `koanf:"max_message_bytes"`
	Reflection      bool   `koanf:"reflection"`
	Auth            Auth   `koanf:"auth"`
	TLS             TLS    `koanf:"tls"`
}

type Auth struct {
	Mode      string `koanf:"mode"`
	Token     string `koanf:"token"`
	TokenFile string `koanf:"token_file"`
}

type TLS struct {
	CertFile     string `koanf:"cert_file"`
	KeyFile      string `koanf:"key_file"`
	ClientCAFile string `koanf:"client_ca_file"`
}

type Display struct {
	Driver             string        `koanf:"driver"`
	Model              string        `koanf:"model"`
	Rotation           int           `koanf:"rotation"`
	FlipHorizontal     bool          `koanf:"flip_horizontal"`
	FlipVertical       bool          `koanf:"flip_vertical"`
	Border             string        `koanf:"border"`
	Dither             string        `koanf:"dither"`
	Saturation         float64       `koanf:"saturation"`
	MinRefreshInterval time.Duration `koanf:"min_refresh_interval"`
	MaxImagePixels     int32         `koanf:"max_image_pixels"`
	MockDir            string        `koanf:"mock_dir"`
}

type Assets struct {
	Dir           string `koanf:"dir"`
	MaxAssetBytes int64  `koanf:"max_asset_bytes"`
	MaxTotalBytes int64  `koanf:"max_total_bytes"`
}

type Peripherals struct {
	ButtonDebounce time.Duration `koanf:"button_debounce"`
}

type Log struct {
	Level  string `koanf:"level"`
	Format string `koanf:"format"`
}

func Default() Config {
	return Config{
		Server: Server{
			Listen:          ":50051",
			MaxMessageBytes: 16 << 20,
			Reflection:      true,
			Auth:            Auth{Mode: AuthToken},
		},
		Display: Display{
			Driver:             "auto",
			Border:             inky.InkWhite.String(),
			Dither:             "floyd-steinberg",
			Saturation:         0.5,
			MinRefreshInterval: 5 * time.Second,
			MaxImagePixels:     16_000_000,
			MockDir:            filepath.Join(os.TempDir(), "pimodash"),
		},
		Assets: Assets{
			Dir:           "/var/lib/pimodash/assets",
			MaxAssetBytes: 32 << 20,
			MaxTotalBytes: 512 << 20,
		},
		Peripherals: Peripherals{ButtonDebounce: 30 * time.Millisecond},
		Log:         Log{Level: "info", Format: LogText},
	}
}

func (c Config) Validate() error {
	return errors.Join(
		c.Server.validate(),
		c.Display.validate(),
		c.Assets.validate(),
		c.Peripherals.validate(),
		c.Log.validate(),
	)
}

func (s Server) validate() error {
	var problems []error
	if _, _, err := s.ListenAddress(); err != nil {
		problems = append(problems, err)
	}
	if s.MaxMessageBytes < 1 {
		problems = append(problems, fmt.Errorf("server.max_message_bytes must be positive, got %d", s.MaxMessageBytes))
	}
	problems = append(problems, s.Auth.validate(), s.TLS.validate())
	return errors.Join(problems...)
}

func (s Server) ListenAddress() (network, address string, err error) {
	if strings.HasPrefix(s.Listen, unixScheme) {
		path, _ := strings.CutPrefix(s.Listen, unixSocketPrefix)
		if !filepath.IsAbs(path) {
			return "", "", fmt.Errorf("server.listen %q must name an absolute socket path, for example unix:///run/pimodash/pimodash.sock", s.Listen)
		}
		return "unix", path, nil
	}
	_, port, err := net.SplitHostPort(s.Listen)
	if err != nil {
		return "", "", fmt.Errorf("server.listen %q must be host:port or unix:///path: %w", s.Listen, err)
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return "", "", fmt.Errorf("server.listen %q must end in a port number between 0 and 65535", s.Listen)
	}
	return "tcp", s.Listen, nil
}

func (a Auth) validate() error {
	switch a.Mode {
	case AuthNone:
		if a.Token != "" || a.TokenFile != "" {
			return errors.New("server.auth.mode is none but a token is configured; remove the token or set the mode to token")
		}
		return nil
	case AuthToken:
		if a.Token != "" && a.TokenFile != "" {
			return errors.New("server.auth.token and server.auth.token_file are both set; keep one of them")
		}
		if a.Token != strings.TrimSpace(a.Token) {
			return errors.New("server.auth.token must not start or end with white space")
		}
		return nil
	}
	return fmt.Errorf("server.auth.mode %q must be %s or %s", a.Mode, AuthToken, AuthNone)
}

func (a Auth) ResolveToken() (string, error) {
	if a.Mode == AuthNone {
		return "", nil
	}
	if a.Token != "" {
		return a.Token, nil
	}
	if a.TokenFile == "" {
		return "", errors.New("server.auth.mode is token: set server.auth.token or server.auth.token_file, or set server.auth.mode to none to run without authentication")
	}
	raw, err := os.ReadFile(a.TokenFile)
	if err != nil {
		return "", fmt.Errorf("read server.auth.token_file: %w", err)
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return "", fmt.Errorf("server.auth.token_file %s is empty", a.TokenFile)
	}
	return token, nil
}

func (t TLS) validate() error {
	if (t.CertFile == "") != (t.KeyFile == "") {
		return errors.New("server.tls.cert_file and server.tls.key_file must be set together")
	}
	if t.ClientCAFile != "" && t.CertFile == "" {
		return errors.New("server.tls.client_ca_file needs server.tls.cert_file and server.tls.key_file")
	}
	return nil
}

func (t TLS) Load() (*tls.Config, error) {
	if t.CertFile == "" {
		return nil, nil
	}
	certificate, err := tls.LoadX509KeyPair(t.CertFile, t.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("load server.tls certificate: %w", err)
	}
	conf := &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS13}
	if t.ClientCAFile == "" {
		return conf, nil
	}
	pem, err := os.ReadFile(t.ClientCAFile)
	if err != nil {
		return nil, fmt.Errorf("read server.tls.client_ca_file: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("server.tls.client_ca_file %s holds no PEM certificate", t.ClientCAFile)
	}
	conf.ClientCAs = pool
	conf.ClientAuth = tls.RequireAndVerifyClientCert
	return conf, nil
}

func (d Display) validate() error {
	var problems []error
	if d.Driver == "" {
		problems = append(problems, errors.New("display.driver must not be empty"))
	}
	if err := d.Orientation().Validate(); err != nil {
		problems = append(problems, fmt.Errorf("display.rotation: %w", err))
	}
	if _, err := d.BorderInk(); err != nil {
		problems = append(problems, err)
	}
	if _, err := d.DitherMode(); err != nil {
		problems = append(problems, err)
	}
	if math.IsNaN(d.Saturation) || d.Saturation < 0 || d.Saturation > 1 {
		problems = append(problems, fmt.Errorf("display.saturation must be between 0 and 1, got %v", d.Saturation))
	}
	if d.MinRefreshInterval < 0 {
		problems = append(problems, fmt.Errorf("display.min_refresh_interval must not be negative, got %s", d.MinRefreshInterval))
	}
	if d.MaxImagePixels < 1 {
		problems = append(problems, fmt.Errorf("display.max_image_pixels must be positive, got %d", d.MaxImagePixels))
	}
	if d.MockDir == "" {
		problems = append(problems, errors.New("display.mock_dir must not be empty"))
	}
	return errors.Join(problems...)
}

func (d Display) Orientation() imaging.Orientation {
	return imaging.Orientation{Rotation: d.Rotation, FlipHorizontal: d.FlipHorizontal, FlipVertical: d.FlipVertical}
}

func (d Display) BorderInk() (inky.Ink, error) {
	ink, err := inky.ParseInk(d.Border)
	if err != nil {
		return 0, fmt.Errorf("display.border: %w", err)
	}
	return ink, nil
}

func (d Display) DitherMode() (imaging.Dither, error) {
	switch d.Dither {
	case "floyd-steinberg":
		return imaging.DitherFloydSteinberg, nil
	case "atkinson":
		return imaging.DitherAtkinson, nil
	case "bayer":
		return imaging.DitherBayer, nil
	case "none":
		return imaging.DitherNone, nil
	}
	return 0, fmt.Errorf("display.dither %q must be floyd-steinberg, atkinson, bayer or none", d.Dither)
}

func (a Assets) validate() error {
	var problems []error
	if a.Dir == "" {
		problems = append(problems, errors.New("assets.dir must not be empty"))
	}
	if a.MaxAssetBytes < 1 {
		problems = append(problems, fmt.Errorf("assets.max_asset_bytes must be positive, got %d", a.MaxAssetBytes))
	}
	if a.MaxTotalBytes < a.MaxAssetBytes {
		problems = append(problems, fmt.Errorf("assets.max_total_bytes (%d) must not be smaller than assets.max_asset_bytes (%d)", a.MaxTotalBytes, a.MaxAssetBytes))
	}
	return errors.Join(problems...)
}

func (p Peripherals) validate() error {
	if p.ButtonDebounce <= 0 {
		return fmt.Errorf("peripherals.button_debounce must be positive, got %s", p.ButtonDebounce)
	}
	return nil
}

func (l Log) validate() error {
	var problems []error
	if _, err := l.SlogLevel(); err != nil {
		problems = append(problems, err)
	}
	if l.Format != LogText && l.Format != LogJSON {
		problems = append(problems, fmt.Errorf("log.format %q must be %s or %s", l.Format, LogText, LogJSON))
	}
	return errors.Join(problems...)
}

func (l Log) SlogLevel() (slog.Level, error) {
	switch l.Level {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return 0, fmt.Errorf("log.level %q must be debug, info, warn or error", l.Level)
}
