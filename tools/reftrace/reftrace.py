import argparse
import enum
import hashlib
import importlib
import json
import pathlib
import struct
import sys
import types
import warnings

import numpy

INLINE_TX_LIMIT = 32
EDGE_POLL_NS = 10_000_000
SLEEP_OVERHEAD_S = 1e-7

PIN_RESET = 27
PIN_BUSY = 17
PIN_DC = 22

SPECTRA_PALETTE = ["black", "white", "yellow", "red", "blue", "green"]
SPECTRA_CODES = [0, 1, 2, 3, 5, 6]
SEVEN_PALETTE = ["black", "white", "green", "blue", "red", "yellow", "orange"]
SEVEN_CODES = [0, 1, 2, 3, 4, 5, 6]

SPEEDS = {"normal": 0x08, "medium": 0x04, "fast": 0x07}

MODELS = {
    "impression-5.7": ("inky_uc8159", (600, 448), SEVEN_PALETTE, SEVEN_CODES, {8: "cs0"}),
    "impression-4.0": ("inky_uc8159", (640, 400), SEVEN_PALETTE, SEVEN_CODES, {8: "cs0"}),
    "impression-7.3": ("inky_ac073tc1a", (800, 480), SEVEN_PALETTE, SEVEN_CODES, {8: "cs0"}),
    "impression-7.3-spectra6": ("inky_e673", (800, 480), SPECTRA_PALETTE, SPECTRA_CODES, {8: "cs0"}),
    "impression-4.0-spectra6": ("inky_e640", (600, 400), SPECTRA_PALETTE, SPECTRA_CODES, {8: "cs0"}),
    "impression-13.3-spectra6": ("inky_el133uf1", (1600, 1200), SPECTRA_PALETTE, SPECTRA_CODES, {26: "cs0", 16: "cs1"}),
}


class Simulation:
    def __init__(self, busy, lines):
        self.stuck = busy["stuck"]
        self.reset_ns = busy["reset_ms"] * 1_000_000
        self.after_ns = {int(command): ms * 1_000_000 for command, ms in busy["after_ms"].items()}
        self.levels = {"reset": True, "dc": False}
        for name in lines:
            self.levels[name] = True
        self.now_ns = 0
        self.sleeps = 0
        self.low_until_ns = 0
        self.events = []

    def hold_busy(self, duration_ns):
        self.low_until_ns = max(self.low_until_ns, self.now_ns + duration_ns)

    def busy_high(self):
        if self.stuck:
            return False
        return self.now_ns >= self.low_until_ns

    def set(self, name, high):
        if self.levels[name] == high:
            return
        self.levels[name] = high
        self.events.append(("set", name, high))
        if name == "reset" and high:
            self.hold_busy(self.reset_ns)

    def tx(self, data):
        data = bytes(data)
        if not self.levels["dc"]:
            for command in data:
                if command in self.after_ns:
                    self.hold_busy(self.after_ns[command])
        if self.events and self.events[-1][0] == "tx":
            self.events[-1] = ("tx", self.events[-1][1] + data)
        else:
            self.events.append(("tx", data))

    def sleep_ns(self, duration_ns):
        self.now_ns += duration_ns
        self.sleeps += 1
        if self.events and self.events[-1][0] == "sleep":
            self.events[-1] = ("sleep", self.events[-1][1] + duration_ns)
        else:
            self.events.append(("sleep", duration_ns))

    def sleep(self, seconds):
        self.sleep_ns(round(seconds * 1_000_000_000))

    def monotonic(self):
        return self.now_ns / 1_000_000_000 + self.sleeps * SLEEP_OVERHEAD_S

    def wait_for_edge(self, timeout):
        timeout_ns = round(timeout * 1_000_000_000)
        waited_ns = 0
        while waited_ns < timeout_ns:
            self.sleep_ns(EDGE_POLL_NS)
            waited_ns += EDGE_POLL_NS
            if self.busy_high():
                return True
        return None

    def trace(self):
        out = []
        for event in self.events:
            if event[0] == "set":
                out.append(f"set {event[1]} {int(event[2])}")
            elif event[0] == "sleep":
                out.append(f"sleep {event[1]}")
            elif len(event[1]) <= INLINE_TX_LIMIT:
                out.append(f"tx {event[1].hex()}")
            else:
                out.append(f"tx {len(event[1])} sha256:{hashlib.sha256(event[1]).hexdigest()}")
        return "\n".join(out) + "\n"


def pattern(width, height, inks):
    xs = numpy.arange(width, dtype=numpy.int64)[numpy.newaxis, :]
    ys = numpy.arange(height, dtype=numpy.int64)[:, numpy.newaxis]
    return (3 * xs + 5 * ys + (xs >> 4) * (ys >> 4)) % inks


def frame(scenario):
    _, (width, height), palette, codes, _ = MODELS[scenario["model"]]
    remap = numpy.array(codes, dtype=numpy.uint8)
    return remap[pattern(width, height, len(palette))]


def border(scenario):
    _, _, palette, codes, _ = MODELS[scenario["model"]]
    return codes[palette.index(scenario["border"])]


def pack(pixels):
    flat = pixels.flatten()
    return (((flat[::2] << 4) & 0xF0) | (flat[1::2] & 0x0F)).astype("uint8").tolist()


def be16(value):
    return [(value >> 8) & 0xFF, value & 0xFF]


def region_bounds(shape, area, transform):
    mask = numpy.zeros(shape, dtype=bool)
    mask[area["y"]:area["y"] + area["h"], area["x"]:area["x"] + area["w"]] = True
    mask = transform(mask)
    rows = numpy.flatnonzero(mask.any(axis=1))
    cols = numpy.flatnonzero(mask.any(axis=0))
    return int(rows[0]), int(rows[-1]), int(cols[0]), int(cols[-1])


class SevenColourModel:
    def __init__(self, simulation):
        self.sim = simulation

    def write(self, dc, values):
        self.sim.set("cs0", False)
        self.sim.set("dc", dc)
        self.sim.tx(values)
        self.sim.set("cs0", True)

    def command(self, command, data=None):
        self.write(False, [command])
        if data is not None:
            self.write(True, data)

    def busy_wait(self, timeout):
        if self.sim.busy_high():
            self.sim.sleep(timeout)
            return
        self.sim.wait_for_edge(timeout)


class UC8159Model(SevenColourModel):
    def show(self, scenario):
        _, (width, height), _, _, _ = MODELS[scenario["model"]]
        resolution_setting = {(600, 448): 0b11, (640, 400): 0b10}[(width, height)]
        self.sim.set("reset", False)
        self.sim.sleep(0.1)
        self.sim.set("reset", True)
        self.sim.sleep(0.1)
        self.busy_wait(1.0)
        self.command(0x61, struct.pack(">HH", width, height))
        self.command(0x00, [(resolution_setting << 6) | 0b101111, 0x08])
        self.command(0x01, [(0x06 << 3) | (0x01 << 2) | (0x01 << 1) | 0x01, 0x00, 0x23, 0x23])
        self.command(0x30, [0x3C])
        self.command(0x41, [0x00])
        self.command(0x50, [(border(scenario) << 5) | 0x17])
        self.command(0x60, [0x22])
        self.command(0x65, [0x00])
        self.command(0xE3, [0xAA])
        self.command(0x03, [0x00])
        self.command(0x10, pack(frame(scenario)))
        self.command(0x04)
        self.busy_wait(0.2)
        self.command(0x12)
        self.busy_wait(32.0)
        self.command(0x02)
        self.busy_wait(0.2)


class AC073TC1AModel(SevenColourModel):
    def show(self, scenario):
        self.sim.set("reset", False)
        self.sim.sleep(0.1)
        self.sim.set("reset", True)
        self.sim.sleep(0.1)
        self.sim.set("reset", False)
        self.sim.sleep(0.1)
        self.sim.set("reset", True)
        self.busy_wait(1.0)
        self.command(0xAA, [0x49, 0x55, 0x20, 0x08, 0x09, 0x18])
        self.command(0x01, [0x3F, 0x00, 0x32, 0x2A, 0x0E, 0x2A])
        self.command(0x00, [0x5F, 0x69])
        self.command(0x03, [0x00, 0x54, 0x00, 0x44])
        self.command(0x05, [0x40, 0x1F, 0x1F, 0x2C])
        self.command(0x06, [0x6F, 0x1F, 0x16, 0x25])
        self.command(0x08, [0x6F, 0x1F, 0x1F, 0x22])
        self.command(0x13, [0x00, 0x04])
        self.command(0x30, [0x02])
        self.command(0x41, [0x00])
        self.command(0x50, [(border(scenario) << 5) | 0x17])
        self.command(0x60, [0x02, 0x00])
        self.command(0x61, [0x03, 0x20, 0x01, 0xE0])
        self.command(0x82, [0x1E])
        self.command(0x84, [0x00])
        self.command(0x86, [0x00])
        self.command(0xE3, [0x2F])
        self.command(0xE0, [0x00])
        self.command(0xE6, [0x00])
        buf = pack(frame(scenario))
        for i in range(len(buf)):
            if buf[i] & 0xF == 7:
                buf[i] = (buf[i] & 0xF0) + 1
            if buf[i] & 0xF0 == 0x70:
                buf[i] = (buf[i] & 0xF) + 0x10
        self.command(0x10, buf)
        self.command(0x04)
        self.busy_wait(0.4)
        self.command(0x12, [0x00])
        self.busy_wait(45.0)
        self.command(0x02, [0x00])
        self.busy_wait(0.4)


class SpectraModel:
    tres = None
    second_btst2 = None
    drf_partial = None
    psr_after_power_off = None

    def __init__(self, simulation):
        self.sim = simulation

    def transform(self, buf):
        raise NotImplementedError

    def command(self, command, data=None):
        self.sim.set("cs0", False)
        self.sim.set("dc", False)
        self.sim.tx([command])
        if data is not None:
            self.sim.set("dc", True)
            self.sim.tx(data)
        self.sim.set("cs0", True)
        self.sim.set("dc", False)

    def busy_wait(self, timeout):
        if self.sim.busy_high():
            self.sim.sleep(timeout)
            return
        started = self.sim.monotonic()
        while not self.sim.busy_high():
            self.sim.sleep(0.1)
            if self.sim.monotonic() - started > timeout:
                return

    def setup(self, scenario):
        self.sim.set("reset", False)
        self.sim.sleep(0.03)
        self.sim.set("reset", True)
        self.sim.sleep(0.03)
        self.busy_wait(0.3)
        self.command(0xAA, [0x49, 0x55, 0x20, 0x08, 0x09, 0x18])
        self.command(0x01, [0x3F])
        self.command(0x00, [0x5F, 0x69])
        self.command(0x05, [0x40, 0x1F, 0x1F, 0x2C])
        self.command(0x08, [0x6F, 0x1F, 0x1F, 0x22])
        self.command(0x06, [0x6F, 0x1F, 0x17, 0x17])
        self.command(0x03, [0x00, 0x54, 0x00, 0x44])
        self.command(0x60, [0x02, 0x00])
        self.command(0x30, [SPEEDS[scenario["speed"]]])
        self.command(0x50, [(border(scenario) << 5) | 0x1F])
        self.command(0x61, self.tres)
        self.command(0xE3, [0x2F])
        self.command(0x82, [0x01])

    def update(self, scenario, buf, window=None):
        self.setup(scenario)
        if window is not None:
            self.command(0x50, [0xFF])
            self.command(0x83, window)
        self.command(0x10, buf)
        self.command(0x04)
        self.busy_wait(0.3)
        self.command(0x06, self.second_btst2)
        self.command(0x12, [0x00 if window is None else self.drf_partial])
        self.busy_wait(40.0)
        self.command(0x02, [0x00])
        self.busy_wait(0.3)
        if self.psr_after_power_off is not None:
            self.command(0x00, self.psr_after_power_off)
            self.busy_wait(0.3)
        if window is not None:
            self.command(0x83, [0x00] * 8 + [0x00])

    def show(self, scenario):
        buf = frame(scenario)
        panel = self.transform(buf)
        if scenario["region"] is None:
            self.update(scenario, pack(panel))
            return
        r0, r1, c0, c1 = region_bounds(buf.shape, scenario["region"], self.transform)
        c0, c1 = c0 & ~3, c1 | 3
        data = pack(panel[r0:r1 + 1, c0:c1 + 1])
        self.update(scenario, data, be16(c0) + be16(c1) + be16(r0) + be16(r1) + [0x01])


class E673Model(SpectraModel):
    tres = [0x03, 0x20, 0x01, 0xE0]
    second_btst2 = [0x6F, 0x1F, 0x17, 0x49]
    drf_partial = 0x01
    psr_after_power_off = [0x4F, 0x6E]

    def transform(self, buf):
        return buf


class E640Model(SpectraModel):
    tres = [0x01, 0x90, 0x02, 0x58]
    second_btst2 = [0x6F, 0x1F, 0x17, 0x47]
    drf_partial = 0x00
    psr_after_power_off = None

    def transform(self, buf):
        return numpy.rot90(buf, -1)


class EL133UF1Model:
    CS0 = 0b01
    CS1 = 0b10
    BOTH = 0b11

    def __init__(self, simulation):
        self.sim = simulation

    def transform(self, buf):
        return numpy.rot90(buf, -1)

    def command(self, command, select, data=None):
        if select & self.CS0:
            self.sim.set("cs0", False)
        if select & self.CS1:
            self.sim.set("cs1", False)
        self.sim.set("dc", False)
        self.sim.tx([command])
        if data is not None:
            self.sim.set("dc", True)
            self.sim.tx(data)
        self.sim.set("cs0", True)
        self.sim.set("cs1", True)
        self.sim.set("dc", False)

    def busy_wait(self, timeout):
        started = self.sim.monotonic()
        while not self.sim.busy_high():
            if self.sim.monotonic() - started > timeout:
                return
            self.sim.sleep(0.01)

    def refresh_wait(self, timeout):
        started = self.sim.monotonic()
        while self.sim.busy_high():
            if self.sim.monotonic() - started > timeout:
                return
            self.sim.sleep(0.01)
        while not self.sim.busy_high():
            if self.sim.monotonic() - started > timeout:
                return
            self.sim.sleep(0.1)

    def setup(self, scenario):
        self.sim.set("reset", False)
        self.sim.sleep(0.03)
        self.sim.set("reset", True)
        self.sim.sleep(0.3)
        self.busy_wait(1.0)
        self.command(0x74, self.CS0, [0x00, 0x0C, 0x0C, 0xD9, 0xDD, 0xDD, 0x15, 0x15, 0x55])
        self.command(0xF0, self.BOTH, [0x49, 0x55, 0x13, 0x5D, 0x05, 0x10])
        self.command(0x00, self.BOTH, [0xDF, 0x6B])
        self.command(0xA5, self.CS0, [0x44, 0x54, 0x00])
        self.command(0x30, self.BOTH, [SPEEDS[scenario["speed"]]])
        self.command(0x50, self.BOTH, [(border(scenario) << 5) | 0x17])
        self.command(0x60, self.BOTH, [0x03, 0x03])
        self.command(0x03, self.CS0, [0x00, 0xC0, 0x03, 0xA8])
        self.command(0x03, self.CS1, [0x00, 0xC0, 0x03, 0x9A])
        self.command(0x86, self.BOTH, [0x10])
        self.command(0xE3, self.BOTH, [0x22])
        self.command(0xE0, self.BOTH, [0x01])
        self.command(0x61, self.BOTH, [0x04, 0xB0, 0x03, 0x20])
        self.command(0xA4, self.CS0, [0x03, 0x00, 0x01, 0x03, 0x00, 0x03, 0x00, 0x00, 0x00])
        self.command(0x01, self.CS0, [0x0F, 0x00, 0x28, 0x2C, 0x28, 0x38])
        self.command(0xB6, self.CS0, [0x07])
        self.command(0x06, self.CS0, [0xE0, 0x20])
        self.command(0xB7, self.CS0, [0x01])
        self.command(0x05, self.CS0, [0xE0, 0x20])
        self.command(0xB0, self.CS0, [0x01])
        self.command(0xB1, self.CS0, [0x02])

    def update(self, scenario, buf_a, buf_b, window_a=None, window_b=None):
        partial = window_a is not None
        self.setup(scenario)
        if partial:
            self.command(0x83, self.CS0, window_a)
            self.command(0x83, self.CS1, window_b)
        self.command(0x10, self.CS0, buf_a)
        self.command(0x10, self.CS1, buf_b)
        self.command(0x04, self.BOTH)
        self.busy_wait(1.0)
        if partial:
            self.sim.sleep(0.03)
        self.command(0x12, self.BOTH, [0x01 if partial else 0x00])
        self.refresh_wait(65.0)
        self.command(0x02, self.BOTH, [0x00])
        self.busy_wait(1.0)
        if partial:
            self.sim.sleep(0.3)
            self.command(0x83, self.BOTH, [0x00] * 8 + [0x00])

    def show(self, scenario):
        buf = frame(scenario)
        panel = self.transform(buf)
        if scenario["region"] is None:
            self.update(scenario, pack(panel[:, :600]), pack(panel[:, 600:]))
            return
        r0, r1, c0, c1 = region_bounds(buf.shape, scenario["region"], self.transform)
        r0, r1 = r0 & ~1, r1 | 1
        buffers, windows = [], []
        for half, base in ((panel[:, :600], 0), (panel[:, 600:], 600)):
            jst, jen = max(c0, base) - base, min(c1, base + 599) - base
            if jst <= jen:
                vrst, vred = r0 // 2, r1 // 2
                jst, jen = jst & ~3, jen | 3
                if jen - jst + 1 < 16:
                    jen = min(jst + 15, 599)
                    jst = jen - 15
            else:
                vrst, vred, jst, jen = 0, 0, 0, 15
            windows.append(be16(2 * jst) + be16(2 * jen + 1) + be16(vrst) + be16(vred) + [0x01])
            buffers.append(pack(half[2 * vrst:2 * vred + 2, jst:jen + 1]))
        self.update(scenario, *buffers, *windows)


MODEL_CLASSES = {
    "inky_uc8159": UC8159Model,
    "inky_ac073tc1a": AC073TC1AModel,
    "inky_e673": E673Model,
    "inky_e640": E640Model,
    "inky_el133uf1": EL133UF1Model,
}


def run_model(scenario):
    module_name, _, _, _, lines = MODELS[scenario["model"]]
    simulation = Simulation(scenario["busy"], lines.values())
    MODEL_CLASSES[module_name](simulation).show(scenario)
    return simulation.trace()


class Value(enum.Enum):
    INACTIVE = 0
    ACTIVE = 1


class Direction(enum.Enum):
    INPUT = 0
    OUTPUT = 1


class Bias(enum.Enum):
    DISABLED = 0
    PULL_UP = 1
    PULL_DOWN = 2


class Edge(enum.Enum):
    NONE = 0
    RISING = 1
    FALLING = 2
    BOTH = 3


class LineSettings:
    def __init__(self, **settings):
        self.settings = settings


class Upstream:
    simulation = None
    lines = None


class UpstreamClock:
    def sleep(self, seconds):
        Upstream.simulation.sleep(seconds)

    def monotonic(self):
        return Upstream.simulation.monotonic()


class UpstreamLines:
    def name(self, pin):
        if pin == PIN_RESET:
            return "reset"
        if pin == PIN_DC:
            return "dc"
        return Upstream.lines[pin]

    def set_value(self, pin, value):
        Upstream.simulation.set(self.name(pin), value == Value.ACTIVE)

    def get_value(self, pin):
        if pin != PIN_BUSY:
            raise AssertionError(f"unexpected read of pin {pin}")
        return Value.ACTIVE if Upstream.simulation.busy_high() else Value.INACTIVE


class UpstreamChip:
    def line_offset_from_id(self, pin):
        return pin

    def request_lines(self, consumer, config):
        return UpstreamLines()


class UpstreamSpiDev:
    def open(self, bus, device):
        if (bus, device) != (0, 0):
            raise AssertionError(f"unexpected spidev{bus}.{device}")

    def xfer(self, data):
        Upstream.simulation.tx(data)

    def xfer3(self, data):
        Upstream.simulation.tx(data)

    def writebytes(self, data):
        Upstream.simulation.tx(data)


class NoEEPROM:
    def write_i2c_block_data(self, address, register, data):
        raise OSError("no eeprom")


def install_upstream(inky_dir):
    gpiod = types.ModuleType("gpiod")
    gpiod.LineSettings = LineSettings
    gpiod_line = types.ModuleType("gpiod.line")
    gpiod_line.Value = Value
    gpiod_line.Direction = Direction
    gpiod_line.Bias = Bias
    gpiod_line.Edge = Edge
    gpiod.line = gpiod_line

    gpiodevice = types.ModuleType("gpiodevice")
    gpiodevice.friendly_errors = False
    gpiodevice.check_pins_available = lambda chip, pins: True
    gpiodevice.wait_for_edge = lambda lines, pin, timeout: Upstream.simulation.wait_for_edge(timeout)
    gpiodevice.find_chip_by_platform = UpstreamChip

    spidev = types.ModuleType("spidev")
    spidev.SpiDev = UpstreamSpiDev

    pil = types.ModuleType("PIL")
    pil_image = types.ModuleType("PIL.Image")
    pil.Image = pil_image

    package = types.ModuleType("inky")
    package.__path__ = [str(inky_dir)]

    sys.modules.update({
        "gpiod": gpiod,
        "gpiod.line": gpiod_line,
        "gpiodevice": gpiodevice,
        "spidev": spidev,
        "PIL": pil,
        "PIL.Image": pil_image,
        "inky": package,
    })


def run_upstream(scenario):
    module_name, resolution, _, _, lines = MODELS[scenario["model"]]
    module = importlib.import_module(f"inky.{module_name}")
    Upstream.simulation = Simulation(scenario["busy"], lines.values())
    Upstream.lines = lines
    module.time = UpstreamClock()

    arguments = {"resolution": resolution, "i2c_bus": NoEEPROM()}
    if scenario["speed"] != "normal":
        arguments["speed"] = SPEEDS[scenario["speed"]]
    display = module.Inky(**arguments)
    display.buf = frame(scenario)
    display.set_border(border(scenario))
    if scenario["region"] is not None:
        area = scenario["region"]
        display.set_region(area["x"], area["y"], area["w"], area["h"])
    display.show()
    return Upstream.simulation.trace()


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--scenarios", required=True, type=pathlib.Path)
    parser.add_argument("--traces", required=True, type=pathlib.Path)
    parser.add_argument("--upstream", type=pathlib.Path)
    parser.add_argument("--write", action="store_true")
    args = parser.parse_args()

    run = run_model
    if args.upstream is not None:
        warnings.simplefilter("ignore")
        install_upstream(args.upstream)
        run = run_upstream

    scenarios = json.loads(args.scenarios.read_text())
    if args.write:
        args.traces.mkdir(parents=True, exist_ok=True)
        for stale in args.traces.glob("*.trace"):
            stale.unlink()
        for scenario in scenarios:
            (args.traces / f"{scenario['name']}.trace").write_text(run(scenario))
        print(f"wrote {len(scenarios)} traces")
        return

    mismatches = [s["name"] for s in scenarios if (args.traces / f"{s['name']}.trace").read_text() != run(s)]
    if mismatches:
        print("traces differ: " + ", ".join(mismatches))
        sys.exit(1)
    print(f"{len(scenarios)} traces match")


main()
