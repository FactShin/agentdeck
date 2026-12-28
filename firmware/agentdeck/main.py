"""Sets up the hardware from config.py and runs the pad."""

import gc
import os
import time

import analogio
import digitalio
import keypad
import microcontroller
import neopixel_write
import rotaryio
import supervisor
import usb_cdc
import usb_hid
from adafruit_hid.keyboard import Keyboard
from watchdog import WatchDogMode

import config
from agentdeck import VERSION, lights, power, selftest
from agentdeck.controls import NAMES, Controls
from agentdeck.link import Link
from agentdeck.pad import Pad
from agentdeck.plain import Plain
from agentdeck.stick import Stick, centre
from agentdeck.typist import Typist

LOOP_S = 0.004
WATCHDOG_S = 8  # the most this chip allows. One stuck send can take 2 seconds


def run(leds):
    """Runs until the board stops. leds is the output pin of the lights."""
    testing = _is_held(config.COMMAND_KEYS[5])
    plan = power.plan(config.LED_COUNT, config.BRIGHTNESS, config.SCREEN_MA if config.SCREEN else 0)
    strip = _strip(leds, plan)
    controls = _controls()
    if testing:
        selftest.run(controls, strip, supervisor.ticks_ms)
    pad = build(controls, strip, plan)

    watchdog = microcontroller.watchdog
    if config.WATCHDOG:
        # On this chip it can only reset the whole board. That is what is
        # wanted: the computer lets go of every key when the pad disappears.
        watchdog.timeout = WATCHDOG_S
        watchdog.mode = WatchDogMode.RESET
    try:
        while True:
            pad.step()
            watchdog.feed()
            time.sleep(LOOP_S)
    finally:
        pad.close()
        # An error in the code would come back after every reset, and the drive
        # would never stay long enough to correct it.
        watchdog.mode = None


def build(controls, strip, plan):
    """Joins the parts into a Pad."""
    clock = supervisor.ticks_ms
    if usb_cdc.data is None:
        print("The data port is off. Unplug the pad and plug it in again.")
    screen = _screen(plan.backlight) if config.SCREEN else None
    link = Link(
        usb_cdc.data,
        boot="".join("%02x" % part for part in os.urandom(4)),
        version=VERSION,
        screen=screen is not None,
        locked=1 if usb_cdc.console is None else 0,
        now=clock(),
    )
    typist = Typist(
        lambda: Keyboard(usb_hid.devices, timeout=1),
        lambda: supervisor.runtime.usb_connected,
        clock,
        microcontroller.watchdog.feed,
    )
    pad = Pad(
        controls,
        link,
        typist,
        Plain(config.PLAIN, config.HOLD_MS, typist),
        strip,
        screen,
        lights.config_colors(config.COLORS),
        config.STANDBY_GLOW,
        clock,
    )
    gc.collect()
    return pad


def _is_held(pin):
    key = digitalio.DigitalInOut(pin)
    key.switch_to_input(pull=digitalio.Pull.UP)
    time.sleep(0.002)  # the pull-up needs a moment
    held = not key.value
    key.deinit()
    return held


def _strip(leds, plan):
    return lights.Strip(
        lambda frame: neopixel_write.neopixel_write(leds, frame),
        config.LED_COUNT,
        config.LED_ORDER,
        config.LED_COLOR_ORDER,
        plan,
    )


def _controls():
    pins = tuple(config.AGENT_KEYS) + tuple(config.COMMAND_KEYS)
    pins += (config.KNOB_CLICK, config.STICK_CLICK)
    if len(pins) != len(NAMES):
        raise ValueError("config.py: AGENT_KEYS and COMMAND_KEYS need 6 pins each")
    keys = keypad.Keys(pins, value_when_pressed=False, pull=True)
    knob = rotaryio.IncrementalEncoder(config.KNOB_A, config.KNOB_B, config.KNOB_DIVISOR)
    x = analogio.AnalogIn(config.STICK_X)
    y = analogio.AnalogIn(config.STICK_Y)
    stick = Stick(
        centre([x.value for _ in range(16)]),
        centre([y.value for _ in range(16)]),
        config.STICK_DEADZONE,
        config.STICK_X_REVERSED,
        config.STICK_Y_REVERSED,
    )
    return Controls(
        keys,
        knob,
        stick,
        lambda: (x.value, y.value),
        config.KNOB_REVERSED,
        supervisor.ticks_ms(),
    )


def _screen(backlight):
    """Returns None if the screen cannot be used. The pad works without it."""
    try:
        from agentdeck.screen import Screen

        gc.collect()
        return Screen(config, backlight)
    except Exception as error:
        print("The screen is off:", error)
        return None
