"""The optional ST7789 screen. Only imported when SCREEN is on."""

import gc

import busio
import displayio
import fourwire
import pwmio
import terminalio
from adafruit_display_text import label
from adafruit_st7789 import ST7789

from agentdeck import layout

_NARROW = 240
_LONG = 320
_WHITE = 0xFFFFFF
_BLACK = 0x000000


class Screen:
    """Draws the companion's text. The backlight is on only while there is some."""

    def __init__(self, config, backlight):
        # Made here and not by the display library, which falls back to full
        # brightness if it cannot dim. That would break the power budget.
        self._light = pwmio.PWMOut(config.SCREEN_BACKLIGHT, frequency=20000, duty_cycle=0)
        self._duty = int(65535 * backlight)

        sideways = config.SCREEN_ROTATION in (90, 270)
        self._width = _LONG if sideways else _NARROW
        self._height = _NARROW if sideways else _LONG
        spi = busio.SPI(clock=config.SCREEN_CLOCK, MOSI=config.SCREEN_DATA)
        bus = fourwire.FourWire(
            spi,
            command=config.SCREEN_COMMAND,
            chip_select=config.SCREEN_SELECT,
            reset=config.SCREEN_RESET,
        )
        self._display = ST7789(
            bus,
            width=self._width,
            height=self._height,
            rotation=config.SCREEN_ROTATION,
            auto_refresh=False,  # so it is known when a drawing is finished
        )
        self._labels = []
        self._style = None  # the size and header the labels were made for

    def draw(self, lines, header_color=None):
        """Draws the lines and waits until the screen has them.

        header_color puts a bar in that color behind the first line. Returns
        True if every line is visible in full.
        """
        box = terminalio.FONT.get_bounding_box()
        page = layout.fit(lines, self._width, self._height, box[0], box[1])
        header_rows = page.header_rows if header_color is not None else 0
        style = (page.scale, header_rows, header_color)
        if style != self._style:
            self._start_page(style, box[1] * page.scale)
        # Only rows that changed are sent, because the companion counts down the
        # last minute of a request and a whole screen is slow.
        for i, row in enumerate(self._labels):
            row.text = page.rows[i] if i < len(page.rows) else ""
        drawn = self._display.refresh()
        self._light.duty_cycle = self._duty
        return drawn and page.complete

    def off(self):
        self._light.duty_cycle = 0

    def _start_page(self, style, row_height):
        """Makes one empty label for every row that fits."""
        scale, header_rows, header_color = style
        self._style = None
        self._labels = []
        self._display.root_group = None
        gc.collect()
        root = displayio.Group()
        if header_rows:
            root.append(self._bar(header_rows * row_height, header_color))
        for i in range(self._height // row_height):
            row = label.Label(
                terminalio.FONT,
                text="",
                scale=scale,
                color=_BLACK if i < header_rows else _WHITE,
                x=0,
                y=i * row_height + row_height // 2,
            )
            self._labels.append(row)
            root.append(row)
        self._display.root_group = root
        self._style = style

    def _bar(self, height, color):
        palette = displayio.Palette(1)
        palette[0] = color
        bitmap = displayio.Bitmap(self._width, height, 1)
        return displayio.TileGrid(bitmap, pixel_shader=palette)
