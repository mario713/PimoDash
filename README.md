# PimoDash

`pimodashd` is a single Go daemon that turns a Raspberry Pi with a Pimoroni Inky
Impression e-ink display into a network display. Clients talk to it over gRPC:
they draw shapes, text and images on a server-side canvas, and the daemon
dithers the result to the panel's inks and refreshes the glass. The same API
reports what hardware is attached, drives the board LED and streams button
presses.

## Status

Everything was built and tested on a development machine against a mock panel
and against reference traces of Pimoroni's Python drivers. Nothing has run on a
real board yet. `docs/hardware.md` has the first-run checklist and a table of
what still needs checking on real hardware.

## Supported boards

| Model key | Board | Resolution | Inks |
| --- | --- | --- | --- |
| `impression-7.3-spectra6` | Inky Impression 7.3" (Spectra 6) | 800 x 480 | 6 |
| `impression-4.0-spectra6` | Inky Impression 4.0" (Spectra 6) | 600 x 400 | 6 |
| `impression-13.3-spectra6` | Inky Impression 13.3" (Spectra 6) | 1600 x 1200 | 6 |
| `impression-7.3` | Inky Impression 7.3" (7 colour) | 800 x 480 | 7 |
| `impression-5.7` | Inky Impression 5.7" (7 colour) | 600 x 448 | 7 |
| `impression-4.0` | Inky Impression 4.0" (7 colour) | 640 x 400 | 7 |

The board is detected from its EEPROM. Any Raspberry Pi with the 40-pin header
and a 64-bit or 32-bit Raspberry Pi OS works. The 32-bit package is built for
ARMv6, so it also runs on the Pi Zero, Zero W and Pi 1.

## Try it without hardware

Requirements: Go 1.27 or newer.

```bash
make run-mock
```

This serves the API on `127.0.0.1:50051` without authentication and simulates a
7.3" Spectra 6 panel. Every refresh is written to `.pimodash/frames/latest.png`.
With [grpcurl](https://github.com/fullstorydev/grpcurl):

```bash
grpcurl -plaintext 127.0.0.1:50051 pimodash.v1.DeviceService/GetDeviceInfo
```

```bash
grpcurl -plaintext -d '{"ops":[{"text":{"text":"Hello","position":{"x":40,"y":40},"size":64,"paint":{"ink":"INK_RED"}}}]}' 127.0.0.1:50051 pimodash.v1.DisplayService/Draw
```

```bash
grpcurl -plaintext -d '{"wait":true}' 127.0.0.1:50051 pimodash.v1.DisplayService/Refresh
```

## Install on a Raspberry Pi

Install the Debian package from a release and reboot once:

```bash
sudo apt install ./pimodashd_<version>_arm64.deb
```

On a 32-bit Raspberry Pi OS the file ends in `_armhf.deb`. The package creates
the `pimodash` service user, a random API token in `/etc/pimodash/token`,
enables SPI and I2C and starts the service at boot.
`docs/hardware.md` describes every step and how to verify the board.

## Documentation

- `docs/api.md`: the gRPC API, authentication, behaviour and error codes.
- `docs/configuration.md`: every configuration key, environment variable and flag.
- `docs/hardware.md`: boards, wiring, Pi preparation, first run on real hardware.
- `proto/pimodash/v1`: the contract. Generated Go code is in `gen/go`.

## Commands

| Command | Purpose |
| --- | --- |
| `pimodashd serve` | Run the gRPC service. |
| `pimodashd detect` | Print the Raspberry Pi and the Inky board that were found. |
| `pimodashd test-pattern` | Show one band per ink on the panel. Stop the service first. A refresh that has started always runs to its end, also after Ctrl-C. |
| `pimodashd version` | Print version, commit, Go version and API version. |

## Development

Requirements: Go 1.27 or newer; [buf](https://buf.build/docs/cli/installation/)
for `make generate` and `make check`; Python 3 with numpy for the reference
traces (`make check`, `make traces-check`); goreleaser 2.8 or newer for
`make snapshot`.

| Target | Purpose |
| --- | --- |
| `make build` | Build `bin/pimodashd` for this machine. |
| `make test` | Run all tests with the race detector. |
| `make check` | Vet, test, lint the proto files, check formatting and the reference traces. |
| `make cross` | Cross-compile for linux/arm64 and 32-bit linux/arm (ARMv6, the `armhf` package). |
| `make generate` | Regenerate `gen/go` from the proto files with buf. |
| `make traces-check` | Recompute the driver reference traces and compare them with the committed ones. |
| `make licenses` | Collect the licence texts of every linked Go module into `licenses/`, for the packages. |
| `make snapshot` | Build Debian packages locally with goreleaser. |

Layout:

| Path | Contents |
| --- | --- |
| `cmd/pimodashd` | Command-line entry point. |
| `internal/app` | Wiring and lifecycle of the daemon. |
| `internal/config` | Configuration loading and validation. |
| `internal/server` | gRPC services, authentication, validation, error mapping. |
| `internal/display` | Canvas, refresh queue and refresh events. |
| `internal/render` | Drawing operations and fonts. |
| `internal/imaging` | Image decoding, scaling, dithering, orientation. |
| `internal/assets` | Stored images and fonts. |
| `internal/peripherals` | LED and buttons. |
| `internal/inky` | Board models, EEPROM, panel drivers, mock panel, hardware access. |
| `internal/host` | Raspberry Pi identification. |
| `deploy` | systemd unit, configurations, package scripts, goreleaser file. |
| `tools/reftrace` | Generator for the driver reference traces. |

## Credits

The panel drivers are Go ports of the drivers in Pimoroni's
[inky](https://github.com/pimoroni/inky) Python library, which is MIT licensed.
See `THIRD_PARTY_NOTICES.md`.
