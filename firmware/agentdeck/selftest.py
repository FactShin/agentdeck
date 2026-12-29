"""Checks the wiring without any software on the computer.

Hold command key 6 while plugging the pad in. The lights come on one after the
other, first in red, then green, then blue. After that:

- agent keys 1 to 6 light their own light white
- command keys 1 to 6 light the same positions blue
- turning the knob moves a green dot, and clicking it makes all lights green
- the stick lights position 1 for up, 2 for down, 3 for left and 4 for right in
  purple, and clicking it makes all lights purple

The console prints the name of every control. Nothing is typed. Unplug the pad
to leave.
"""

import time

from agentdeck import lights

RED = (255, 0, 0)
GREEN = (0, 255, 0)
BLUE = (0, 0, 255)
PURPLE = (200, 0, 255)

STEP_S = 0.15
_STICK = ("ju", "jd", "jl", "jr")


class Picture:
    """What the lights show for the controls that are down."""

    def __init__(self):
        self._down = []
        self._dot = 0
        self._dot_on = False  # from the first turn on

    def take(self, event):
        if event.kind == "turn":
            self._dot += event.steps if event.control == "kr" else -event.steps
            self._dot_on = True
        elif event.kind == "down":
            self._down.append(event.control)
        elif event.control in self._down:
            self._down.remove(event.control)

    def colors(self):
        colors = [lights.BLACK] * 6
        if self._dot_on:
            colors[self._dot % 6] = GREEN
        for control in self._down:
            if control == "kp":
                colors = [GREEN] * 6
            elif control == "jp":
                colors = [PURPLE] * 6
            elif control in _STICK:
                colors[_STICK.index(control)] = PURPLE
            else:
                color = lights.WHITE if control[0] == "a" else BLUE
                colors[int(control[1]) - 1] = color
        return colors


def sweep(strip, clock):
    """Lights every position in every color once."""
    for color in (RED, GREEN, BLUE):
        for position in range(6):
            colors = [lights.BLACK] * 6
            colors[position] = color
            strip.show(colors, clock())
            time.sleep(STEP_S)


def run(controls, strip, clock):
    print("Wiring check. Press every key, turn the knob and push the stick.")
    sweep(strip, clock)
    picture = Picture()
    while True:
        step(controls, picture, strip, clock)
        time.sleep(0.01)


def step(controls, picture, strip, clock):
    for event in controls.poll(clock()) or ():
        print(event.control, event.kind, event.steps or "")
        picture.take(event)
    strip.show(picture.colors(), clock())
