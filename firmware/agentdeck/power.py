"""Keeps the pad inside the 100 mA that CircuitPython asks the computer for.

Nothing here is measured. The numbers are chosen to be on the high side:

- 60 mA for a WS2812B at full white is Adafruit's planning figure. Newer
  versions draw less.
- 30 mA for the board is about twice the highest typical current in the Pico 2
  datasheet.
- 7 mA for the screen's own chip is from the DM-TFT20-386 datasheet, another
  2 inch ST7789V display. The whole screen with its backlight is
  config.SCREEN_MA: Waveshare gives 46 mA at most for its 2inch LCD Module
  (https://www.waveshare.com/wiki/2inch_LCD_Module).
"""

BUDGET_MA = 100
MARGIN_MA = 10
BOARD_MA = 30
LED_FULL_MA = 60
LED_IDLE_MA = 1
SCREEN_CHIP_MA = 7

# With a screen fitted, the lights keep at least this much brightness and the
# backlight is dimmed instead.
LED_MIN_BRIGHTNESS = 0.05

_MA_PER_STEP = LED_FULL_MA / 3 / 255  # one color of one light, one step of 255


class Plan:
    """How bright everything may be."""

    def __init__(self, brightness, light_ma, backlight):
        self.brightness = brightness  # 0.0 to 1.0, for the lights
        self.light_ma = light_ma  # what the lights may draw together, without idle
        self.backlight = backlight  # 0.0 to 1.0


def plan(led_count, wanted_brightness, screen_ma=0):
    """Shares the budget. screen_ma is 0 without a screen."""
    left = BUDGET_MA - MARGIN_MA - BOARD_MA - led_count * LED_IDLE_MA
    left = max(0, left)
    full = max(1, led_count) * LED_FULL_MA

    lights = left
    backlight = 0.0
    if screen_ma:
        lights = max(left - screen_ma, min(full * LED_MIN_BRIGHTNESS, left / 2))
        glow = max(1, screen_ma - SCREEN_CHIP_MA)
        backlight = min(1.0, max(0.0, (left - lights - SCREEN_CHIP_MA) / glow))

    brightness = max(0.0, min(1.0, wanted_brightness, lights / full))
    return Plan(brightness, lights, backlight)


def frame_ma(frame):
    """What a frame of color bytes draws, without the idle current."""
    return sum(frame) * _MA_PER_STEP


def limit_frame(frame, light_ma):
    """Dims a frame in place if its actual colors would draw too much."""
    draw = frame_ma(frame)
    if draw > light_ma:
        for i in range(len(frame)):
            frame[i] = int(frame[i] * light_ma / draw)
    return frame
