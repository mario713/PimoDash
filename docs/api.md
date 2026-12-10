# API reference

The contract is the protobuf package `pimodash.v1` in `proto/pimodash/v1`. The
proto files carry no comments, so this page is the description of every call.
Generated Go code is in `gen/go/pimodash/v1`; other languages generate their
client from the same files with `buf generate` or `protoc`.

## Connecting

| Topic | Behaviour |
| --- | --- |
| Address | `server.listen`, by default TCP port 50051 on every interface. A Unix socket is possible, see `docs/configuration.md`. |
| Authentication | With `server.auth.mode: token` every call carries the metadata `authorization: Bearer <token>`. A missing or wrong token gives `UNAUTHENTICATED`. Only the health service is open. |
| TLS | Off unless a certificate is configured. With TLS the server accepts TLS 1.3 only. With a client CA configured, clients must present a certificate. |
| Health | The standard `grpc.health.v1.Health` service reports `SERVING` for the server and for each service. |
| Reflection | On by default, so `grpcurl` and `buf curl` work without the proto files. It needs the token like any other call. |
| Message size | Requests larger than `server.max_message_bytes` (16 MiB by default) are rejected. Upload larger images and fonts as assets. |
| Validation | Every request is checked against the rules in the proto files before it runs. A violation gives `INVALID_ARGUMENT` with the field and the rule. |

The token is checked before the request body is read, so a caller without the
token cannot make the daemon decode anything.

The examples on this page run on another machine and keep the token in a shell
variable. Fetch it once from the Pi, with your own user name in place of
`<user>`:

```bash
TOKEN=$(ssh <user>@raspberrypi.local sudo cat /etc/pimodash/token)
```

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" raspberrypi.local:50051 pimodash.v1.DeviceService/GetDeviceInfo
```

## Error codes

| Code | Meaning |
| --- | --- |
| `INVALID_ARGUMENT` | The request is malformed: a rule in the proto files is violated, a region lies outside the canvas, an image or font cannot be decoded, an asset has the wrong kind. |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |
| `NOT_FOUND` | The asset does not exist. |
| `FAILED_PRECONDITION` | The request is well formed but this board cannot do it: an ink the panel does not have, a partial refresh or a speed the panel does not support, an LED call on a board without an LED. |
| `RESOURCE_EXHAUSTED` | An asset exceeds `assets.max_asset_bytes`, the store exceeds `assets.max_total_bytes`, or a watch stream fell too far behind. |
| `UNAVAILABLE` | The panel refresh failed, or the server is shutting down. Watch streams end with this code at shutdown. |
| `CANCELLED`, `DEADLINE_EXCEEDED` | The client gave up. Drawing that had not finished is not applied. A refresh that was already queued still runs. |
| `INTERNAL` | A bug or an unexpected system error. The reply only says `internal error`; the daemon's log has the cause. |

## Concepts

### Canvas

The daemon keeps one canvas in memory. Drawing calls change the canvas;
nothing reaches the glass until a refresh. The canvas starts white, and it is
not saved across restarts.

Coordinates are pixels, with the origin in the top left corner, x to the right
and y downwards. The canvas has the panel's resolution in the current
orientation: 800 x 480 on a 7.3" panel at rotation 0, 480 x 800 at rotation 90.
Shapes may extend beyond the canvas; the part outside is cut off.

### Paint and inks

A `Paint` is either an `ink` or an `rgb` colour.

- An ink is one of the panel's own colours: black, white, yellow, red, blue and
  green on Spectra 6 panels, plus orange on 7-colour panels. Pixels painted
  with an ink always come out as exactly that ink. An ink the panel does not
  have gives `FAILED_PRECONDITION`.
- An RGB colour is reproduced by dithering between the panel's inks at refresh
  time.

### Rendering options

`RenderOptions` control how the canvas is turned into inks. They appear on
`Refresh`, `ShowImage` and `GetPreview`.

| Field | Meaning |
| --- | --- |
| `dither` | `DITHER_FLOYD_STEINBERG`, `DITHER_ATKINSON`, `DITHER_BAYER` or `DITHER_NONE` (nearest ink). Unset uses `display.dither` from the configuration. |
| `saturation` | 0 to 1. It blends the palette used for colour matching between the ideal ink colours (0) and the colours the inks really have (1), as in Pimoroni's library. Unset uses `display.saturation`. |

### Refresh queue

A refresh of an e-ink panel takes between a few seconds and about a minute, so
refreshes are queued:

- One refresh runs at a time. At most one more waits.
- A new request replaces the waiting one. The replaced request is reported as
  `SUPERSEDED`, and the new one shows everything the replaced one would have
  shown: if either asked for the full panel the result is a full refresh,
  otherwise the regions are merged into their bounding box.
- The picture is taken from the canvas at the moment of the request, so later
  drawing does not leak into a refresh that is already queued.
- After a refresh ends, the next one starts no sooner than
  `display.min_refresh_interval` later.

Every request gets a `refresh_id`. With `wait: false` the call returns at once
with state `QUEUED`. With `wait: true` it returns when the picture is on the
glass, with state `COMPLETED`; if the request was superseded on the way, the
call follows its replacement and returns the replacement's `refresh_id`. A
failed refresh makes a waiting call fail with `UNAVAILABLE`. A refresh on the
13.3" panel can take over a minute, so set client deadlines accordingly.

## DeviceService

### GetDeviceInfo

Returns what the daemon runs on and what it drives.

| Part | Contents |
| --- | --- |
| `host` | Raspberry Pi model, revision code, SoC, serial number, memory, OS, kernel, architecture, hostname and, when the Pi reports it, the CPU temperature. |
| `display` | Model key, name, controller, native resolution, the palette with the ideal (`nominal`) and real (`measured`) colour of every ink, how the board was detected, and the EEPROM fields when the EEPROM was read. |
| `capabilities` | Whether the board has an LED, its buttons, whether partial refresh is supported, the supported refresh speeds and the inks the border accepts. |
| `service` | Daemon version, commit, Go version and API version. |

`detection_source` is `EEPROM` when the board identified itself, `CONFIG` when
`display.model` decided, and `MOCK` when no hardware is driven.

## DisplayService

### GetDisplayState

Returns the orientation, the canvas size, the border ink, whether a refresh is
running or waiting, and the id and end time of the last successful refresh.

### Clear

Fills the whole canvas with `paint`. Without a paint the canvas becomes white.

### Draw

Applies up to 1024 operations to the canvas, in order. The call is atomic: if
any operation fails, the canvas is left exactly as it was.

`antialias: false`, the default, draws hard edges, so shapes and text painted
with an ink use only that ink. `antialias: true` smooths edges; the
in-between colours are dithered at refresh time, which looks softer but adds
speckles around text on a panel with few inks.

| Operation | Fields |
| --- | --- |
| `rect` | `bounds`, and `fill`, `stroke` or both. `corner_radius` rounds the corners. |
| `ellipse` | `bounds` of the ellipse, and `fill`, `stroke` or both. |
| `line` | Two or more `points` joined into a polyline, and a `stroke`. |
| `polygon` | Three or more `points`, closed automatically, and `fill`, `stroke` or both. |
| `text` | See below. |
| `image` | See below. |

A `stroke` has a `paint` and a `width` in pixels, centred on the outline.

Text:

| Field | Meaning |
| --- | --- |
| `text` | The string. A line feed starts a new line. |
| `position` | The anchor point. |
| `font` | A built-in font (`REGULAR`, `BOLD`, `ITALIC`, `BOLD_ITALIC`, `MONO`, `MONO_BOLD`, the Go font family) or the id of an uploaded TrueType or OpenType font. Default: built-in regular. |
| `size` | Font size in pixels. Required. |
| `paint` | Text colour. Required. |
| `horizontal_align` | Where the anchor sits horizontally: `LEFT` (default), `CENTER` or `RIGHT`. |
| `vertical_align` | Where the anchor sits vertically in the block of lines: `TOP` (default), `MIDDLE` or `BOTTOM`. |
| `max_width` | When above 0, lines are wrapped at word boundaries to this width in pixels. |
| `line_spacing` | Multiplier of the font's line height. Default 1. |

The size may be at most 2048. Text whose glyphs would cover more than
67,108,864 pixels in one operation is rejected.

Image:

| Field | Meaning |
| --- | --- |
| `asset_id` or `data` | An uploaded image, or the image bytes inline. PNG, JPEG, GIF (first frame), BMP, TIFF, WebP and SVG are accepted. |
| `dest` | The rectangle to place the image in. Default: the whole canvas. |
| `fit` | `CONTAIN` (default) scales the image to fit inside `dest`, `COVER` fills `dest` and crops, `STRETCH` ignores the aspect ratio, `NONE` keeps the original size. The image is centred in `dest` and never drawn outside it. |

Images larger than `display.max_image_pixels`, or with a side longer than
32767 pixels, are rejected. Transparent parts of an image leave the canvas as
it was.

SVG images are drawn within fixed limits. One that goes beyond them is
rejected with `INVALID_ARGUMENT`:

- Text is not drawn. The `text`, `tspan` and `textPath` elements are left out,
  so convert text to paths before sending the file.
- The markup may weigh up to 8 MiB. Every element counts as at least 64 bytes,
  and whatever `use` elements and style rules repeat counts each time it is
  repeated.
- `use` elements must not refer to each other in a circle.
- A dash pattern may have up to 32 lengths, each from 0 to 262144.
- One drawing may have up to 4,194,304 path segments, and may paint about 512
  times the area it is drawn at. Gradients count for more than plain colours,
  and whether a file is too complex can depend on the size it is drawn at.

### Refresh

Puts the canvas on the glass.

| Field | Meaning |
| --- | --- |
| `region` | Refresh only this rectangle of the canvas. Spectra 6 panels only; other panels answer `FAILED_PRECONDITION`. The region must lie inside the canvas. The panel may refresh a slightly larger area, because its window is aligned to a few pixels. |
| `speed` | `NORMAL` (default), `MEDIUM` or `FAST`. Faster refreshes are available on Spectra 6 panels and give weaker colours. |
| `wait` | Return when the refresh has finished instead of when it is queued. |
| `render` | Rendering options for this refresh. |

### ShowImage

Replaces the canvas with one image and refreshes the full panel, in one step.
The canvas is filled with `background` (white by default), the image is placed
on the whole canvas with `fit` (contain by default), and a refresh is queued
with `speed`, `render` and `wait` as in `Refresh`. If the image cannot be
loaded, the canvas is left as it was.

### SetOrientation

Sets the rotation and the mirroring of the canvas and returns the new canvas
size. The rotation says how far the panel is turned clockwise from its native
landscape position: 0, 90, 180 or 270 degrees. At 90 the top of the canvas is
the edge that is on the left in the native position. `flip_horizontal` and
`flip_vertical` mirror the canvas as the viewer sees it.

Changing the orientation clears the canvas to white. The orientation at
start-up comes from the configuration; a change made through the API lasts
until the daemon restarts.

### SetBorder

Sets the ink of the panel's border. It takes effect with the next refresh.

### GetPreview

Returns a PNG of what a refresh would show now: the canvas in its own
orientation, reduced to the panel's inks with the given rendering options. It
does not touch the panel.

### WatchDisplay

Streams one event for every step of every refresh, from the moment of the
call.

| State | Extra fields |
| --- | --- |
| `QUEUED` | |
| `STARTED` | |
| `COMPLETED` | `duration` of the refresh |
| `FAILED` | `error` text |
| `SUPERSEDED` | `superseded_by`, the id of the replacing request |

A client that does not read its events fast enough is disconnected with
`RESOURCE_EXHAUSTED`.

## AssetService

Assets are images and fonts kept on the Pi, so that requests can refer to them
by id instead of sending the bytes every time. They survive restarts.

An id is 1 to 64 characters from `a-z`, `0-9`, `.`, `_` and `-`, starting with
a letter or digit.

### UploadAsset

A client stream. The first message carries the `header` with the id; every
following message carries a `chunk` of the file. The daemon recognises images
and fonts by their content, checks that the file can be decoded, and stores it.
Uploading to an existing id replaces that asset. The response describes the
stored asset: kind, media type, size, SHA-256 and creation time.

### ListAssets

Lists the stored assets ordered by id, optionally only those of one `kind`.

### DeleteAsset

Deletes an asset. An unknown id gives `NOT_FOUND`.

## PeripheralService

### SetLed

Switches the board LED on or off and stops a running blink. Boards without an
LED answer `FAILED_PRECONDITION`.

### BlinkLed

Starts blinking in the background and returns at once: `on_time` on, `off_time`
off, `count` times, then the LED stays off. A `count` of 0 blinks until the
next `SetLed` or `BlinkLed`. Both times are between 10 ms and 1 hour.

### WatchButtons

Streams a `PRESSED` and a `RELEASED` event for every press of the buttons A to
D, from the moment of the call. A client that does not read its events fast
enough is disconnected with `RESOURCE_EXHAUSTED`.

## Examples

Draw a headline and refresh:

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" -d '{"ops":[{"rect":{"bounds":{"x":0,"y":0,"width":800,"height":120},"fill":{"ink":"INK_BLUE"}}},{"text":{"text":"Good morning","position":{"x":400,"y":60},"size":64,"paint":{"ink":"INK_WHITE"},"horizontalAlign":"HORIZONTAL_ALIGN_CENTER","verticalAlign":"VERTICAL_ALIGN_MIDDLE","font":{"builtin":"BUILTIN_FONT_BOLD"}}}]}' raspberrypi.local:50051 pimodash.v1.DisplayService/Draw
```

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" -d '{"wait":true}' raspberrypi.local:50051 pimodash.v1.DisplayService/Refresh
```

Show a photo in one call. grpcurl expects bytes as base64, and a photo is too
long for a command-line argument, so the request goes in on standard input:

```bash
{ printf '{"data":"'; base64 < photo.jpg | tr -d '\n'; printf '","fit":"FIT_COVER","wait":true}'; } | grpcurl -plaintext -H "authorization: Bearer $TOKEN" -d @ raspberrypi.local:50051 pimodash.v1.DisplayService/ShowImage
```

Follow refreshes and buttons:

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" raspberrypi.local:50051 pimodash.v1.DisplayService/WatchDisplay
```

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" raspberrypi.local:50051 pimodash.v1.PeripheralService/WatchButtons
```
