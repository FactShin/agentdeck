"""What the lights show. render() depends only on the view and the time."""

import math

from agentdeck import ticks
from agentdeck.power import limit_frame

BLACK = (0, 0, 0)
WHITE = (255, 255, 255)

STATES = "-iwasde"

BLINK_MS = 1600  # state s: on for half of this, then off
PULSE_MS = 2400  # the selected key
PULSE_LOW = 0.35
TICK_MS = 4000  # a Codex key goes dark once per TICK_MS
TICK_DARK_MS = 120
NOPE_STEP_MS = 120  # white, dark, white, dark
NOPE_STEPS = 4
GLOW_MS = 8000  # standby
GLOW_ON_MS = 700
GLOW_LEVEL = 0.06


def parse_color(text):
    """Returns (r, g, b) for "ff8c00" or "#ff8c00", or None."""
    if not isinstance(text, str):
        return None
    if text[:1] == "#":
        text = text[1:]
    if len(text) != 6 or not all(c in "0123456789abcdefABCDEF" for c in text):
        return None
    return tuple(int(text[i : i + 2], 16) for i in (0, 2, 4))


def config_colors(names):
    """Turns COLORS in config.py into colors by state letter."""
    colors = {}
    for letter, name in (
        ("i", "idle"),
        ("w", "working"),
        ("a", "waiting"),
        ("d", "done"),
        ("e", "error"),
    ):
        color = parse_color(names[name])
        if color is None:
            raise ValueError('config.py: COLORS "' + name + '" has to look like "#ff8c00"')
        colors[letter] = color
    return colors


class View:
    """Everything the lights show for one connection to the companion."""

    def __init__(self, colors):
        self.states = "------"
        self.makers = "------"  # c for Claude Code, x for Codex
        self.selected = 0  # 1 to 6, 0 for none
        self.colors = colors
        self.nope = None  # (key, when it started), key 0 for all


def scale(color, level):
    return tuple(int(part * level) for part in color)


def _pulse(now):
    wave = (1 + math.cos(2 * math.pi * (now % PULSE_MS) / PULSE_MS)) / 2
    return PULSE_LOW + (1 - PULSE_LOW) * wave


def _nope(nope, key, now):
    """The nope color for this key, or None if it is not blinking."""
    if nope is None or nope[0] not in (0, key):
        return None
    step = ticks.diff(now, nope[1]) // NOPE_STEP_MS
    if not 0 <= step < NOPE_STEPS:
        return None
    return WHITE if step % 2 == 0 else BLACK


def _key(view, index, now):
    blink = _nope(view.nope, index + 1, now)
    if blink is not None:
        return blink
    state = view.states[index]
    color = view.colors.get("a" if state == "s" else state, BLACK)
    if state == "s" and now % BLINK_MS >= BLINK_MS // 2:
        return BLACK
    if view.makers[index] == "x" and now % TICK_MS < TICK_DARK_MS:
        return BLACK
    if view.selected == index + 1:
        return scale(color, _pulse(now))
    return color


def render(view, now):
    """The colors of agent keys 1 to 6."""
    return [_key(view, index, now) for index in range(6)]


def render_standby(glow, now):
    """The colors while the companion is not running."""
    into = now % GLOW_MS
    if not glow or into >= GLOW_ON_MS:
        return [BLACK] * 6
    level = GLOW_LEVEL * math.sin(math.pi * into / GLOW_ON_MS)
    return [scale(WHITE, level)] * 6


class Strip:
    """Sends colors to the LEDs, never above the power plan."""

    REFRESH_MS = 1000  # sent again this often, in case a light missed a change

    def __init__(self, write, led_count, led_order, color_order, plan):
        if sorted(color_order) != ["B", "G", "R"]:
            raise ValueError('config.py: LED_COLOR_ORDER has to be like "GRB"')
        self._write = write
        self._count = led_count
        self._order = tuple(led_order)[:led_count]
        self._parts = tuple("RGB".find(c) for c in color_order)
        self._plan = plan
        self._last = None
        self._sent_at = 0

    def frame(self, colors):
        """The bytes for all LEDs, dimmed to what the plan allows."""
        frame = bytearray(3 * self._count)
        for led, key in enumerate(self._order):
            if 1 <= key <= 6:
                color = colors[key - 1]
                for i, part in enumerate(self._parts):
                    frame[3 * led + i] = int(color[part] * self._plan.brightness)
        return limit_frame(frame, self._plan.light_ma)

    def show(self, colors, now):
        frame = self.frame(colors)
        if frame != self._last or ticks.diff(now, self._sent_at) >= self.REFRESH_MS:
            self._write(frame)
            self._last = frame
            self._sent_at = now
