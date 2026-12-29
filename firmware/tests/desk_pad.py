"""A pad on a pretend desk, for testing a companion without hardware.

Runs the real firmware main loop on desktop Python. Standard input and output
take the place of the USB data port. Needs only Python 3.9 or later:

    python firmware/tests/desk_pad.py            a pad without a screen
    python firmware/tests/desk_pad.py --screen   a pad with a screen

Standard output carries the pad's messages, one JSON line each, starting with
"hello". Standard input takes the companion's messages. Wait for a hello before
sending the welcome, as with a real pad.

A line that starts with ! is a command for the desk and never reaches the pad:

    !down c2      press a control. a1 to a6, c1 to c6, kp or jp
    !up c2        let it go
    !turn 2       turn the knob, a negative number for left
    !stick up     push the stick up, down, left or right
    !stick centre let the stick go
    !lights       print the state of the pad, see below
    !quit         stop. The end of standard input stops it too

!lights is the only command that prints something. The answer is one line:

    !lights {"lights": ["261500", ...], "held": [104], "typed": [[225, 82]]}

    lights  what each light shows right now as rrggbb, after dimming
    held    the USB keyboard codes the computer sees as pressed right now
    typed   every key combination since the start, in order

Whatever the firmware prints for people goes to standard error. A mistake in a
command, or an error in the firmware, ends the program with an exit code.

This is only for tests. A companion must never let it approve a real request.
"""

import json
import os
import queue
import sys
import threading
import time
import types

import stubs

STICK = {
    "up": ("GP27", 65535),
    "down": ("GP27", 0),
    "left": ("GP26", 0),
    "right": ("GP26", 65535),
}
MIDDLE = 32768


class PipePort(stubs.Port):
    """The data port, writing to standard output."""

    def __init__(self, output):
        super().__init__()
        self._output = output

    def write(self, data):
        try:
            self._output.write(data)
            self._output.flush()
        except OSError:
            raise SystemExit(0) from None  # the companion is gone
        return len(data)


class Desk:
    def __init__(self, world, output):
        self._world = world
        self._output = output
        self._lines = queue.SimpleQueue()

    def read_forever(self, descriptor):
        # Not sys.stdin: a thread waiting in there makes Python crash on exit.
        waiting = b""
        while data := os.read(descriptor, 4096):
            *lines, waiting = (waiting + data).split(b"\n")
            for line in lines:
                self._lines.put(line + b"\n")
        self._lines.put(None)

    def sleep(self, seconds):
        """Takes the place of time.sleep() in the main loop."""
        time.sleep(seconds)
        while not self._lines.empty():
            line = self._lines.get()
            if line is None:
                raise SystemExit(0)
            if line.startswith(b"!"):
                self._command(line.decode("ascii", "replace").split())
            else:
                self._world.port.incoming += line

    def _command(self, words):
        world = self._world
        name, value = words[0], words[1] if len(words) == 2 else None
        if name == "!down" and value in stubs.KEY_PINS:
            world.press(value)
        elif name == "!up" and value in stubs.KEY_PINS:
            world.release(value)
        elif name == "!turn" and value and value.lstrip("-").isdigit():
            world.knob += int(value)
        elif name == "!stick" and value == "centre":
            world.stick.update(GP26=MIDDLE, GP27=MIDDLE)
        elif name == "!stick" and value in STICK:
            pin, position = STICK[value]
            world.stick.update({"GP26": MIDDLE, "GP27": MIDDLE, pin: position})
        elif words == ["!lights"]:
            self._print_state()
        elif words == ["!quit"]:
            raise SystemExit(0)
        else:
            raise SystemExit("desk_pad: unknown command: " + " ".join(words))

    def _print_state(self):
        frame = self._world.frames[-1] if self._world.frames else b""
        lights = [
            "%02x%02x%02x" % (frame[i + 1], frame[i], frame[i + 2]) for i in range(0, len(frame), 3)
        ]
        state = {"lights": lights, "held": self._world.held_codes(), "typed": self._world.typed()}
        self._output.write(b"!lights " + json.dumps(state).encode() + b"\n")
        self._output.flush()


def main():
    options = set(sys.argv[1:])
    if options - {"--screen"}:
        raise SystemExit("usage: desk_pad.py [--screen]")

    output = sys.stdout.buffer
    sys.stdout = sys.stderr
    world = stubs.RealTime()
    world.port = PipePort(output)
    stubs.install(world)

    import config
    from agentdeck import main as firmware

    config.SCREEN = "--screen" in options
    desk = Desk(world, output)
    firmware.time = types.SimpleNamespace(sleep=desk.sleep)
    threading.Thread(target=desk.read_forever, args=(sys.stdin.fileno(),), daemon=True).start()
    firmware.run("the pin of the lights")


if __name__ == "__main__":
    main()
