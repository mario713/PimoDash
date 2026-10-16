package inky

import (
	"encoding/binary"
	"fmt"
)

const (
	EEPROMAddress = 0x50
	EEPROMSize    = 29
)

var variantNames = [...]string{
	1:  "Red pHAT (High-Temp)",
	2:  "Yellow wHAT",
	3:  "Black wHAT",
	4:  "Black pHAT",
	5:  "Yellow pHAT",
	6:  "Red wHAT",
	7:  "Red wHAT (High-Temp)",
	8:  "Red wHAT",
	10: "Black pHAT (SSD1608)",
	11: "Red pHAT (SSD1608)",
	12: "Yellow pHAT (SSD1608)",
	14: "7-Colour (UC8159)",
	15: "7-Colour 640x400 (UC8159)",
	16: "7-Colour 640x400 (UC8159)",
	17: "Black wHAT (SSD1683)",
	18: "Red wHAT (SSD1683)",
	19: "Yellow wHAT (SSD1683)",
	20: "7-Colour 800x480 (AC073TC1A)",
	21: "Spectra 6 13.3 1600 x 1200 (EL133UF1)",
	22: "Spectra 6 7.3 800 x 480 (E673)",
	23: "Red/Yellow pHAT (JD79661)",
	24: "Red/Yellow wHAT (JD79668)",
	25: "Spectra 6 4.0 600 x 400 (E640)",
	26: "Spectra 6 7.3 800 x 480 (E673) AC",
	27: "Spectra 6 13.3 1600 x 1200 (EL133UF1) AC",
	28: "Red/Yellow wHAT (SSD2683)",
}

var colourNames = [...]string{
	1: "black",
	2: "red",
	3: "yellow",
	5: "7colour",
	6: "spectra6",
	7: "red/yellow",
}

type EEPROM struct {
	Width          uint16
	Height         uint16
	Colour         uint8
	PCBVariant     uint8
	DisplayVariant uint8
	WriteTime      string
}

func DecodeEEPROM(data []byte) (EEPROM, error) {
	if len(data) != EEPROMSize {
		return EEPROM{}, fmt.Errorf("eeprom: got %d bytes, want %d", len(data), EEPROMSize)
	}
	written := int(data[7])
	if written > EEPROMSize-8 {
		written = EEPROMSize - 8
	}
	return EEPROM{
		Width:          binary.LittleEndian.Uint16(data[0:2]),
		Height:         binary.LittleEndian.Uint16(data[2:4]),
		Colour:         data[4],
		PCBVariant:     data[5],
		DisplayVariant: data[6],
		WriteTime:      string(data[8 : 8+written]),
	}, nil
}

func (e EEPROM) VariantName() string {
	if int(e.DisplayVariant) < len(variantNames) {
		return variantNames[e.DisplayVariant]
	}
	return ""
}

func (e EEPROM) ColourName() string {
	if int(e.Colour) < len(colourNames) {
		return colourNames[e.Colour]
	}
	return ""
}

func (e EEPROM) PCBRevision() string {
	return fmt.Sprintf("%d.%d", e.PCBVariant/10, e.PCBVariant%10)
}
