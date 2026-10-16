package spectra6

import (
	"image"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSpanAlignment(t *testing.T) {
	cases := []struct {
		name     string
		in       span
		multiple int
		want     span
	}{
		{"already aligned to four", span{100, 199}, 4, span{100, 199}},
		{"single column widens to four", span{5, 5}, 4, span{4, 7}},
		{"start rounds down and end rounds up", span{763, 797}, 4, span{760, 799}},
		{"origin stays at zero", span{0, 2}, 4, span{0, 3}},
		{"odd row pair", span{3, 3}, 2, span{2, 3}},
		{"even start odd end untouched", span{10, 59}, 2, span{10, 59}},
		{"odd start even end", span{1597, 1598}, 2, span{1596, 1599}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := c.in.aligned(c.multiple)
			require.Equal(t, c.want, got)
			require.Zero(t, got.size()%c.multiple)
		})
	}
}

func TestLayoutBounds(t *testing.T) {
	upright := layout{width: 800, height: 480}
	turned := layout{width: 600, height: 400, rotated: true}
	wide := layout{width: 1600, height: 1200, rotated: true}

	require.Equal(t, 480, upright.rows())
	require.Equal(t, 800, upright.columns())
	require.Equal(t, 600, turned.rows())
	require.Equal(t, 400, turned.columns())
	require.Equal(t, 1600, wide.rows())
	require.Equal(t, 1200, wide.columns())

	cases := []struct {
		name    string
		layout  layout
		region  image.Rectangle
		rows    span
		columns span
	}{
		{"upright square", upright, image.Rect(100, 100, 200, 200), span{100, 199}, span{100, 199}},
		{"upright pixel", upright, image.Rect(5, 7, 6, 8), span{7, 7}, span{5, 5}},
		{"upright far corner", upright, image.Rect(763, 457, 800, 480), span{457, 479}, span{763, 799}},
		{"upright row", upright, image.Rect(0, 239, 800, 240), span{239, 239}, span{0, 799}},
		{"upright everything", upright, image.Rect(0, 0, 800, 480), span{0, 479}, span{0, 799}},
		{"turned square", turned, image.Rect(100, 100, 200, 200), span{100, 199}, span{200, 299}},
		{"turned pixel", turned, image.Rect(5, 7, 6, 8), span{5, 5}, span{392, 392}},
		{"turned origin", turned, image.Rect(0, 0, 3, 5), span{0, 2}, span{395, 399}},
		{"turned far corner", turned, image.Rect(563, 377, 600, 400), span{563, 599}, span{0, 22}},
		{"turned row", turned, image.Rect(0, 199, 600, 200), span{0, 599}, span{200, 200}},
		{"turned column", turned, image.Rect(301, 0, 302, 400), span{301, 301}, span{0, 399}},
		{"turned everything", turned, image.Rect(0, 0, 600, 400), span{0, 599}, span{0, 399}},
		{"wide top left", wide, image.Rect(10, 10, 60, 60), span{10, 59}, span{1140, 1189}},
		{"wide everything", wide, image.Rect(0, 0, 1600, 1200), span{0, 1599}, span{0, 1199}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rows, columns := c.layout.bounds(c.region)
			require.Equal(t, c.rows, rows)
			require.Equal(t, c.columns, columns)
		})
	}
}

func TestWindowRegisters(t *testing.T) {
	require.Equal(t,
		[]byte{0x02, 0xF8, 0x03, 0x1F, 0x01, 0xC9, 0x01, 0xDF, 0x01},
		windowRegister(760, 799, 457, 479))
	require.Equal(t,
		[]byte{0x00, 0x00, 0x00, 0x03, 0x00, 0x00, 0x00, 0x04, 0x01},
		windowRegister(0, 3, 0, 4))
	require.Equal(t, []byte{0, 0, 0, 0, 0, 0, 0, 0, 0}, windowDisable())
}

func TestLayoutPack(t *testing.T) {
	codes := []byte{0, 1, 2, 3, 5, 6}

	upright := layout{width: 4, height: 2, codes: codes}
	uprightPix := []uint8{
		0, 1, 2, 3,
		4, 5, 0, 1,
	}
	require.Equal(t, []byte{0x01, 0x23, 0x56, 0x01}, upright.pack(uprightPix, span{0, 1}, span{0, 3}))
	require.Equal(t, []byte{0x56}, upright.pack(uprightPix, span{1, 1}, span{0, 1}))
	require.Equal(t, []byte{0x23, 0x01}, upright.pack(uprightPix, span{0, 1}, span{2, 3}))

	turned := layout{width: 2, height: 4, rotated: true, codes: codes}
	turnedPix := []uint8{
		0, 1,
		2, 3,
		4, 5,
		0, 1,
	}
	require.Equal(t, []byte{0x05, 0x20, 0x16, 0x31}, turned.pack(turnedPix, span{0, 1}, span{0, 3}))
	require.Equal(t, []byte{0x31}, turned.pack(turnedPix, span{1, 1}, span{2, 3}))
	require.Equal(t, []byte{0x05, 0x16}, turned.pack(turnedPix, span{0, 1}, span{0, 1}))
}

func TestHalfWindows(t *testing.T) {
	wide := layout{width: 1600, height: 1200, rotated: true}
	untouched := halfWindow{gates: span{0, 0}, sources: span{0, 15}}
	untouchedRegister := []byte{0x00, 0x00, 0x00, 0x1F, 0x00, 0x00, 0x00, 0x00, 0x01}

	cases := []struct {
		name      string
		region    image.Rectangle
		windows   [2]halfWindow
		registers [2][]byte
		rows      [2]span
		columns   [2]span
	}{
		{
			name:    "viewer top lands in the second half only",
			region:  image.Rect(10, 10, 60, 60),
			windows: [2]halfWindow{untouched, {gates: span{5, 29}, sources: span{540, 591}}},
			registers: [2][]byte{
				untouchedRegister,
				{0x04, 0x38, 0x04, 0x9F, 0x00, 0x05, 0x00, 0x1D, 0x01},
			},
			rows:    [2]span{{0, 1}, {10, 59}},
			columns: [2]span{{0, 15}, {1140, 1191}},
		},
		{
			name:    "viewer bottom lands in the first half only",
			region:  image.Rect(700, 800, 900, 1100),
			windows: [2]halfWindow{{gates: span{350, 449}, sources: span{100, 399}}, untouched},
			registers: [2][]byte{
				{0x00, 0xC8, 0x03, 0x1F, 0x01, 0x5E, 0x01, 0xC1, 0x01},
				untouchedRegister,
			},
			rows:    [2]span{{700, 899}, {0, 1}},
			columns: [2]span{{100, 399}, {600, 615}},
		},
		{
			name:   "region across the split widens both halves to sixteen columns",
			region: image.Rect(300, 590, 700, 610),
			windows: [2]halfWindow{
				{gates: span{150, 349}, sources: span{584, 599}},
				{gates: span{150, 349}, sources: span{0, 15}},
			},
			registers: [2][]byte{
				{0x04, 0x90, 0x04, 0xAF, 0x00, 0x96, 0x01, 0x5D, 0x01},
				{0x00, 0x00, 0x00, 0x1F, 0x00, 0x96, 0x01, 0x5D, 0x01},
			},
			rows:    [2]span{{300, 699}, {300, 699}},
			columns: [2]span{{584, 599}, {600, 615}},
		},
		{
			name:    "last viewer row above the split stays in the second half",
			region:  image.Rect(1000, 599, 1007, 600),
			windows: [2]halfWindow{untouched, {gates: span{500, 503}, sources: span{0, 15}}},
			registers: [2][]byte{
				untouchedRegister,
				{0x00, 0x00, 0x00, 0x1F, 0x01, 0xF4, 0x01, 0xF7, 0x01},
			},
			rows:    [2]span{{0, 1}, {1000, 1007}},
			columns: [2]span{{0, 15}, {600, 615}},
		},
		{
			name:    "first viewer row below the split stays in the first half",
			region:  image.Rect(1000, 600, 1007, 601),
			windows: [2]halfWindow{{gates: span{500, 503}, sources: span{584, 599}}, untouched},
			registers: [2][]byte{
				{0x04, 0x90, 0x04, 0xAF, 0x01, 0xF4, 0x01, 0xF7, 0x01},
				untouchedRegister,
			},
			rows:    [2]span{{1000, 1007}, {0, 1}},
			columns: [2]span{{584, 599}, {600, 615}},
		},
		{
			name:    "narrow region near the far edge is pushed back inside the half",
			region:  image.Rect(1597, 2, 1599, 11),
			windows: [2]halfWindow{untouched, {gates: span{798, 799}, sources: span{584, 599}}},
			registers: [2][]byte{
				untouchedRegister,
				{0x04, 0x90, 0x04, 0xAF, 0x03, 0x1E, 0x03, 0x1F, 0x01},
			},
			rows:    [2]span{{0, 1}, {1596, 1599}},
			columns: [2]span{{0, 15}, {1184, 1199}},
		},
		{
			name:    "single pixel next to the split",
			region:  image.Rect(3, 601, 4, 602),
			windows: [2]halfWindow{{gates: span{1, 1}, sources: span{584, 599}}, untouched},
			registers: [2][]byte{
				{0x04, 0x90, 0x04, 0xAF, 0x00, 0x01, 0x00, 0x01, 0x01},
				untouchedRegister,
			},
			rows:    [2]span{{2, 3}, {0, 1}},
			columns: [2]span{{584, 599}, {600, 615}},
		},
		{
			name:    "wide enough region keeps its snapped columns",
			region:  image.Rect(8, 1000, 10, 1100),
			windows: [2]halfWindow{{gates: span{4, 4}, sources: span{100, 199}}, untouched},
			registers: [2][]byte{
				{0x00, 0xC8, 0x01, 0x8F, 0x00, 0x04, 0x00, 0x04, 0x01},
				untouchedRegister,
			},
			rows:    [2]span{{8, 9}, {0, 1}},
			columns: [2]span{{100, 199}, {600, 615}},
		},
		{
			name:   "whole panel",
			region: image.Rect(0, 0, 1600, 1200),
			windows: [2]halfWindow{
				{gates: span{0, 799}, sources: span{0, 599}},
				{gates: span{0, 799}, sources: span{0, 599}},
			},
			registers: [2][]byte{
				{0x00, 0x00, 0x04, 0xAF, 0x00, 0x00, 0x03, 0x1F, 0x01},
				{0x00, 0x00, 0x04, 0xAF, 0x00, 0x00, 0x03, 0x1F, 0x01},
			},
			rows:    [2]span{{0, 1599}, {0, 1599}},
			columns: [2]span{{0, 599}, {600, 1199}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			windows := halfWindows(wide.bounds(c.region))
			require.Equal(t, c.windows, windows)
			for half, w := range windows {
				require.Equal(t, c.registers[half], w.register(), "half %d", half)
				require.Equal(t, c.rows[half], w.rows(), "half %d", half)
				require.Equal(t, c.columns[half], w.columns(half), "half %d", half)
			}
		})
	}
}
