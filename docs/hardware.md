# Hardware guide

## Supported boards

| Model key | Board | EEPROM variant | Controller | Resolution | Inks | Partial refresh | Speeds | LED |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `impression-5.7` | Inky Impression 5.7" (7 colour) | 14 | UC8159 | 600 x 448 | 7 | no | normal | no |
| `impression-4.0` | Inky Impression 4.0" (7 colour) | 15, 16 | UC8159 | 640 x 400 | 7 | no | normal | no |
| `impression-7.3` | Inky Impression 7.3" (7 colour) | 20 | AC073TC1A | 800 x 480 | 7 | no | normal | no |
| `impression-7.3-spectra6` | Inky Impression 7.3" (Spectra 6) | 22, 26 | E673 | 800 x 480 | 6 | yes | normal, medium, fast | GPIO 13 |
| `impression-4.0-spectra6` | Inky Impression 4.0" (Spectra 6) | 25 | E640 | 600 x 400 | 6 | yes | normal, medium, fast | GPIO 13 |
| `impression-13.3-spectra6` | Inky Impression 13.3" (Spectra 6) | 21, 27 | EL133UF1 | 1600 x 1200 | 6 | yes | normal, medium, fast | GPIO 13 |

Pins (BCM numbering), identical to Pimoroni's Python library 2.7.1:

| Signal | GPIO | Notes |
| --- | --- | --- |
| Reset | 27 | |
| Busy | 17 | pulled up on Spectra 6 boards |
| Data/command | 22 | |
| Chip select | 8 | 26 and 16 on the 13.3" board, which has two controllers |
| Buttons A, B, C, D | 5, 6, 16, 24 | active low, pulled up; button C is GPIO 25 on the 13.3" board |
| LED | 13 | Spectra 6 boards |
| SPI | `/dev/spidev0.0`, mode 0 | 3 MHz UC8159, 5 MHz AC073TC1A, 10 MHz Spectra 6 |
| EEPROM | I2C bus 1, address 0x50 | 29 bytes |

## Preparing the Raspberry Pi

The Debian package does these steps in its post-install script. They are listed
here for manual installs and for troubleshooting.

1. Enable SPI and I2C:

   ```bash
   sudo raspi-config nonint do_spi 0
   ```

   ```bash
   sudo raspi-config nonint do_i2c 0
   ```

2. Add `dtoverlay=spi0-0cs` to `/boot/firmware/config.txt`. The drivers toggle
   chip select themselves as an ordinary GPIO, so the kernel must not claim
   GPIO 8. Without the overlay the daemon stops at start-up with an error that
   names this overlay. The overlay also removes `/dev/spidev0.1`, so another
   SPI device on chip select 1 stops working through the kernel driver.
3. Run the service as a user in the `spi`, `i2c` and `gpio` groups. The package
   creates the `pimodash` user for this.
4. Reboot.

## Installing

```bash
sudo apt install ./pimodashd_<version>_arm64.deb
```

Use the `_armhf.deb` file on a 32-bit Raspberry Pi OS; it is built for ARMv6
and runs on every Pi, including the Zero and Zero W. The package installs the
binary, the systemd unit and `/etc/pimodash/config.yaml`, creates the service
user and a random bearer token in `/etc/pimodash/token`, enables SPI, I2C and
the `spi0-0cs` overlay, and enables the service. When the package had to add
the overlay it asks for a reboot and the service starts on boot; otherwise the
service starts right away. Removing or purging the package leaves the SPI, I2C
and overlay settings in `/boot/firmware/config.txt` as they are.

## First run on real hardware

Everything in this repository was developed against a mock panel and against
reference traces taken from a model of Pimoroni's drivers; see "Verification
status" below. Run this checklist once on the real board.

1. Identify the board. The output must name your Pi and the display. If it
   ends with `no Inky board identified`, the EEPROM could not be read: check
   that I2C is enabled and the HAT is seated. In that state the service logs a
   warning and runs on the mock panel, which draws only into a PNG file, unless
   `display.model` is set. `GetDeviceInfo` reports the detection source.

   ```bash
   pimodashd detect
   ```

2. Stop the service and draw the test pattern. One vertical band per ink must
   appear, in the order black, white, yellow, red, blue, green on a Spectra 6
   panel, left to right, with a white border:

   ```bash
   sudo systemctl stop pimodashd
   ```

   ```bash
   sudo -u pimodash pimodashd test-pattern --config /etc/pimodash/config.yaml
   ```

3. Start the service and check that it reports ready:

   ```bash
   sudo systemctl start pimodashd
   ```

   ```bash
   systemctl status pimodashd
   ```

4. From another machine, follow `docs/api.md`: read `GetDeviceInfo`, show an
   image, try a partial refresh and the fast speed, switch the LED, and watch
   the buttons.

What to look for:

- **Bands in the wrong order, mirrored or rotated**: note the model and what
  you see; the pixel packing or transform of that driver needs correcting.
- **A refresh that always takes exactly the full timeout** (40 s on the 7.3"
  Spectra, 65 s on the 13.3"): the busy line is being sampled before the panel
  asserts it, or it is not connected. The picture is still correct.
- **`panel did not release its busy line before the refresh timeout`**: the
  busy line stayed low for the whole wait. Check the HAT seating and that
  nothing else drives GPIO 17.
- **Refreshes report success but the glass never changes**: a panel that never
  pulls the busy line low is not told apart from one that is simply quick, as
  in Pimoroni's library. Check the ribbon cable between the board and the
  panel.
- **`dtoverlay=spi0-0cs` in an error message**: the overlay is missing or the
  Pi was not rebooted after adding it.
- **No button events**: check `WatchButtons` while pressing; GPIO 16 doubles as
  a chip select on the 13.3" board, where button C is GPIO 25.

## Verification status

| Area | How it was verified | Still needs the real board |
| --- | --- | --- |
| EEPROM decoding, model table | unit tests against the layout in Pimoroni's library | reading a real EEPROM over I2C |
| Panel drivers (all five controllers) | byte-exact comparison of every bus operation against 56 reference traces | all of it: timing, busy line behaviour, picture on the glass |
| Reference traces | generated by `tools/reftrace/reftrace.py` from a model written from Pimoroni's driver source | running the model against Pimoroni's own code (`--upstream`, see below) |
| GPIO, SPI, I2C access through periph.io | fakes; cross-compiled for arm64 and 32-bit arm (ARMv6) | all of it, including the GPIO chip labels on each Pi model |
| LED and buttons | fake pins | real edges and debounce feel |
| Rendering, dithering, queue, gRPC API | unit and end-to-end tests on the mock panel | visual quality of dithering and saturation on the glass |
| systemd unit, Debian package | not built or installed here | install on a fresh Pi |

### Checking the reference model against Pimoroni's code

The traces in `internal/inky/inkytest/testdata/traces` come from a Python model
of the upstream drivers. The same tool can replay every scenario through
Pimoroni's real driver classes, with GPIO and SPI replaced by recorders, and
compare the result with the stored traces. This was not run during
development. On any machine with Python and numpy:

```bash
python3 -m pip download --no-deps --no-binary :none: --dest /tmp/inky-wheel inky==2.7.1
```

```bash
python3 -m zipfile -e /tmp/inky-wheel/inky-2.7.1-py3-none-any.whl /tmp/inky-src
```

```bash
python3 tools/reftrace/reftrace.py --upstream /tmp/inky-src/inky --scenarios internal/inky/inkytest/testdata/scenarios.json --traces internal/inky/inkytest/testdata/traces
```

`56 traces match` means the model, and therefore the Go drivers that reproduce
it, send exactly what Pimoroni's library sends for every scenario.
