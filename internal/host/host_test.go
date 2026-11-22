package host

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	pi5CPUInfo = "processor\t: 0\n" +
		"BogoMIPS\t: 108.00\n" +
		"Features\t: fp asimd evtstrm aes pmull sha1 sha2 crc32 atomics fphp asimdhp cpuid asimdrdm lrcpc dcpop asimddp\n" +
		"CPU implementer\t: 0x41\n" +
		"CPU architecture: 8\n" +
		"CPU variant\t: 0x4\n" +
		"CPU part\t: 0xd0b\n" +
		"CPU revision\t: 1\n" +
		"\n" +
		"processor\t: 1\n" +
		"CPU revision\t: 1\n" +
		"\n" +
		"Revision\t: d04170\n" +
		"Serial\t\t: 9F3C1A2B4D5E6F70\n" +
		"Model\t\t: Raspberry Pi 5 Model B Rev 1.0\n"

	bookwormOSRelease = "PRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\n" +
		"NAME=\"Debian GNU/Linux\"\n" +
		"VERSION_ID=\"12\"\n" +
		"ID=debian\n"
)

type fixture map[string]string

func (f fixture) root(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for path, content := range f {
		full := filepath.Join(root, filepath.FromSlash(path))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
	}
	return root
}

func cpuinfo(revision, serial string) string {
	return "processor\t: 0\nCPU revision\t: 4\n\nRevision\t: " + revision + "\nSerial\t\t: " + serial + "\n"
}

func hostname(t *testing.T) string {
	t.Helper()
	name, err := os.Hostname()
	require.NoError(t, err)
	return name
}

func celsius(v float64) *float64 {
	return &v
}

func TestReadRaspberryPiModels(t *testing.T) {
	tests := []struct {
		name    string
		fixture fixture
		want    Info
	}{
		{
			name: "pi 5",
			fixture: fixture{
				modelPath:       "Raspberry Pi 5 Model B Rev 1.0\x00",
				cpuinfoPath:     pi5CPUInfo,
				meminfoPath:     "MemTotal:        8245680 kB\nMemFree:         6917104 kB\nMemAvailable:    7479152 kB\n",
				osReleasePath:   bookwormOSRelease,
				kernelPath:      "6.12.25+rpt-rpi-2712\n",
				temperaturePath: "48312\n",
			},
			want: Info{
				Model:                 "Raspberry Pi 5 Model B Rev 1.0",
				Revision:              "d04170",
				SoC:                   "BCM2712",
				Serial:                "9f3c1a2b4d5e6f70",
				MemoryTotalBytes:      8245680 * 1024,
				OS:                    "Debian GNU/Linux 12 (bookworm)",
				Kernel:                "6.12.25+rpt-rpi-2712",
				CPUTemperatureCelsius: celsius(48.312),
			},
		},
		{
			name: "pi 4",
			fixture: fixture{
				modelPath:       "Raspberry Pi 4 Model B Rev 1.1\x00",
				cpuinfoPath:     cpuinfo("c03111", "10000000abcdef12"),
				meminfoPath:     "MemTotal:        3884388 kB\n",
				osReleasePath:   "ID=raspbian\nPRETTY_NAME='Raspbian GNU/Linux 11 (bullseye)'\n",
				kernelPath:      "6.1.21-v8+\n",
				temperaturePath: "39920\n",
			},
			want: Info{
				Model:                 "Raspberry Pi 4 Model B Rev 1.1",
				Revision:              "c03111",
				SoC:                   "BCM2711",
				Serial:                "10000000abcdef12",
				MemoryTotalBytes:      3884388 * 1024,
				OS:                    "Raspbian GNU/Linux 11 (bullseye)",
				Kernel:                "6.1.21-v8+",
				CPUTemperatureCelsius: celsius(39.92),
			},
		},
		{
			name: "pi zero 2 w",
			fixture: fixture{
				modelPath:       "Raspberry Pi Zero 2 W Rev 1.0\x00",
				cpuinfoPath:     cpuinfo("902120", "00000000a1b2c3d4"),
				meminfoPath:     "MemTotal:         427264 kB\n",
				osReleasePath:   bookwormOSRelease,
				kernelPath:      "6.6.51+rpt-rpi-v8\n",
				temperaturePath: "-1250\n",
			},
			want: Info{
				Model:                 "Raspberry Pi Zero 2 W Rev 1.0",
				Revision:              "902120",
				SoC:                   "BCM2837",
				Serial:                "00000000a1b2c3d4",
				MemoryTotalBytes:      427264 * 1024,
				OS:                    "Debian GNU/Linux 12 (bookworm)",
				Kernel:                "6.6.51+rpt-rpi-v8",
				CPUTemperatureCelsius: celsius(-1.25),
			},
		},
		{
			name: "model b with an old style revision code",
			fixture: fixture{
				modelPath:   "Raspberry Pi Model B Rev 2\x00",
				cpuinfoPath: cpuinfo("000e", "000000001a2b3c4d"),
				meminfoPath: "MemTotal:         443080 kB\n",
			},
			want: Info{
				Model:            "Raspberry Pi Model B Rev 2",
				Revision:         "000e",
				SoC:              "BCM2835",
				Serial:           "000000001a2b3c4d",
				MemoryTotalBytes: 443080 * 1024,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.want.Architecture = runtime.GOARCH
			tt.want.Hostname = hostname(t)

			got, err := NewReader(tt.fixture.root(t)).Read()

			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestReadOutsideARaspberryPiLeavesFieldsEmpty(t *testing.T) {
	got, err := NewReader(t.TempDir()).Read()

	require.NoError(t, err)
	require.Equal(t, Info{Architecture: runtime.GOARCH, Hostname: hostname(t)}, got)
}

func TestReadWithoutRevisionOrPrettyName(t *testing.T) {
	root := fixture{
		cpuinfoPath:   "processor\t: 0\nvendor_id\t: GenuineIntel\nmodel name\t: Some CPU\n",
		osReleasePath: "# PRETTY_NAME=\"ignored\"\nNAME=Alpine\nID=alpine\n",
	}.root(t)

	got, err := NewReader(root).Read()

	require.NoError(t, err)
	require.Empty(t, got.Revision)
	require.Empty(t, got.Serial)
	require.Empty(t, got.SoC)
	require.Empty(t, got.OS)
	require.Nil(t, got.CPUTemperatureCelsius)
}

func TestReadReplacesBytesThatAreNotText(t *testing.T) {
	root := fixture{
		modelPath:  "Raspberry Pi \xff Model\x00",
		kernelPath: "6.12.\xc3-v8\n",
	}.root(t)
	info, err := NewReader(root).Read()
	require.NoError(t, err)
	require.Equal(t, "Raspberry Pi \uFFFD Model", info.Model)
	require.Equal(t, "6.12.\uFFFD-v8", info.Kernel)
}

func TestReadReflectsTemperatureChanges(t *testing.T) {
	root := fixture{temperaturePath: "41000\n"}.root(t)
	reader := NewReader(root)

	first, err := reader.Read()
	require.NoError(t, err)
	require.Equal(t, celsius(41), first.CPUTemperatureCelsius)

	require.NoError(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(temperaturePath)), []byte("55500\n"), 0o644))
	second, err := reader.Read()
	require.NoError(t, err)
	require.Equal(t, celsius(55.5), second.CPUTemperatureCelsius)
	require.Equal(t, celsius(41), first.CPUTemperatureCelsius)
}

func TestReadRejectsMalformedContent(t *testing.T) {
	tests := []struct {
		name    string
		fixture fixture
		message string
	}{
		{"revision is not hex", fixture{cpuinfoPath: cpuinfo("zz04170", "1")}, "revision code"},
		{"revision is wider than 32 bits", fixture{cpuinfoPath: cpuinfo("1c0417000", "1")}, "revision code"},
		{"memory total is not a number", fixture{meminfoPath: "MemTotal:        lots kB\n"}, "MemTotal"},
		{"memory total is negative", fixture{meminfoPath: "MemTotal:        -5 kB\n"}, "MemTotal"},
		{"memory total would overflow", fixture{meminfoPath: "MemTotal:        18446744073709551615 kB\n"}, "MemTotal"},
		{"memory total has another unit", fixture{meminfoPath: "MemTotal:        8245680 MB\n"}, "MemTotal"},
		{"memory total has no unit", fixture{meminfoPath: "MemTotal:        8245680\n"}, "MemTotal"},
		{"memory total line is missing", fixture{meminfoPath: "MemFree:         6917104 kB\n"}, "MemTotal"},
		{"temperature is not a number", fixture{temperaturePath: "hot\n"}, temperaturePath},
		{"temperature is empty", fixture{temperaturePath: ""}, temperaturePath},
		{"pretty name is missing its closing quote", fixture{osReleasePath: "PRETTY_NAME=\"Debian GNU/Linux\n"}, "PRETTY_NAME"},
		{"pretty name ends in an escaped quote", fixture{osReleasePath: "PRETTY_NAME=\"Debian\\\"\n"}, "PRETTY_NAME"},
		{"pretty name has text after its closing quote", fixture{osReleasePath: "PRETTY_NAME=\"Debian\" 12\n"}, "PRETTY_NAME"},
		{"pretty name is a lone single quote", fixture{osReleasePath: "PRETTY_NAME='\n"}, "PRETTY_NAME"},
		{"pretty name has an unbalanced single quote", fixture{osReleasePath: "PRETTY_NAME='Debian' 12'\n"}, "PRETTY_NAME"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewReader(tt.fixture.root(t)).Read()

			require.ErrorContains(t, err, tt.message)
		})
	}
}

func TestReadReportsUnreadableSources(t *testing.T) {
	for _, path := range []string{modelPath, cpuinfoPath, meminfoPath, osReleasePath, kernelPath, temperaturePath} {
		t.Run(path, func(t *testing.T) {
			root := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(root, filepath.FromSlash(path)), 0o755))

			_, err := NewReader(root).Read()

			require.ErrorContains(t, err, "host: read "+path)
		})
	}
}

func TestReadIsSafeForConcurrentUse(t *testing.T) {
	reader := NewReader(fixture{
		modelPath:       "Raspberry Pi 5 Model B Rev 1.0\x00",
		cpuinfoPath:     pi5CPUInfo,
		meminfoPath:     "MemTotal:        8245680 kB\n",
		osReleasePath:   bookwormOSRelease,
		kernelPath:      "6.12.25+rpt-rpi-2712\n",
		temperaturePath: "48312\n",
	}.root(t))

	const readers = 16
	infos := make([]Info, readers)
	errs := make([]error, readers)
	var wg sync.WaitGroup
	for i := range readers {
		wg.Go(func() {
			infos[i], errs[i] = reader.Read()
		})
	}
	wg.Wait()

	for i := range readers {
		require.NoError(t, errs[i])
		require.Equal(t, "BCM2712", infos[i].SoC)
		require.Equal(t, celsius(48.312), infos[i].CPUTemperatureCelsius)
	}
}

func TestProcessor(t *testing.T) {
	tests := []struct {
		name string
		code uint32
		want string
	}{
		{"first old style code", 0x0002, "BCM2835"},
		{"last old style code", 0x0015, "BCM2835"},
		{"old style code with the warranty bit", 0x1000002, "BCM2835"},
		{"old style code with the overvoltage bit", 0x8000000e, "BCM2835"},
		{"zero is not a revision code", 0x0000, ""},
		{"below the old style range", 0x0001, ""},
		{"above the old style range", 0x0016, ""},
		{"a plus", 0x900021, "BCM2835"},
		{"zero w", 0x9000c1, "BCM2835"},
		{"2b", 0xa01041, "BCM2836"},
		{"2b with bcm2837", 0xa22042, "BCM2837"},
		{"3b", 0xa02082, "BCM2837"},
		{"3b plus", 0xa020d3, "BCM2837"},
		{"zero 2 w", 0x902120, "BCM2837"},
		{"4b", 0xd03114, "BCM2711"},
		{"400", 0xc03130, "BCM2711"},
		{"cm4", 0xb03140, "BCM2711"},
		{"5", 0xe04171, "BCM2712"},
		{"cm5", 0xc04180, "BCM2712"},
		{"500", 0xd04190, "BCM2712"},
		{"3b with the warranty bit", 0x2a02082, "BCM2837"},
		{"4b with overvoltage and otp bits", 0xe0c03111, "BCM2711"},
		{"processor value not in the documentation", 0xa05200, ""},
		{"highest processor value", 0xa0f200, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, processor(tt.code))
		})
	}
}

func TestUnquote(t *testing.T) {
	tests := []struct {
		value string
		want  string
	}{
		{``, ``},
		{`debian`, `debian`},
		{`"Debian GNU/Linux 12 (bookworm)"`, `Debian GNU/Linux 12 (bookworm)`},
		{`'Raspbian GNU/Linux 11 (bullseye)'`, `Raspbian GNU/Linux 11 (bullseye)`},
		{`""`, ``},
		{`''`, ``},
		{`"Pi \"OS\" costs \$0 \\ \` + "`" + `tick\` + "`" + `"`, `Pi "OS" costs $0 \ ` + "`tick`"},
		{`"keeps \n and \t"`, `keeps \n and \t`},
		{`'keeps \" and "quotes"'`, `keeps \" and "quotes"`},
		{`"it's"`, `it's`},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			got, err := unquote(tt.value)

			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}
