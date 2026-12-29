"""Stand-ins for the CircuitPython modules, so the firmware runs on a computer.

World is the pretend hardware. install(world) makes the firmware use it. The
stand-ins copy only the behaviour the firmware depends on, as documented for
CircuitPython 11.0.1. They prove nothing about a real board.
"""

import functools
import sys
import time
import types
from importlib.machinery import SourceFileLoader
from pathlib import Path

FIRMWARE = Path(__file__).resolve().parent.parent
# Every test loads the firmware afresh, so its compiled code is kept in memory. Not
# on disk, because the firmware folder is copied to the pad.
SourceFileLoader.get_code = functools.lru_cache(maxsize=None)(SourceFileLoader.get_code)
sys.dont_write_bytecode = True
PORT_BUFFER = 256
TICKS_PERIOD = 1 << 29

KEY_PINS = {
    "a1": "GP2", "a2": "GP3", "a3": "GP4", "a4": "GP5", "a5": "GP6", "a6": "GP7",
    "c1": "GP8", "c2": "GP9", "c3": "GP10", "c4": "GP11", "c5": "GP12", "c6": "GP13",
    "kp": "GP16", "jp": "GP17",
}  # fmt: skip


class World:
    """The pretend board, computer and clock."""

    def __init__(self, start_ms=1000):
        self.ms = start_ms
        self.low_pins = set()  # pins connected to GND
        self.scanners = []
        self.knob = 0
        self.stick = {"GP26": 32768, "GP27": 32768}
        self.frames = []  # everything sent to the lights
        self.port = Port()
        self.console = Port()
        self.usb_connected = True
        self.reports = []  # HID reports the computer received
        self.hid_error = False
        self.hid_wait_ms = 0  # how long the computer lets a report wait
        self.fed = 0
        self.watchdog_mode = None
        self.boot_calls = []
        self.broken_boot_steps = set()
        self.pwm = {}
        self.drawn = []  # the text on the screen after each refresh
        self.labels_changed = 0
        self.draw_ms = 0
        self.screen_error = False
        self.during_draw = None

    def ticks_ms(self):
        return int(self.ms) % TICKS_PERIOD

    def press(self, control):
        self._set_key(control, True)

    def release(self, control):
        self._set_key(control, False)

    def _set_key(self, control, down):
        pin = KEY_PINS[control]
        if (pin in self.low_pins) == down:
            return
        if down:
            self.low_pins.add(pin)
        else:
            self.low_pins.discard(pin)
        for keys in self.scanners:
            keys.scan(pin, down)

    def held_codes(self):
        """The USB codes the computer sees as pressed right now."""
        return codes_in(self.reports[-1]) if self.reports else []

    def typed(self):
        """Every newly pressed combination, in order."""
        result, before = [], []
        for report in self.reports:
            codes = codes_in(report)
            if any(code not in before for code in codes):
                result.append(codes)
            before = codes
        return result


def codes_in(report):
    modifiers = [0xE0 + bit for bit in range(8) if report[0] & (1 << bit)]
    return modifiers + [code for code in report[2:] if code]


class Port:
    """usb_cdc.data. incoming is what the computer sent, written what it got."""

    def __init__(self):
        self.connected = True
        self.timeout = None
        self.write_timeout = None
        self.incoming = b""
        self.written = b""
        self.stuck = b""  # sent while the computer was not reading
        self.reading = True
        self.room = PORT_BUFFER

    @property
    def in_waiting(self):
        return min(len(self.incoming), PORT_BUFFER)

    @property
    def out_waiting(self):
        return len(self.stuck)

    def read(self, size):
        if self.timeout != 0:
            raise AssertionError("a read could wait forever")
        data, self.incoming = self.incoming[:size], self.incoming[size:]
        return data

    def write(self, data):
        if self.write_timeout != 0:
            raise AssertionError("a write could wait forever")
        if not self.connected:
            raise AssertionError("wrote to a closed port")
        if self.reading:
            taken = data[: self.room]
            self.written += taken
        else:
            taken = data[: PORT_BUFFER - len(self.stuck)]
            self.stuck += taken
        return len(taken)

    def resume(self):
        """The computer reads again."""
        self.reading = True
        self.written += self.stuck
        self.stuck = b""

    def reset_input_buffer(self):
        self.incoming = b""

    def reset_output_buffer(self):
        self.stuck = b""


class Pin:
    def __init__(self, name):
        self.name = name


class KeyEvent:
    def __init__(self, key_number, pressed, timestamp):
        self.key_number = key_number
        self.pressed = pressed
        self.released = not pressed
        self.timestamp = timestamp


class EventQueue:
    def __init__(self, max_events):
        self._events = []
        self._max = max_events
        self.overflowed = False

    def record(self, event):
        if len(self._events) >= self._max:
            self.overflowed = True  # the new event is the one that is lost
        else:
            self._events.append(event)

    def get(self):
        return self._events.pop(0) if self._events else None

    def clear(self):
        self._events = []
        self.overflowed = False


def _modules(world):
    """The stand-in modules by name."""
    made = {}

    def module(name, **contents):
        made[name] = types.ModuleType(name)
        for key, value in contents.items():
            setattr(made[name], key, value)

    pins = {"GP%d" % n: Pin("GP%d" % n) for n in range(29)}
    module("board", **pins)

    class DigitalInOut:
        def __init__(self, pin):
            self._pin = pin

        def switch_to_input(self, pull=None):
            assert pull is Pull.UP, "keys need the pull-up"

        def switch_to_output(self, value=False):
            pass

        @property
        def value(self):
            return self._pin.name not in world.low_pins

        def deinit(self):
            pass

    class Pull:
        UP = object()

    module("digitalio", DigitalInOut=DigitalInOut, Pull=Pull)
    module("neopixel_write", neopixel_write=lambda pin, frame: world.frames.append(bytes(frame)))

    class Keys:
        def __init__(self, pins, *, value_when_pressed, pull=True, max_events=64):
            assert value_when_pressed is False and pull is True
            self._names = [pin.name for pin in pins]
            self.events = EventQueue(max_events)
            world.scanners.append(self)

        def scan(self, pin, down):
            # A key held since before Keys was made gives only a release.
            if pin in self._names:
                number = self._names.index(pin)
                self.events.record(KeyEvent(number, down, world.ticks_ms()))

    module("keypad", Keys=Keys)

    class IncrementalEncoder:
        def __init__(self, pin_a, pin_b, divisor=4):
            if abs(int(pin_a.name[2:]) - int(pin_b.name[2:])) != 1:
                raise RuntimeError("Pins must be sequential GPIO pins")
            assert divisor in (1, 2, 4)

        @property
        def position(self):
            return world.knob

    module("rotaryio", IncrementalEncoder=IncrementalEncoder)

    class AnalogIn:
        def __init__(self, pin):
            self._name = pin.name

        @property
        def value(self):
            return world.stick[self._name]

    module("analogio", AnalogIn=AnalogIn)

    def boot_step(name):
        def step(*args, **kwargs):
            if name in world.broken_boot_steps:
                raise RuntimeError(name + " is broken")
            world.boot_calls.append((name, args, kwargs))

        return step

    module(
        "usb_cdc",
        data=world.port,
        console=world.console,
        enable=boot_step("enable"),
        set_names=boot_step("set_names"),
    )
    module("usb_midi", disable=boot_step("disable_midi"))
    module("storage", disable_usb_drive=boot_step("disable_usb_drive"))

    class Runtime:
        @property
        def usb_connected(self):
            return world.usb_connected

    module(
        "supervisor",
        ticks_ms=world.ticks_ms,
        runtime=Runtime(),
        set_usb_identification=boot_step("set_usb_identification"),
    )

    class Watchdog:
        timeout = None

        def feed(self):
            world.fed += 1

        @property
        def mode(self):
            return world.watchdog_mode

        @mode.setter
        def mode(self, mode):
            assert mode is None or self.timeout <= 8, "the chip allows 8 seconds"
            world.watchdog_mode = mode

    module("microcontroller", watchdog=Watchdog())
    module("watchdog", WatchDogMode=types.SimpleNamespace(RESET="reset"))

    class KeyboardDevice:
        def send_report(self, report):
            world.ms += world.hid_wait_ms
            if world.hid_error:
                raise OSError("USB busy")
            if world.hid_wait_ms < 2000:  # else the computer slept, and it is lost
                world.reports.append(bytes(report))

    module("usb_hid", devices=(KeyboardDevice(),))
    _keyboard_module(world, module)
    _screen_modules(world, module)
    return made


def _keyboard_module(world, module):
    class Keyboard:
        """Like adafruit_hid 6.1.10: the report changes even if sending fails."""

        def __init__(self, devices, timeout=None):
            assert world.usb_connected or timeout, "this would wait forever"
            if not world.usb_connected:
                raise OSError("Failed to initialize HID device. Is USB connected?")
            self._device = devices[0]
            self._codes = []

        def press(self, *codes):
            self._codes += [code for code in codes if code not in self._codes]
            self._send()

        def release(self, *codes):
            self._codes = [code for code in self._codes if code not in codes]
            self._send()

        def release_all(self):
            self._codes = []
            self._send()

        def _send(self):
            modifiers = sum(1 << (code - 0xE0) for code in self._codes if code >= 0xE0)
            keys = [code for code in self._codes if code < 0xE0][-6:]
            self._device.send_report(bytes([modifiers, 0] + keys + [0] * (6 - len(keys))))

    module("adafruit_hid")
    module("adafruit_hid.keyboard", Keyboard=Keyboard)


def _screen_modules(world, module):
    class Group(list):
        pass

    class Palette:
        def __init__(self, size):
            self.colors = [None] * size

        def __setitem__(self, index, color):
            self.colors[index] = color

    class Label:
        def __init__(self, font, *, text, scale, color, x, y):
            self.scale, self.color, self.x, self.y = scale, color, x, y
            self.text = text

        def __setattr__(self, name, value):
            if name == "text" and value != getattr(self, "text", None):
                world.labels_changed += 1
            object.__setattr__(self, name, value)

    class ST7789:
        root_group = None

        def __init__(self, bus, *, width, height, rotation, auto_refresh):
            assert auto_refresh is False
            if world.screen_error:
                raise RuntimeError("no display")

        def refresh(self):
            if world.during_draw:
                world.during_draw()
            if world.screen_error:
                raise RuntimeError("the display is gone")
            world.ms += world.draw_ms
            # A copy, because the firmware changes its labels later.
            world.drawn.append([types.SimpleNamespace(**vars(part)) for part in self.root_group])
            return True

    class PWMOut:
        def __init__(self, pin, *, frequency, duty_cycle):
            self._name = pin.name
            self.duty_cycle = duty_cycle

        def __setattr__(self, name, value):
            object.__setattr__(self, name, value)
            if name == "duty_cycle":
                world.pwm[self._name] = value

    def nothing(*args, **kwargs):
        return types.SimpleNamespace(args=args, **kwargs)

    module("busio", SPI=nothing)
    module("fourwire", FourWire=nothing)
    module("pwmio", PWMOut=PWMOut)
    module("displayio", Group=Group, Palette=Palette, Bitmap=nothing, TileGrid=nothing)
    module("terminalio", FONT=types.SimpleNamespace(get_bounding_box=lambda: (6, 12)))
    module("adafruit_st7789", ST7789=ST7789)
    module("adafruit_display_text", label=types.SimpleNamespace(Label=Label))


def install(world):
    """Loads a fresh copy of the firmware against this world."""
    for name in list(sys.modules):
        if name == "config" or name.split(".")[0] == "agentdeck":
            del sys.modules[name]
    if str(FIRMWARE) not in sys.path:
        sys.path.insert(0, str(FIRMWARE))
    sys.modules.update(_modules(world))


class RealTime(World):
    """A world whose clock is the real one, plus time spent waiting on USB."""

    def __init__(self):
        super().__init__(start_ms=0)

    def ticks_ms(self):
        return int(time.monotonic() * 1000 + self.ms) % TICKS_PERIOD
