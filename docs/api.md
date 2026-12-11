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

## Conventions

Field names below are the proto names. In JSON, as used by grpcurl, they are
written in lowerCamelCase (`refresh_id` becomes `refreshId`), enum values are
written by name (`"INK_RED"`), `bytes` are base64 strings, and 64-bit integers
are strings. A field that is not set takes its default: `0`, `false`, an empty
string, or the `_UNSPECIFIED` enum value; grpcurl leaves such fields out of
its output, so black is printed as `{}`. "Required" means the request is
rejected with `INVALID_ARGUMENT` when the field is missing.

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

## Common types

### Point

| Field | Type | Description |
| --- | --- | --- |
| `x` | `int32` | Horizontal position in pixels, -32768 to 32767. |
| `y` | `int32` | Vertical position in pixels, -32768 to 32767. |

### Rect

| Field | Type | Description |
| --- | --- | --- |
| `x` | `int32` | Left edge, -32768 to 32767. |
| `y` | `int32` | Top edge, -32768 to 32767. |
| `width` | `uint32` | Width in pixels, 1 to 32767. |
| `height` | `uint32` | Height in pixels, 1 to 32767. |

### Rgb

| Field | Type | Description |
| --- | --- | --- |
| `red` | `uint32` | 0 to 255. |
| `green` | `uint32` | 0 to 255. |
| `blue` | `uint32` | 0 to 255. |

### Paint

Exactly one of:

| Field | Type | Description |
| --- | --- | --- |
| `ink` | `Ink` | One of the panel's inks. Pixels come out as exactly this ink. |
| `rgb` | `Rgb` | Any colour, dithered between the inks at refresh time. |

### Stroke

| Field | Type | Description |
| --- | --- | --- |
| `paint` | `Paint` | Required. |
| `width` | `float` | Line width in pixels, above 0 and at most 1024, centred on the outline. |

### RenderOptions

| Field | Type | Description |
| --- | --- | --- |
| `dither` | `Dither` | Dithering algorithm. Unset uses `display.dither`. |
| `saturation` | `optional float` | 0 to 1. Unset uses `display.saturation`. |

### Enums

| Enum | Values |
| --- | --- |
| `Ink` | `INK_BLACK`, `INK_WHITE`, `INK_YELLOW`, `INK_RED`, `INK_BLUE`, `INK_GREEN`, `INK_ORANGE` (7-colour panels only) |
| `Fit` | `FIT_CONTAIN` (default), `FIT_COVER`, `FIT_STRETCH`, `FIT_NONE` |
| `Dither` | `DITHER_FLOYD_STEINBERG`, `DITHER_ATKINSON`, `DITHER_BAYER`, `DITHER_NONE` |
| `Rotation` | `ROTATION_0`, `ROTATION_90`, `ROTATION_180`, `ROTATION_270` |
| `Speed` | `SPEED_NORMAL` (default), `SPEED_MEDIUM`, `SPEED_FAST` |
| `Button` | `BUTTON_A`, `BUTTON_B`, `BUTTON_C`, `BUTTON_D` |
| `RefreshState` | `REFRESH_STATE_QUEUED`, `REFRESH_STATE_STARTED`, `REFRESH_STATE_COMPLETED`, `REFRESH_STATE_FAILED`, `REFRESH_STATE_SUPERSEDED` |

## DeviceService

### GetDeviceInfo

`DeviceService` · unary

```protobuf
rpc GetDeviceInfo(GetDeviceInfoRequest) returns (GetDeviceInfoResponse);
```

Returns what the daemon runs on and what it drives.

#### Request

No fields.

#### Response

| Field | Type | Description |
| --- | --- | --- |
| `host` | `HostInfo` | The Raspberry Pi. |
| `display` | `DisplayInfo` | The panel. |
| `capabilities` | `Capabilities` | What the board supports. |
| `service` | `ServiceInfo` | The daemon. |

`HostInfo`:

| Field | Type | Description |
| --- | --- | --- |
| `model` | `string` | Pi model, for example `Raspberry Pi 4 Model B Rev 1.5`. |
| `revision` | `string` | Revision code. |
| `soc` | `string` | System on chip, for example `BCM2711`. |
| `serial` | `string` | Serial number. |
| `memory_total_bytes` | `uint64` | Installed memory. |
| `os` | `string` | Operating system name and version. |
| `kernel` | `string` | Kernel release. |
| `architecture` | `string` | CPU architecture, for example `arm64`. |
| `hostname` | `string` | Host name. |
| `cpu_temperature_celsius` | `optional double` | CPU temperature, when the Pi reports it. |

`DisplayInfo`:

| Field | Type | Description |
| --- | --- | --- |
| `model` | `string` | Model key, for example `impression-7.3-spectra6`. |
| `name` | `string` | Display name. |
| `controller` | `string` | Panel controller. |
| `width`, `height` | `uint32` | Native resolution. |
| `palette` | `repeated PaletteEntry` | Every ink with its ideal (`nominal`) and real (`measured`) `Rgb` colour. |
| `detection_source` | `DetectionSource` | `DETECTION_SOURCE_EEPROM`, `DETECTION_SOURCE_CONFIG` (from `display.model`) or `DETECTION_SOURCE_MOCK`. |
| `eeprom_variant` | `optional uint32` | Variant number from the EEPROM. |
| `eeprom_variant_name` | `string` | Variant name from the EEPROM. |
| `pcb_revision` | `string` | Board revision from the EEPROM. |
| `eeprom_written_at` | `string` | Programming date from the EEPROM. |

The EEPROM fields are set only when the EEPROM was read.

`Capabilities`:

| Field | Type | Description |
| --- | --- | --- |
| `led` | `bool` | The board has an LED. |
| `buttons` | `repeated Button` | Available buttons. |
| `partial_refresh` | `bool` | `Refresh` accepts a `region`. |
| `speeds` | `repeated Speed` | Accepted refresh speeds. |
| `border_inks` | `repeated Ink` | Inks accepted by `SetBorder`. |

`ServiceInfo`:

| Field | Type | Description |
| --- | --- | --- |
| `version` | `string` | Daemon version. |
| `api_version` | `string` | API version. |
| `commit` | `string` | Source commit. |
| `go_version` | `string` | Go version the daemon was built with. |

#### Errors

| Code | When |
| --- | --- |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |

#### Example

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" raspberrypi.local:50051 pimodash.v1.DeviceService/GetDeviceInfo
```

Response:

```json
{
  "host": {
    "model": "Raspberry Pi 4 Model B Rev 1.5",
    "revision": "…",
    "soc": "BCM2711",
    "architecture": "arm64",
    "hostname": "raspberrypi",
    "…": "…"
  },
  "display": {
    "model": "impression-7.3-spectra6",
    "name": "Inky Impression 7.3\" (Spectra 6)",
    "controller": "E673",
    "width": 800,
    "height": 480,
    "palette": [
      {
        "ink": "INK_WHITE",
        "nominal": {
          "red": 255,
          "green": 255,
          "blue": 255
        },
        "measured": {
          "red": 161,
          "green": 164,
          "blue": 165
        }
      },
      {
        "…": "one entry per ink"
      }
    ],
    "detectionSource": "DETECTION_SOURCE_MOCK"
  },
  "capabilities": {
    "led": true,
    "buttons": [
      "BUTTON_A",
      "BUTTON_B",
      "BUTTON_C",
      "BUTTON_D"
    ],
    "partialRefresh": true,
    "speeds": [
      "SPEED_NORMAL",
      "SPEED_MEDIUM",
      "SPEED_FAST"
    ],
    "borderInks": [
      "INK_BLACK",
      "INK_WHITE",
      "INK_YELLOW",
      "INK_RED",
      "INK_BLUE",
      "INK_GREEN"
    ]
  },
  "service": {
    "version": "dev",
    "apiVersion": "pimodash.v1",
    "commit": "unknown",
    "goVersion": "go1.27.1"
  }
}
```

#### See also

[GetDisplayState](#getdisplaystate)

## DisplayService

### GetDisplayState

`DisplayService` · unary

```protobuf
rpc GetDisplayState(GetDisplayStateRequest) returns (GetDisplayStateResponse);
```

Returns the current orientation, canvas size and border, and the state of the
refresh queue.

#### Request

No fields.

#### Response

`state`, a `DisplayState`:

| Field | Type | Description |
| --- | --- | --- |
| `rotation` | `Rotation` | Current rotation. |
| `flip_horizontal` | `bool` | Canvas mirrored left to right. |
| `flip_vertical` | `bool` | Canvas mirrored top to bottom. |
| `canvas_width`, `canvas_height` | `uint32` | Canvas size in the current orientation. |
| `border` | `Ink` | Border ink. |
| `refreshing` | `bool` | A refresh is running. |
| `refresh_pending` | `bool` | A refresh is waiting. |
| `last_refresh_id` | `uint64` | Id of the last successful refresh, 0 if none. |
| `last_refresh_time` | `Timestamp` | When it ended. |

#### Errors

| Code | When |
| --- | --- |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |

#### Example

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" raspberrypi.local:50051 pimodash.v1.DisplayService/GetDisplayState
```

Response:

```json
{
  "state": {
    "rotation": "ROTATION_0",
    "canvasWidth": 800,
    "canvasHeight": 480,
    "border": "INK_WHITE",
    "lastRefreshId": "2",
    "lastRefreshTime": "2026-12-11T00:41:57.318396Z"
  }
}
```

#### See also

[Refresh](#refresh), [SetOrientation](#setorientation), [WatchDisplay](#watchdisplay)

### Clear

`DisplayService` · unary

```protobuf
rpc Clear(ClearRequest) returns (ClearResponse);
```

Fills the whole canvas. Nothing changes on the glass until a refresh.

#### Request

| Field | Type | Description |
| --- | --- | --- |
| `paint` | `Paint` | Fill colour. Default: white. |

#### Response

No fields.

#### Errors

| Code | When |
| --- | --- |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |
| `INVALID_ARGUMENT` | The request breaks a validation rule; the message names the field and the rule. |
| `FAILED_PRECONDITION` | A `Paint` uses an ink this panel does not have, for example `INK_ORANGE` on a Spectra 6 panel. |
| `UNAVAILABLE` | The server is shutting down. |

#### Example

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" -d '{"paint":{"ink":"INK_WHITE"}}' raspberrypi.local:50051 pimodash.v1.DisplayService/Clear
```

Response:

```json
{}
```

#### See also

[Draw](#draw), [Refresh](#refresh)

### Draw

`DisplayService` · unary

```protobuf
rpc Draw(DrawRequest) returns (DrawResponse);
```

Applies operations to the canvas, in order. The call is atomic: if any
operation fails, the canvas is left exactly as it was. Nothing changes on the
glass until a refresh.

#### Request

| Field | Type | Description |
| --- | --- | --- |
| `ops` | `repeated DrawOp` | 1 to 1024 operations. Each sets exactly one of `rect`, `ellipse`, `line`, `polygon`, `text`, `image`. |
| `antialias` | `bool` | Smooth edges. Default `false`: hard edges, so shapes and text painted with an ink use only that ink. With `true` the in-between colours are dithered at refresh time, which looks softer but adds speckles around text on a panel with few inks. |

Shapes may extend beyond the canvas; the part outside is cut off. `rect`,
`ellipse` and `polygon` need `fill`, `stroke` or both.

`rect` (`DrawRect`):

| Field | Type | Description |
| --- | --- | --- |
| `bounds` | `Rect` | Required. |
| `fill` | `Paint` | Interior colour. |
| `stroke` | `Stroke` | Outline. |
| `corner_radius` | `float` | Rounded corners, 0 to 16384. |

`ellipse` (`DrawEllipse`):

| Field | Type | Description |
| --- | --- | --- |
| `bounds` | `Rect` | Required. The ellipse fills this rectangle. |
| `fill` | `Paint` | Interior colour. |
| `stroke` | `Stroke` | Outline. |

`line` (`DrawLine`):

| Field | Type | Description |
| --- | --- | --- |
| `points` | `repeated Point` | 2 to 4096 points, joined into a polyline. |
| `stroke` | `Stroke` | Required. |

`polygon` (`DrawPolygon`):

| Field | Type | Description |
| --- | --- | --- |
| `points` | `repeated Point` | 3 to 4096 points, closed automatically. |
| `fill` | `Paint` | Interior colour. |
| `stroke` | `Stroke` | Outline. |

`text` (`DrawText`):

| Field | Type | Description |
| --- | --- | --- |
| `text` | `string` | Required, at most 16384 bytes. A line feed starts a new line. |
| `position` | `Point` | Required. The anchor point. |
| `font` | `Font` | `builtin` (`BUILTIN_FONT_REGULAR`, `_BOLD`, `_ITALIC`, `_BOLD_ITALIC`, `_MONO`, `_MONO_BOLD`, the Go font family) or `asset_id` of an uploaded TrueType or OpenType font. Default: built-in regular. |
| `size` | `float` | Required. Font size in pixels, above 0 and at most 2048. |
| `paint` | `Paint` | Required. Text colour. |
| `horizontal_align` | `HorizontalAlign` | Where the anchor sits horizontally: `HORIZONTAL_ALIGN_LEFT` (default), `_CENTER`, `_RIGHT`. |
| `vertical_align` | `VerticalAlign` | Where the anchor sits vertically in the block of lines: `VERTICAL_ALIGN_TOP` (default), `_MIDDLE`, `_BOTTOM`. |
| `max_width` | `float` | When above 0, wrap lines at word boundaries to this width in pixels. |
| `line_spacing` | `float` | Multiplier of the font's line height, 0 to 10. Default 1. |

Text whose glyphs would cover more than 67,108,864 pixels in one operation is
rejected.

`image` (`DrawImage`):

| Field | Type | Description |
| --- | --- | --- |
| `asset_id` | `string` | An uploaded image. Set this or `data`. |
| `data` | `bytes` | The image file inline. PNG, JPEG, GIF (first frame), BMP, TIFF, WebP and SVG are accepted. |
| `dest` | `Rect` | Where to place the image. Default: the whole canvas. |
| `fit` | `Fit` | `FIT_CONTAIN` (default) scales to fit inside `dest`, `FIT_COVER` fills `dest` and crops, `FIT_STRETCH` ignores the aspect ratio, `FIT_NONE` keeps the original size. The image is centred in `dest` and never drawn outside it. |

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

#### Response

No fields.

#### Errors

| Code | When |
| --- | --- |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |
| `INVALID_ARGUMENT` | The request breaks a validation rule; the message names the field and the rule. |
| `INVALID_ARGUMENT` | An operation cannot be drawn: the message starts with `op <n>:` and names the problem, for example text too large, a font that cannot be parsed, or a bad image. |
| `NOT_FOUND` | `asset_id` names an asset that does not exist. |
| `INVALID_ARGUMENT` | The image cannot be decoded, its format is not supported, it exceeds `display.max_image_pixels` or 32767 pixels per side, an SVG exceeds the SVG limits, or the asset is a font instead of an image. |
| `FAILED_PRECONDITION` | A `Paint` uses an ink this panel does not have, for example `INK_ORANGE` on a Spectra 6 panel. |
| `UNAVAILABLE` | The server is shutting down. |

#### Example

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" -d '{"ops":[{"rect":{"bounds":{"x":20,"y":20,"width":200,"height":100},"fill":{"ink":"INK_YELLOW"},"stroke":{"paint":{"ink":"INK_BLACK"},"width":4}}}]}' raspberrypi.local:50051 pimodash.v1.DisplayService/Draw
```

Response:

```json
{}
```

#### See also

[Clear](#clear), [Refresh](#refresh), [UploadAsset](#uploadasset), [GetPreview](#getpreview)

### Refresh

`DisplayService` · unary

```protobuf
rpc Refresh(RefreshRequest) returns (RefreshResponse);
```

Puts the canvas on the glass. See [Refresh queue](#refresh-queue).

#### Request

| Field | Type | Description |
| --- | --- | --- |
| `region` | `Rect` | Refresh only this rectangle. Spectra 6 panels only; other panels answer `FAILED_PRECONDITION`. Must lie inside the canvas. The panel may refresh a slightly larger area, because its window is aligned to a few pixels. Default: the full panel. |
| `speed` | `Speed` | `SPEED_NORMAL` (default), `SPEED_MEDIUM` or `SPEED_FAST`. Faster speeds are available on Spectra 6 panels and give weaker colours. |
| `wait` | `bool` | Return when the refresh has finished instead of when it is queued. |
| `render` | `RenderOptions` | Dithering and saturation for this refresh. |

#### Response

| Field | Type | Description |
| --- | --- | --- |
| `refresh_id` | `uint64` | Id of the refresh. With `wait`, the id of the request that finally ran. |
| `state` | `RefreshState` | `REFRESH_STATE_QUEUED` without `wait`, `REFRESH_STATE_COMPLETED` with it. |

#### Errors

| Code | When |
| --- | --- |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |
| `INVALID_ARGUMENT` | The request breaks a validation rule; the message names the field and the rule. |
| `INVALID_ARGUMENT` | `region` is empty or not inside the canvas. |
| `FAILED_PRECONDITION` | `region` or a `speed` other than `SPEED_NORMAL` on a panel that does not support it. |
| `INVALID_ARGUMENT` | `render.dither` or `render.saturation` is out of range. |
| `UNAVAILABLE` | With `wait`, the refresh failed on the panel. The daemon log has the cause. |
| `DEADLINE_EXCEEDED` | With `wait`, the client deadline ended before the refresh did. The refresh still runs. |
| `UNAVAILABLE` | The server is shutting down. |

#### Example

Queue a refresh and return at once:

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" raspberrypi.local:50051 pimodash.v1.DisplayService/Refresh
```

```json
{
  "refreshId": "1",
  "state": "REFRESH_STATE_QUEUED"
}
```

Refresh and wait until the picture is on the glass:

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" -d '{"wait":true}' raspberrypi.local:50051 pimodash.v1.DisplayService/Refresh
```

```json
{
  "refreshId": "2",
  "state": "REFRESH_STATE_COMPLETED"
}
```

#### See also

[Draw](#draw), [ShowImage](#showimage), [WatchDisplay](#watchdisplay), [GetPreview](#getpreview)

### ShowImage

`DisplayService` · unary

```protobuf
rpc ShowImage(ShowImageRequest) returns (ShowImageResponse);
```

Replaces the canvas with one image and refreshes the full panel, in one step.
If the image cannot be loaded, the canvas is left as it was.

#### Request

| Field | Type | Description |
| --- | --- | --- |
| `asset_id` | `string` | An uploaded image. Set this or `data`. |
| `data` | `bytes` | The image file inline, in any format `DrawImage` accepts. |
| `fit` | `Fit` | How the image is placed on the whole canvas. Default `FIT_CONTAIN`. |
| `background` | `Paint` | Fill behind the image. Default: white. |
| `render` | `RenderOptions` | Dithering and saturation. |
| `speed` | `Speed` | As in `Refresh`. |
| `wait` | `bool` | As in `Refresh`. |

#### Response

`refresh_id` and `state`, as in `Refresh`.

grpcurl expects bytes as base64, and a photo is too long for a command-line
argument, so the request goes in on standard input:

#### Errors

| Code | When |
| --- | --- |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |
| `INVALID_ARGUMENT` | The request breaks a validation rule; the message names the field and the rule. |
| `INVALID_ARGUMENT` | The image cannot be decoded, its format is not supported, it exceeds `display.max_image_pixels` or 32767 pixels per side, an SVG exceeds the SVG limits, or the asset is a font instead of an image. |
| `NOT_FOUND` | `asset_id` names an asset that does not exist. |
| `FAILED_PRECONDITION` | `background` uses an ink the panel does not have, or `speed` is not supported. |
| `INVALID_ARGUMENT` | `render.dither` or `render.saturation` is out of range. |
| `UNAVAILABLE` | With `wait`, the refresh failed on the panel. The daemon log has the cause. |
| `DEADLINE_EXCEEDED` | With `wait`, the client deadline ended before the refresh did. The refresh still runs. |
| `UNAVAILABLE` | The server is shutting down. |

#### Example

```bash
{ printf '{"data":"'; base64 < photo.jpg | tr -d '\n'; printf '","fit":"FIT_COVER","wait":true}'; } | grpcurl -plaintext -H "authorization: Bearer $TOKEN" -d @ raspberrypi.local:50051 pimodash.v1.DisplayService/ShowImage
```

Response:

```json
{
  "refreshId": "2",
  "state": "REFRESH_STATE_COMPLETED"
}
```

#### See also

[UploadAsset](#uploadasset), [Refresh](#refresh), [Draw](#draw)

### SetOrientation

`DisplayService` · unary

```protobuf
rpc SetOrientation(SetOrientationRequest) returns (SetOrientationResponse);
```

Sets the rotation and mirroring of the canvas. Changing the orientation clears
the canvas to white. The orientation at start-up comes from the configuration;
a change made through the API lasts until the daemon restarts.

#### Request

| Field | Type | Description |
| --- | --- | --- |
| `rotation` | `Rotation` | Required. How far the panel is turned clockwise from its native landscape position. At `ROTATION_90` the top of the canvas is the edge that is on the left in the native position. |
| `flip_horizontal` | `bool` | Mirror left to right, as the viewer sees it. |
| `flip_vertical` | `bool` | Mirror top to bottom, as the viewer sees it. |

#### Response

| Field | Type | Description |
| --- | --- | --- |
| `canvas_width` | `uint32` | New canvas width. |
| `canvas_height` | `uint32` | New canvas height. |

#### Errors

| Code | When |
| --- | --- |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |
| `INVALID_ARGUMENT` | The request breaks a validation rule; the message names the field and the rule. |
| `UNAVAILABLE` | The server is shutting down. |

#### Example

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" -d '{"rotation":"ROTATION_90"}' raspberrypi.local:50051 pimodash.v1.DisplayService/SetOrientation
```

Response:

```json
{
  "canvasWidth": 480,
  "canvasHeight": 800
}
```

#### See also

[GetDisplayState](#getdisplaystate), [Draw](#draw)

### SetBorder

`DisplayService` · unary

```protobuf
rpc SetBorder(SetBorderRequest) returns (SetBorderResponse);
```

Sets the ink of the panel's border. It takes effect with the next refresh.

#### Request

| Field | Type | Description |
| --- | --- | --- |
| `ink` | `Ink` | Required. Must be in `Capabilities.border_inks`. |

#### Response

No fields.

#### Errors

| Code | When |
| --- | --- |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |
| `INVALID_ARGUMENT` | The request breaks a validation rule; the message names the field and the rule. |
| `FAILED_PRECONDITION` | The ink is not in `Capabilities.border_inks`. |
| `UNAVAILABLE` | The server is shutting down. |

#### Example

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" -d '{"ink":"INK_BLACK"}' raspberrypi.local:50051 pimodash.v1.DisplayService/SetBorder
```

Response:

```json
{}
```

#### See also

[Refresh](#refresh), [GetDeviceInfo](#getdeviceinfo)

### GetPreview

`DisplayService` · unary

```protobuf
rpc GetPreview(GetPreviewRequest) returns (GetPreviewResponse);
```

Returns what a refresh would show now: the canvas in its own orientation,
reduced to the panel's inks. It does not touch the panel.

#### Request

| Field | Type | Description |
| --- | --- | --- |
| `render` | `RenderOptions` | Dithering and saturation to preview. |

#### Response

| Field | Type | Description |
| --- | --- | --- |
| `png` | `bytes` | PNG image. |
| `width` | `uint32` | Image width. |
| `height` | `uint32` | Image height. |

#### Errors

| Code | When |
| --- | --- |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |
| `INVALID_ARGUMENT` | The request breaks a validation rule; the message names the field and the rule. |
| `INVALID_ARGUMENT` | `render.dither` or `render.saturation` is out of range. |

#### Example

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" raspberrypi.local:50051 pimodash.v1.DisplayService/GetPreview | jq -r .png | base64 -d > preview.png
```

Response:

```json
{
  "png": "iVBORw0KGgoAAAANSUhEUgAA...",
  "width": 800,
  "height": 480
}
```

#### See also

[Refresh](#refresh), [Draw](#draw)

### WatchDisplay

`DisplayService` · server stream

```protobuf
rpc WatchDisplay(WatchDisplayRequest) returns (stream WatchDisplayResponse);
```

Streams one event for every step of every refresh, from the moment of the
call. A client that does not read its events fast enough is disconnected with
`RESOURCE_EXHAUSTED`.

#### Request

No fields.

#### Response

A stream of messages; each message has an `event`, a `DisplayEvent`:

| Field | Type | Description |
| --- | --- | --- |
| `refresh_id` | `uint64` | The refresh the event belongs to. |
| `state` | `RefreshState` | The step that was reached. |
| `time` | `Timestamp` | When it happened. |
| `error` | `string` | Error text, with `REFRESH_STATE_FAILED`. |
| `superseded_by` | `uint64` | Id of the replacing request, with `REFRESH_STATE_SUPERSEDED`. |
| `duration` | `Duration` | Length of the refresh, with `REFRESH_STATE_COMPLETED`. |

#### Errors

| Code | When |
| --- | --- |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |
| `RESOURCE_EXHAUSTED` | The client did not read its events fast enough and was disconnected. |
| `UNAVAILABLE` | The server is shutting down. |

#### Example

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" raspberrypi.local:50051 pimodash.v1.DisplayService/WatchDisplay
```

Stream for a refresh that completes, then two quick requests where the second replaces the first while it waits (grpcurl prints them pretty-printed):

```json
{"event": {"refreshId": "3", "state": "REFRESH_STATE_QUEUED", "time": "2026-12-11T00:41:58.886962Z"}}
{"event": {"refreshId": "3", "state": "REFRESH_STATE_STARTED", "time": "2026-12-11T00:41:58.886967Z"}}
{"event": {"refreshId": "3", "state": "REFRESH_STATE_COMPLETED", "time": "2026-12-11T00:41:58.941483Z", "duration": "0.054515500s"}}
{"event": {"refreshId": "4", "state": "REFRESH_STATE_QUEUED", "time": "2026-12-11T00:41:58.958394Z"}}
{"event": {"refreshId": "4", "state": "REFRESH_STATE_STARTED", "time": "2026-12-11T00:41:58.958425Z"}}
{"event": {"refreshId": "5", "state": "REFRESH_STATE_QUEUED", "time": "2026-12-11T00:41:58.975476Z"}}
{"event": {"refreshId": "6", "state": "REFRESH_STATE_QUEUED", "time": "2026-12-11T00:41:58.992412Z"}}
{"event": {"refreshId": "5", "state": "REFRESH_STATE_SUPERSEDED", "time": "2026-12-11T00:41:58.992412Z", "supersededBy": "6"}}
{"event": {"refreshId": "4", "state": "REFRESH_STATE_COMPLETED", "time": "2026-12-11T00:41:59.002953Z", "duration": "0.044528084s"}}
{"event": {"refreshId": "6", "state": "REFRESH_STATE_STARTED", "time": "2026-12-11T00:41:59.002987Z"}}
{"event": {"refreshId": "6", "state": "REFRESH_STATE_COMPLETED", "time": "2026-12-11T00:41:59.044744Z", "duration": "0.041756417s"}}
```

#### See also

[Refresh](#refresh), [ShowImage](#showimage)

## AssetService

Assets are images and fonts kept on the Pi, so that requests can refer to them
by id instead of sending the bytes every time. They survive restarts.

An id is 1 to 64 characters from `a-z`, `0-9`, `.`, `_` and `-`, starting with
a letter or digit.

`Asset`:

| Field | Type | Description |
| --- | --- | --- |
| `id` | `string` | Asset id. |
| `kind` | `AssetKind` | `ASSET_KIND_IMAGE` or `ASSET_KIND_FONT`. |
| `media_type` | `string` | Detected media type, for example `image/png`. |
| `size_bytes` | `uint64` | File size. |
| `sha256` | `string` | SHA-256 of the file, hex encoded. |
| `created_at` | `Timestamp` | When it was stored. |

### UploadAsset

`AssetService` · client stream

```protobuf
rpc UploadAsset(stream UploadAssetRequest) returns (UploadAssetResponse);
```

Stores an image or a font on the Pi under an id. The file is sent as a client
stream of chunks. The daemon recognises images and fonts by their content,
checks that the file can be decoded, and stores it. Uploading to an existing id
replaces that asset.

#### Request

A stream of messages; each message sets exactly one of:

| Field | Type | Description |
| --- | --- | --- |
| `header` | `UploadAssetHeader` | First message only: `{ id }`. |
| `chunk` | `bytes` | Every following message: the next part of the file. |

#### Response

| Field | Type | Description |
| --- | --- | --- |
| `asset` | `Asset` | The stored asset. |

#### Errors

| Code | When |
| --- | --- |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |
| `INVALID_ARGUMENT` | The request breaks a validation rule; the message names the field and the rule. |
| `INVALID_ARGUMENT` | The first message is not a `header`, a later message is a `header`, the file is empty, or the content is neither a supported image nor a font. |
| `RESOURCE_EXHAUSTED` | The file exceeds `assets.max_asset_bytes`, or the store would exceed `assets.max_total_bytes`. |

#### Example

```bash
{ printf '{"header":{"id":"photo.jpg"}}\n{"chunk":"'; base64 < photo.jpg | tr -d '\n'; printf '"}'; } | grpcurl -plaintext -H "authorization: Bearer $TOKEN" -d @ raspberrypi.local:50051 pimodash.v1.AssetService/UploadAsset
```

Response:

```json
{
  "asset": {
    "id": "photo.jpg",
    "kind": "ASSET_KIND_IMAGE",
    "mediaType": "image/png",
    "sizeBytes": "2165",
    "sha256": "0e627dd6a4dc51298d1eb50859b1290f5113cbb91c8b210225eeb76fc39c5150",
    "createdAt": "2026-12-11T00:41:57.355704766Z"
  }
}
```

#### See also

[ListAssets](#listassets), [DeleteAsset](#deleteasset), [ShowImage](#showimage), [Draw](#draw)

### ListAssets

`AssetService` · unary

```protobuf
rpc ListAssets(ListAssetsRequest) returns (ListAssetsResponse);
```

Lists the stored assets, optionally only images or only fonts.

#### Request

| Field | Type | Description |
| --- | --- | --- |
| `kind` | `AssetKind` | Only assets of this kind. Default: all. |

#### Response

| Field | Type | Description |
| --- | --- | --- |
| `assets` | `repeated Asset` | Ordered by id. |

#### Errors

| Code | When |
| --- | --- |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |
| `INVALID_ARGUMENT` | The request breaks a validation rule; the message names the field and the rule. |

#### Example

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" -d '{"kind":"ASSET_KIND_IMAGE"}' raspberrypi.local:50051 pimodash.v1.AssetService/ListAssets
```

Response:

```json
{
  "assets": [
    {
      "id": "photo.jpg",
      "kind": "ASSET_KIND_IMAGE",
      "mediaType": "image/png",
      "sizeBytes": "2165",
      "sha256": "0e627dd6a4dc51298d1eb50859b1290f5113cbb91c8b210225eeb76fc39c5150",
      "createdAt": "2026-12-11T00:41:57.355704766Z"
    }
  ]
}
```

#### See also

[UploadAsset](#uploadasset), [DeleteAsset](#deleteasset)

### DeleteAsset

`AssetService` · unary

```protobuf
rpc DeleteAsset(DeleteAssetRequest) returns (DeleteAssetResponse);
```

Deletes a stored asset. Requests that refer to it afterwards fail with
`NOT_FOUND`.

#### Request

| Field | Type | Description |
| --- | --- | --- |
| `id` | `string` | Asset to delete. An unknown id gives `NOT_FOUND`. |

#### Response

No fields.

#### Errors

| Code | When |
| --- | --- |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |
| `INVALID_ARGUMENT` | The request breaks a validation rule; the message names the field and the rule. |
| `NOT_FOUND` | No asset has this id. |

#### Example

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" -d '{"id":"photo.jpg"}' raspberrypi.local:50051 pimodash.v1.AssetService/DeleteAsset
```

Response:

```json
{}
```

#### See also

[UploadAsset](#uploadasset), [ListAssets](#listassets)

## PeripheralService

### SetLed

`PeripheralService` · unary

```protobuf
rpc SetLed(SetLedRequest) returns (SetLedResponse);
```

Switches the board LED on or off and stops a running blink. Boards without an
LED answer `FAILED_PRECONDITION`.

#### Request

| Field | Type | Description |
| --- | --- | --- |
| `on` | `bool` | `true` for on, `false` for off. |

#### Response

No fields.

#### Errors

| Code | When |
| --- | --- |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |
| `FAILED_PRECONDITION` | The board has no LED (7-colour models). |
| `UNAVAILABLE` | The server is shutting down. |

#### Example

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" -d '{"on":true}' raspberrypi.local:50051 pimodash.v1.PeripheralService/SetLed
```

Response:

```json
{}
```

#### See also

[BlinkLed](#blinkled), [GetDeviceInfo](#getdeviceinfo)

### BlinkLed

`PeripheralService` · unary

```protobuf
rpc BlinkLed(BlinkLedRequest) returns (BlinkLedResponse);
```

Starts blinking in the background and returns at once. The LED stays off
afterwards.

#### Request

| Field | Type | Description |
| --- | --- | --- |
| `on_time` | `Duration` | Required. 10 ms to 1 hour. |
| `off_time` | `Duration` | Required. 10 ms to 1 hour. |
| `count` | `uint32` | Number of blinks, at most 100000. 0 blinks until the next `SetLed` or `BlinkLed`. |

#### Response

No fields.

#### Errors

| Code | When |
| --- | --- |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |
| `INVALID_ARGUMENT` | The request breaks a validation rule; the message names the field and the rule. |
| `FAILED_PRECONDITION` | The board has no LED (7-colour models). |
| `UNAVAILABLE` | The server is shutting down. |

#### Example

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" -d '{"onTime":"0.2s","offTime":"0.3s","count":5}' raspberrypi.local:50051 pimodash.v1.PeripheralService/BlinkLed
```

Response:

```json
{}
```

#### See also

[SetLed](#setled)

### WatchButtons

`PeripheralService` · server stream

```protobuf
rpc WatchButtons(WatchButtonsRequest) returns (stream WatchButtonsResponse);
```

Streams a press and a release event for every press of the buttons A to D, from
the moment of the call. A client that does not read its events fast enough is
disconnected with `RESOURCE_EXHAUSTED`.

#### Request

No fields.

#### Response

A stream of messages; each message has an `event`, a `ButtonEvent`:

| Field | Type | Description |
| --- | --- | --- |
| `button` | `Button` | Which button. |
| `action` | `ButtonAction` | `BUTTON_ACTION_PRESSED` or `BUTTON_ACTION_RELEASED`. |
| `time` | `Timestamp` | When the edge was seen. |

#### Errors

| Code | When |
| --- | --- |
| `UNAUTHENTICATED` | The bearer token is missing or wrong. |
| `RESOURCE_EXHAUSTED` | The client did not read its events fast enough and was disconnected. |
| `UNAVAILABLE` | The server is shutting down. |

#### Example

```bash
grpcurl -plaintext -H "authorization: Bearer $TOKEN" raspberrypi.local:50051 pimodash.v1.PeripheralService/WatchButtons
```

Stream, one message per line (grpcurl prints them pretty-printed):

```json
{"event":{"button":"BUTTON_A","action":"BUTTON_ACTION_PRESSED","time":"2026-12-11T00:41:58.886962Z"}}
{"event":{"button":"BUTTON_A","action":"BUTTON_ACTION_RELEASED","time":"2026-12-11T00:41:59.121530Z"}}
```

#### See also

[GetDeviceInfo](#getdeviceinfo), [SetLed](#setled)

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
