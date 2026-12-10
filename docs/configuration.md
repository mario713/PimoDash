# Configuration

`pimodashd` reads its configuration from four layers. A later layer overrides an
earlier one:

1. built-in defaults,
2. the YAML file given with `--config`,
3. environment variables starting with `PIMODASH_`,
4. command-line flags.

Unknown keys, in the file or in the environment, are errors: a misspelt option
stops the daemon at start-up instead of being ignored. Every value is validated
before any hardware is touched.

Values must have the type of their key. Numbers are whole numbers unless the
table says otherwise, switches are `true` or `false`, and text that looks like a
number (a token made of digits, for example) needs quotes in the YAML file. A
key or a whole section that is present but empty counts as not set.

The packaged configuration is installed as `/etc/pimodash/config.yaml`
(`deploy/config.example.yaml` in this repository). `deploy/config.dev.yaml` is a
laptop configuration that uses the mock panel.

## Environment variables

Take the key path, upper-case it, join the levels with a double underscore and
add the prefix. `server.auth.token` becomes `PIMODASH_SERVER__AUTH__TOKEN`,
`display.min_refresh_interval` becomes `PIMODASH_DISPLAY__MIN_REFRESH_INTERVAL`.

## Flags

| Flag | Key | Commands |
| --- | --- | --- |
| `--config` | path of the YAML file | `serve`, `test-pattern` |
| `--listen` | `server.listen` | `serve` |
| `--driver` | `display.driver` | `serve`, `test-pattern` |
| `--model` | `display.model` | `serve`, `test-pattern` |
| `--log-level` | `log.level` | `serve`, `test-pattern` |

## Keys

Durations are written with a unit (`5s`, `30ms`, `1m30s`); a bare number is
rejected. Sizes are plain byte counts.

### server

| Key | Default | Meaning |
| --- | --- | --- |
| `server.listen` | `:50051` | `host:port` with a numeric port, or `unix:///absolute/path` for a Unix socket. An empty host listens on every address, IPv4 and IPv6. |
| `server.max_message_bytes` | `16777216` | Largest request the server accepts, at most 2147483647. Bigger images and fonts go through `UploadAsset`, which streams. |
| `server.reflection` | `true` | Serve gRPC reflection so `grpcurl` and `buf curl` work without the `.proto` files. |
| `server.auth.mode` | `token` | `token` or `none`. |
| `server.auth.token` | empty | Bearer token, inline. Set this or `token_file`, never both. |
| `server.auth.token_file` | empty | File holding the bearer token; surrounding white space is trimmed. The package creates `/etc/pimodash/token`. |
| `server.tls.cert_file` | empty | PEM certificate. Setting it together with `key_file` turns TLS on (TLS 1.3 only). |
| `server.tls.key_file` | empty | PEM private key. |
| `server.tls.client_ca_file` | empty | PEM bundle of client CAs. Setting it requires every client to present a certificate signed by one of them (mutual TLS). |

With `server.auth.mode: token` every call except the standard health service
must carry `authorization: Bearer <token>` metadata. `pimodashd serve` refuses to
start in token mode without a token; `pimodashd test-pattern` opens no port and
needs none. Without TLS the token crosses the network in
clear text, so use TLS, or a trusted network, or the Unix socket.

A Unix socket is created with the permissions the process umask allows. The
systemd unit provides `/run/pimodash` for it; local clients that run as another
user need to share a group with the service and a matching `UMask=` in a unit
drop-in.

### display

| Key | Default | Meaning |
| --- | --- | --- |
| `display.driver` | `auto` | `auto` detects the board from its EEPROM. `mock` never touches hardware and writes each refresh to `<mock_dir>/latest.png`. |
| `display.model` | empty | Model to drive when the EEPROM cannot be read or names an unknown display: `impression-5.7`, `impression-4.0`, `impression-7.3`, `impression-7.3-spectra6`, `impression-4.0-spectra6`, `impression-13.3-spectra6`. With the mock driver it selects the simulated panel (default `impression-7.3-spectra6`). |
| `display.rotation` | `0` | Start-up rotation of the canvas in degrees: `0`, `90`, `180` or `270`. |
| `display.flip_horizontal` | `false` | Mirror the canvas left to right. |
| `display.flip_vertical` | `false` | Mirror the canvas top to bottom. |
| `display.border` | `white` | Ink of the panel border: `black`, `white`, `yellow`, `red`, `blue`, `green`, and `orange` on 7-colour panels. |
| `display.dither` | `floyd-steinberg` | Default dithering: `floyd-steinberg`, `atkinson`, `bayer` or `none`. A request can override it. |
| `display.saturation` | `0.5` | Default palette saturation between 0 and 1, as in Pimoroni's library. A request can override it. |
| `display.min_refresh_interval` | `5s` | Pause between the end of one refresh and the start of the next. `0s` disables it. |
| `display.max_image_pixels` | `16000000` | Largest image, in pixels, the daemon will decode. |
| `display.mock_dir` | `<temp dir>/pimodash` | Where the mock panel writes `latest.png`. |

Detection order with `driver: auto`: a readable EEPROM with a known display
variant wins; otherwise `display.model` is used; with neither, the daemon logs a
warning and runs on the mock panel. A model name that is not in the list above
stops the daemon at start-up in every case.

### assets

| Key | Default | Meaning |
| --- | --- | --- |
| `assets.dir` | `/var/lib/pimodash/assets` | Directory owned by the asset store. Every file in it must be an image or a font whose name is a valid asset id; anything else stops the daemon at start-up. |
| `assets.max_asset_bytes` | `33554432` | Largest single asset. |
| `assets.max_total_bytes` | `536870912` | Quota for all assets together. |

### peripherals

| Key | Default | Meaning |
| --- | --- | --- |
| `peripherals.button_debounce` | `30ms` | Settling time after a button edge before its state is read. |

### log

| Key | Default | Meaning |
| --- | --- | --- |
| `log.level` | `info` | `debug`, `info`, `warn` or `error`. |
| `log.format` | `text` | `text` or `json`. Logs go to standard error, which systemd stores in the journal. |
