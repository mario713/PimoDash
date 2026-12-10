# PimoDash

gRPC display server for Pimoroni Inky Impression e-ink panels on Raspberry Pi.

`pimodashd` exposes an Inky Impression as a network display. Clients compose
frames on a server-side canvas from shapes, text and images; the daemon
quantises and dithers the result to the panel's ink palette and drives the
refresh. The same API covers device discovery, the status LED and button events.

## Features

- Native Go drivers for UC8159, AC073TC1A and Spectra 6 (E640, E673, EL133UF1) controllers
- Board auto-detection from the HAT EEPROM
- Canvas drawing API: shapes, text, images, rotation, partial refresh on Spectra 6 panels
- Image pipeline: PNG, JPEG, GIF, WebP and sanitised SVG, EXIF orientation, Floyd-Steinberg, Atkinson and Bayer dithering
- Asset store for reusable images and fonts
- Server-streamed refresh and button events, LED control
- Bearer token auth, optional TLS 1.3 and mTLS, gRPC health and reflection
- systemd integration (`Type=notify`, watchdog) and Debian packages for arm64 and armhf
- Mock panel for development without hardware

## Requirements

**Target:** Raspberry Pi with a 40-pin header, Raspberry Pi OS (64-bit or 32-bit).
The armhf build targets ARMv6 and runs on every model including Pi Zero and Pi 1.
Verified on Pi 4, Raspberry Pi OS 64-bit (Debian 13 trixie).

**Build host:** Go 1.27+, GoReleaser 2.8+ for packages, buf for code generation.

### Supported displays

| Model key | Display | Controller | Resolution | Inks | Partial refresh |
| --- | --- | --- | --- | --- | --- |
| `impression-7.3-spectra6` | Inky Impression 7.3" Spectra 6 | E673 | 800×480 | 6 | yes |
| `impression-4.0-spectra6` | Inky Impression 4.0" Spectra 6 | E640 | 600×400 | 6 | yes |
| `impression-13.3-spectra6` | Inky Impression 13.3" Spectra 6 | EL133UF1 | 1600×1200 | 6 | yes |
| `impression-7.3` | Inky Impression 7.3" 7-colour | AC073TC1A | 800×480 | 7 | no |
| `impression-5.7` | Inky Impression 5.7" 7-colour | UC8159 | 600×448 | 7 | no |
| `impression-4.0` | Inky Impression 4.0" 7-colour | UC8159 | 640×400 | 7 | no |

## Installation

### Debian package

```bash
make snapshot
scp dist/pimodashd_*_arm64.deb <user>@<pi>:
ssh <user>@<pi> 'sudo apt install ./pimodashd_*_arm64.deb && sudo reboot'
```

Use the `_armhf.deb` on 32-bit systems (`dpkg --print-architecture`).

The package installs the binary, the systemd unit and `/etc/pimodash/config.yaml`,
creates the `pimodash` system user and a random bearer token in
`/etc/pimodash/token`, enables SPI and I2C, adds `dtoverlay=spi0-0cs` to
`/boot/firmware/config.txt` and enables the service.

Verify the installation:

```bash
pimodashd detect
systemctl status pimodashd
```

`detect` must report the attached board. If it reports `no Inky board identified`,
the EEPROM is not readable over I2C; the HAT is usually not fully seated.
See [docs/hardware.md](docs/hardware.md) for manual Pi setup, the test pattern
and the hardware checklist.

### From source

```bash
make cross
```

Produces `bin/pimodashd-linux-arm64` and `bin/pimodashd-linux-armhf`. A manual
install needs the steps from [docs/hardware.md](docs/hardware.md#preparing-the-raspberry-pi)
and the unit file in `deploy/pimodashd.service`.

## Configuration

Configuration is read from a YAML file (`--config`), `PIMODASH_*` environment
variables and command-line flags. Defaults are in
[deploy/config.example.yaml](deploy/config.example.yaml).

```yaml
server:
  listen: ":50051"
  auth:
    mode: token
    token_file: /etc/pimodash/token
display:
  driver: auto
  rotation: 0
  saturation: 0.5
```

Full reference: [docs/configuration.md](docs/configuration.md).

## Usage

The API is defined in [proto/pimodash/v1](proto/pimodash/v1) (`pimodash.v1`).
Server reflection is enabled by default, so [grpcurl](https://github.com/fullstorydev/grpcurl)
works without the proto files:

```bash
TOKEN=$(ssh <user>@<pi> sudo cat /etc/pimodash/token)
AUTH="authorization: Bearer $TOKEN"

grpcurl -plaintext -H "$AUTH" <pi>:50051 pimodash.v1.DeviceService/GetDeviceInfo

grpcurl -plaintext -H "$AUTH" \
  -d '{"ops":[{"text":{"text":"Hello","position":{"x":40,"y":40},"size":64,"paint":{"ink":"INK_RED"}}}]}' \
  <pi>:50051 pimodash.v1.DisplayService/Draw

grpcurl -plaintext -H "$AUTH" -d '{"wait":true}' <pi>:50051 pimodash.v1.DisplayService/Refresh
```

| Service | Purpose |
| --- | --- |
| `DeviceService` | Host and board information |
| `DisplayService` | Canvas operations, refresh, refresh events |
| `AssetService` | Upload and manage images and fonts |
| `PeripheralService` | LED control, button events |

Client stubs for other languages can be generated from the proto files with
`buf generate` or `protoc`. See [docs/api.md](docs/api.md) for semantics and
error codes.

### CLI

| Command | Description |
| --- | --- |
| `pimodashd serve` | Run the gRPC server |
| `pimodashd detect` | Print the detected Raspberry Pi and Inky board |
| `pimodashd test-pattern` | Draw one band per ink (stop the service first) |
| `pimodashd version` | Print version, commit and API version |

## Development

```bash
make run-mock   # serve on 127.0.0.1:50051, no auth, frames in .pimodash/frames/latest.png
make test       # unit tests with -race
make check      # vet, test, buf lint, gofmt, reference trace check
```

| Target | Description |
| --- | --- |
| `build` | Build `bin/pimodashd` for the host |
| `cross` | Cross-compile for linux/arm64 and linux/arm (ARMv6) |
| `generate` | Regenerate `gen/go` from the proto files |
| `traces-check` | Recompute driver reference traces and compare (Python 3, numpy) |
| `licenses` | Collect dependency licence texts into `licenses/` |
| `snapshot` | Build Debian packages and tarballs into `dist/` |

Driver output is tested byte-for-byte against reference bus traces generated by
`tools/reftrace` from a model of Pimoroni's Python drivers.

## Project layout

```
cmd/pimodashd        entry point and CLI
internal/app         daemon wiring and lifecycle
internal/server      gRPC services, auth, validation, error mapping
internal/display     canvas, refresh queue, events
internal/render      drawing operations and fonts
internal/imaging     decoding, scaling, dithering, SVG sanitising
internal/inky        board models, EEPROM, panel drivers, mock panel
internal/peripherals LED and buttons
internal/assets      asset store
internal/config      configuration loading and validation
internal/host        Raspberry Pi identification
proto/               API definition
gen/go/              generated Go code
deploy/              systemd unit, package scripts, GoReleaser config
docs/                API, configuration and hardware documentation
```

## License

No licence has been chosen yet. Third-party licences are listed in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). The panel drivers are ports of
Pimoroni's [inky](https://github.com/pimoroni/inky) library (MIT).
