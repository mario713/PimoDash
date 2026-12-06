package app

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/mario713/pimodash/internal/host"
	"github.com/mario713/pimodash/internal/inky"
	"github.com/mario713/pimodash/internal/inky/board"
)

const mebibyte = 1 << 20

func Detect(w io.Writer) error {
	info, err := host.NewReader(hostRoot).Read()
	if err != nil {
		return fmt.Errorf("app: %w", err)
	}
	if err := writeHost(w, info); err != nil {
		return err
	}

	eeprom, err := board.ReadEEPROM()
	if err != nil {
		return fmt.Errorf("app: no Inky board identified: %w", err)
	}
	return writeBoard(w, eeprom)
}

func writeHost(w io.Writer, info host.Info) error {
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "Host")
	fmt.Fprintf(table, "  Model\t%s\n", valueOrUnknown(info.Model))
	fmt.Fprintf(table, "  SoC\t%s\n", valueOrUnknown(info.SoC))
	fmt.Fprintf(table, "  Revision\t%s\n", valueOrUnknown(info.Revision))
	fmt.Fprintf(table, "  Memory\t%d MiB\n", info.MemoryTotalBytes/mebibyte)
	fmt.Fprintf(table, "  OS\t%s\n", valueOrUnknown(info.OS))
	fmt.Fprintf(table, "  Kernel\t%s\n", valueOrUnknown(info.Kernel))
	fmt.Fprintf(table, "  Architecture\t%s\n", info.Architecture)
	fmt.Fprintf(table, "  Hostname\t%s\n", info.Hostname)
	if info.CPUTemperatureCelsius != nil {
		fmt.Fprintf(table, "  CPU temperature\t%.1f °C\n", *info.CPUTemperatureCelsius)
	}
	return table.Flush()
}

func writeBoard(w io.Writer, eeprom inky.EEPROM) error {
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "Inky EEPROM")
	fmt.Fprintf(table, "  Display variant\t%d (%s)\n", eeprom.DisplayVariant, valueOrUnknown(eeprom.VariantName()))
	fmt.Fprintf(table, "  Resolution\t%d x %d\n", eeprom.Width, eeprom.Height)
	fmt.Fprintf(table, "  Colour\t%s\n", valueOrUnknown(eeprom.ColourName()))
	fmt.Fprintf(table, "  PCB revision\t%s\n", eeprom.PCBRevision())
	fmt.Fprintf(table, "  Written\t%s\n", valueOrUnknown(eeprom.WriteTime))

	spec, known := inky.SpecByVariant(eeprom.DisplayVariant)
	fmt.Fprintln(table, "Driver")
	if !known {
		fmt.Fprintf(table, "  Model\tnot supported (display variant %d)\n", eeprom.DisplayVariant)
		if err := table.Flush(); err != nil {
			return err
		}
		return fmt.Errorf("app: display variant %d is not a supported Inky Impression", eeprom.DisplayVariant)
	}
	fmt.Fprintf(table, "  Model\t%s\n", spec.Model)
	fmt.Fprintf(table, "  Name\t%s\n", spec.Name)
	fmt.Fprintf(table, "  Controller\t%s\n", spec.Controller)
	fmt.Fprintf(table, "  Panel\t%d x %d, %d inks\n", spec.Width, spec.Height, len(spec.Palette))
	fmt.Fprintf(table, "  Partial refresh\t%t\n", spec.PartialRefresh)
	fmt.Fprintf(table, "  LED\t%t\n", spec.LED != inky.NoPin)
	return table.Flush()
}

func valueOrUnknown(value string) string {
	if value == "" {
		return "unknown"
	}
	return value
}
