package host

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"strconv"
	"strings"
)

const (
	modelPath       = "proc/device-tree/model"
	cpuinfoPath     = "proc/cpuinfo"
	meminfoPath     = "proc/meminfo"
	osReleasePath   = "etc/os-release"
	kernelPath      = "proc/sys/kernel/osrelease"
	temperaturePath = "sys/class/thermal/thermal_zone0/temp"

	invalidText = "\uFFFD"
)

type Info struct {
	Model                 string
	Revision              string
	SoC                   string
	Serial                string
	MemoryTotalBytes      uint64
	OS                    string
	Kernel                string
	Architecture          string
	Hostname              string
	CPUTemperatureCelsius *float64
}

type Reader struct {
	fsys fs.FS
}

func NewReader(root string) *Reader {
	return &Reader{fsys: os.DirFS(root)}
}

func (r *Reader) Read() (Info, error) {
	info := Info{Architecture: runtime.GOARCH}

	hostname, err := os.Hostname()
	if err != nil {
		return Info{}, fmt.Errorf("host: hostname: %w", err)
	}
	info.Hostname = strings.ToValidUTF8(hostname, invalidText)

	model, _, err := r.read(modelPath)
	if err != nil {
		return Info{}, err
	}
	info.Model = strings.TrimSpace(strings.Trim(model, "\x00"))

	cpuinfo, _, err := r.read(cpuinfoPath)
	if err != nil {
		return Info{}, err
	}
	info.Revision = strings.ToLower(field(cpuinfo, "Revision", ":"))
	info.Serial = strings.ToLower(field(cpuinfo, "Serial", ":"))
	if info.Revision != "" {
		code, err := strconv.ParseUint(info.Revision, 16, 32)
		if err != nil {
			return Info{}, fmt.Errorf("host: parse revision code %q: %w", info.Revision, err)
		}
		info.SoC = processor(uint32(code))
	}

	meminfo, present, err := r.read(meminfoPath)
	if err != nil {
		return Info{}, err
	}
	if present {
		info.MemoryTotalBytes, err = memoryTotal(meminfo)
		if err != nil {
			return Info{}, err
		}
	}

	osRelease, _, err := r.read(osReleasePath)
	if err != nil {
		return Info{}, err
	}
	info.OS, err = unquote(field(osRelease, "PRETTY_NAME", "="))
	if err != nil {
		return Info{}, fmt.Errorf("host: parse PRETTY_NAME in %s: %w", osReleasePath, err)
	}

	kernel, _, err := r.read(kernelPath)
	if err != nil {
		return Info{}, err
	}
	info.Kernel = strings.TrimSpace(kernel)

	temperature, present, err := r.read(temperaturePath)
	if err != nil {
		return Info{}, err
	}
	if present {
		millidegrees, err := strconv.ParseInt(strings.TrimSpace(temperature), 10, 64)
		if err != nil {
			return Info{}, fmt.Errorf("host: parse %s: %w", temperaturePath, err)
		}
		celsius := float64(millidegrees) / 1000
		info.CPUTemperatureCelsius = &celsius
	}

	return info, nil
}

func (r *Reader) read(path string) (string, bool, error) {
	data, err := fs.ReadFile(r.fsys, path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("host: read %s: %w", path, err)
	}
	return strings.ToValidUTF8(string(data), invalidText), true, nil
}

func field(content, key, separator string) string {
	value := ""
	for line := range strings.Lines(content) {
		name, rest, found := strings.Cut(line, separator)
		if found && strings.TrimSpace(name) == key {
			value = strings.TrimSpace(rest)
		}
	}
	return value
}

func memoryTotal(meminfo string) (uint64, error) {
	parts := strings.Fields(field(meminfo, "MemTotal", ":"))
	if len(parts) != 2 || parts[1] != "kB" {
		return 0, fmt.Errorf("host: parse %s: MemTotal must be a value in kB", meminfoPath)
	}
	kilobytes, err := strconv.ParseUint(parts[0], 10, 54)
	if err != nil {
		return 0, fmt.Errorf("host: parse %s: MemTotal: %w", meminfoPath, err)
	}
	return kilobytes * 1024, nil
}
