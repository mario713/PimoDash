package server

import (
	"context"
	"strings"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
	"github.com/mario713/pimodash/internal/host"
	"github.com/mario713/pimodash/internal/inky"
)

type deviceService struct {
	pimodashv1.UnimplementedDeviceServiceServer
	host      Host
	spec      inky.Spec
	detection inky.Detection
	build     Build
}

func (s *deviceService) GetDeviceInfo(context.Context, *pimodashv1.GetDeviceInfoRequest) (*pimodashv1.GetDeviceInfoResponse, error) {
	info, err := s.host.Read()
	if err != nil {
		return nil, statusError(err)
	}
	return &pimodashv1.GetDeviceInfoResponse{
		Host:         hostInfoToProto(info),
		Display:      displayInfoToProto(s.spec, s.detection),
		Capabilities: capabilitiesToProto(s.spec),
		Service: &pimodashv1.ServiceInfo{
			Version:    s.build.Version,
			ApiVersion: APIVersion,
			Commit:     s.build.Commit,
			GoVersion:  s.build.GoVersion,
		},
	}, nil
}

func hostInfoToProto(info host.Info) *pimodashv1.HostInfo {
	return &pimodashv1.HostInfo{
		Model:                 info.Model,
		Revision:              info.Revision,
		Soc:                   info.SoC,
		Serial:                info.Serial,
		MemoryTotalBytes:      info.MemoryTotalBytes,
		Os:                    info.OS,
		Kernel:                info.Kernel,
		Architecture:          info.Architecture,
		Hostname:              info.Hostname,
		CpuTemperatureCelsius: info.CPUTemperatureCelsius,
	}
}

func displayInfoToProto(spec inky.Spec, detection inky.Detection) *pimodashv1.DisplayInfo {
	info := &pimodashv1.DisplayInfo{
		Model:           spec.Model,
		Name:            spec.Name,
		Controller:      string(spec.Controller),
		Width:           uint32(spec.Width),
		Height:          uint32(spec.Height),
		Palette:         paletteToProto(spec.Palette),
		DetectionSource: pimodashv1.DetectionSource(detection.Source),
	}
	if eeprom := detection.EEPROM; eeprom != nil {
		variant := uint32(eeprom.DisplayVariant)
		info.EepromVariant = &variant
		info.EepromVariantName = eeprom.VariantName()
		info.PcbRevision = eeprom.PCBRevision()
		info.EepromWrittenAt = strings.ToValidUTF8(eeprom.WriteTime, "�")
	}
	return info
}

func paletteToProto(palette []inky.InkColor) []*pimodashv1.PaletteEntry {
	entries := make([]*pimodashv1.PaletteEntry, len(palette))
	for i, c := range palette {
		entries[i] = &pimodashv1.PaletteEntry{
			Ink:      pimodashv1.Ink(c.Ink),
			Nominal:  rgbToProto(c.Nominal),
			Measured: rgbToProto(c.Measured),
		}
	}
	return entries
}

func capabilitiesToProto(spec inky.Spec) *pimodashv1.Capabilities {
	capabilities := &pimodashv1.Capabilities{
		Led:            spec.LED != inky.NoPin,
		Buttons:        make([]pimodashv1.Button, len(spec.Buttons)),
		PartialRefresh: spec.PartialRefresh,
		Speeds:         make([]pimodashv1.Speed, len(spec.Speeds)),
		BorderInks:     make([]pimodashv1.Ink, len(spec.Palette)),
	}
	for i, button := range spec.Buttons {
		capabilities.Buttons[i] = buttonToProto(button.Name)
	}
	for i, speed := range spec.Speeds {
		capabilities.Speeds[i] = pimodashv1.Speed(speed)
	}
	for i, c := range spec.Palette {
		capabilities.BorderInks[i] = pimodashv1.Ink(c.Ink)
	}
	return capabilities
}

func buttonToProto(name string) pimodashv1.Button {
	return pimodashv1.Button(pimodashv1.Button_value["BUTTON_"+name])
}
