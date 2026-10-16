package inky

import (
	"fmt"
	"image/color"
)

type Ink uint8

const (
	InkBlack Ink = iota + 1
	InkWhite
	InkYellow
	InkRed
	InkBlue
	InkGreen
	InkOrange
)

var inkNames = map[Ink]string{
	InkBlack:  "black",
	InkWhite:  "white",
	InkYellow: "yellow",
	InkRed:    "red",
	InkBlue:   "blue",
	InkGreen:  "green",
	InkOrange: "orange",
}

func (i Ink) String() string {
	if name, ok := inkNames[i]; ok {
		return name
	}
	return fmt.Sprintf("ink(%d)", uint8(i))
}

func ParseInk(name string) (Ink, error) {
	for ink, n := range inkNames {
		if n == name {
			return ink, nil
		}
	}
	return 0, fmt.Errorf("unknown ink %q", name)
}

type InkColor struct {
	Ink      Ink
	Nominal  color.RGBA
	Measured color.RGBA
}
