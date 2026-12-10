# Third-party notices

## Pimoroni Inky

The panel drivers in `internal/inky/acep` and `internal/inky/spectra6`, the EEPROM
layout and variant table in `internal/inky`, and the reference model in
`tools/reftrace` are ports of, or derived from, the Pimoroni Inky Python library,
version 2.7.1 (<https://github.com/pimoroni/inky>), which is distributed under the
MIT licence reproduced below.

```
MIT License

Copyright (c) 2018 Pimoroni Ltd.

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## Go modules

The binary links the Go modules listed in `go.mod`. `make licenses` collects the
licence text and notice file of every linked module, and the source code where
a licence asks for it, into `licenses/`. Release archives carry that directory,
and the Debian package installs it in `/usr/share/doc/pimodashd/licenses`.

Three of the modules need a statement of their own:

- **FreeType.** `github.com/golang/freetype`, which the drawing library uses to
  rasterise shapes, is used under the FreeType Project License. Portions of this
  software are copyright (c) 2010 The FreeType Project (www.freetype.org). All
  rights reserved.
- **dither.** `github.com/makeworld-the-better-one/dither/v2` is distributed
  under the Mozilla Public License 2.0. Its source code is available at
  <https://github.com/makeworld-the-better-one/dither>.
- **Go fonts.** The built-in fonts are the Go fonts from
  `golang.org/x/image/font/gofont`, copyright (c) 2016 Bigelow & Holmes Inc.,
  distributed under the same BSD-style licence as the Go project. The full text
  is in `font/gofont/ttfs/README` of that module.

## Test data

`internal/render/testdata/cff.otf` is the CFF test font from the Go project's
`golang.org/x/image` module (copyright The Go Authors, BSD-style licence). It
is used by tests only and is not part of the binary.
