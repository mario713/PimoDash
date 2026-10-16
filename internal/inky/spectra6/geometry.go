package spectra6

import (
	"encoding/binary"
	"image"
)

const (
	halfColumns      = 600
	minWindowColumns = 16
)

type span struct {
	first, last int
}

func (s span) size() int {
	return s.last - s.first + 1
}

func (s span) aligned(multiple int) span {
	return span{first: s.first &^ (multiple - 1), last: s.last | (multiple - 1)}
}

type layout struct {
	width, height int
	rotated       bool
	codes         []byte
}

func (l layout) rows() int {
	if l.rotated {
		return l.width
	}
	return l.height
}

func (l layout) columns() int {
	if l.rotated {
		return l.height
	}
	return l.width
}

func (l layout) bounds(region image.Rectangle) (rows, columns span) {
	if l.rotated {
		return span{region.Min.X, region.Max.X - 1}, span{l.height - region.Max.Y, l.height - 1 - region.Min.Y}
	}
	return span{region.Min.Y, region.Max.Y - 1}, span{region.Min.X, region.Max.X - 1}
}

func (l layout) offset(row, column int) int {
	if l.rotated {
		return (l.height-1-column)*l.width + row
	}
	return row*l.width + column
}

func (l layout) columnStep() int {
	if l.rotated {
		return -l.width
	}
	return 1
}

func (l layout) pack(pix []uint8, rows, columns span) []byte {
	out := make([]byte, 0, rows.size()*columns.size()/2)
	step := l.columnStep()
	for row := rows.first; row <= rows.last; row++ {
		at := l.offset(row, columns.first)
		for range columns.size() / 2 {
			out = append(out, l.codes[pix[at]]<<4|l.codes[pix[at+step]])
			at += 2 * step
		}
	}
	return out
}

func windowRegister(a, b, c, d int) []byte {
	out := make([]byte, 0, 9)
	for _, v := range [...]int{a, b, c, d} {
		out = binary.BigEndian.AppendUint16(out, uint16(v))
	}
	return append(out, windowEnable)
}

func windowDisable() []byte {
	return make([]byte, 9)
}

type halfWindow struct {
	gates   span
	sources span
}

func halfWindows(rows, columns span) [2]halfWindow {
	rows = rows.aligned(2)
	var out [2]halfWindow
	for half := range out {
		base := half * halfColumns
		sources := span{max(columns.first, base) - base, min(columns.last, base+halfColumns-1) - base}
		if sources.first > sources.last {
			out[half] = halfWindow{sources: span{0, minWindowColumns - 1}}
			continue
		}
		sources = sources.aligned(4)
		if sources.size() < minWindowColumns {
			sources.last = min(sources.first+minWindowColumns-1, halfColumns-1)
			sources.first = sources.last - (minWindowColumns - 1)
		}
		out[half] = halfWindow{gates: span{rows.first / 2, rows.last / 2}, sources: sources}
	}
	return out
}

func (w halfWindow) register() []byte {
	return windowRegister(2*w.sources.first, 2*w.sources.last+1, w.gates.first, w.gates.last)
}

func (w halfWindow) rows() span {
	return span{2 * w.gates.first, 2*w.gates.last + 1}
}

func (w halfWindow) columns(half int) span {
	base := half * halfColumns
	return span{base + w.sources.first, base + w.sources.last}
}
