"""desk_pad.py from the outside, the way a companion's tests use it."""

import io
import json
import os
import subprocess
import sys
import threading
import unittest
from pathlib import Path

import desk_pad
import stubs

DESK_PAD = Path(__file__).with_name("desk_pad.py")
PATIENCE_S = 60  # only matters on a very busy computer


class DeskPad(unittest.TestCase):
    def start(self, *options):
        pad = subprocess.Popen(
            [sys.executable, str(DESK_PAD), *options],
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
        )
        killer = threading.Timer(PATIENCE_S, pad.kill)
        killer.start()
        self.addCleanup(killer.cancel)
        self.addCleanup(lambda: (pad.stdin.close(), pad.stdout.close(), pad.stderr.close(), pad.wait()))
        self.pad = pad

    def repeat(self, message):
        """Sends the message often enough to keep the connection, until stopped."""
        self.say(message)
        stop = threading.Event()

        def run():
            while not stop.wait(0.7):
                self.say(message)

        thread = threading.Thread(target=run)
        thread.start()

        def end():
            stop.set()
            thread.join()

        self.addCleanup(end)
        return end

    def say(self, *lines):
        for line in lines:
            text = line if isinstance(line, str) else json.dumps(line)
            self.pad.stdin.write(text.encode() + b"\n")
        self.pad.stdin.flush()

    def until(self, wanted):
        """Reads lines until one is wanted, and returns it."""
        while True:
            line = self.pad.stdout.readline()
            self.assertTrue(line, "the pad stopped")
            if line.startswith(b"!lights "):
                message = dict(json.loads(line[8:]), t="!lights")
            else:
                message = json.loads(line)
            if message["t"] == wanted:
                return message

    def state(self, good):
        """Asks for the lights until they are good."""
        for _ in range(100):
            self.say("!lights")
            state = self.until("!lights")
            if good(state):
                return state
        self.fail("last state: %s" % state)

    def welcome(self):
        hello = self.until("hello")
        self.say({"t": "welcome", "p": 1, "n": "4c1d"})
        return hello

    def test_a_session_from_hello_to_quit(self):
        self.start("--screen")
        self.assertEqual(self.welcome()["screen"], 1)
        stop_repeating = self.repeat(
            {"t": "st", "n": "4c1d", "k": "a-----", "m": "c-----", "sel": 0, "r": "7be1"}
        )
        self.say(
            {"t": "txt", "n": "4c1d", "l": 0, "x": "Claude on this PC"},
            {"t": "txt", "n": "4c1d", "l": 1, "x": "npm test"},
            {"t": "show", "n": "4c1d", "r": "7be1"},
        )
        self.assertEqual(self.until("shown")["r"], "7be1")
        # A screen leaves 0.05 of the brightness for the lights.
        self.state(lambda s: s["lights"][0] == "0c0700" and s["lights"][1:] == ["000000"] * 5)

        self.say("!down c2")
        press = self.until("in")
        self.assertEqual((press["c"], press["e"], press["s"], press["r"]), ("c2", "down", 1, "7be1"))
        self.assertGreaterEqual(press["age"], 0)
        self.say("!up c2")
        self.assertEqual(self.until("in")["e"], "up")
        self.say("!turn -2")
        turn = self.until("in")
        self.assertEqual((turn["c"], turn["e"], turn["d"]), ("kl", "turn", 2))
        self.say("!stick up")
        self.assertEqual(self.until("in")["c"], "ju")
        self.say("!stick centre")
        self.assertEqual(self.until("in")["e"], "up")

        self.say("!down c5")
        self.until("in")
        self.say({"t": "key", "n": "4c1d", "e": "hold", "k": [104], "c": "c5"})
        self.state(lambda s: s["held"] == [104])
        self.say("!up c5")
        self.state(lambda s: s["held"] == [] and s["typed"] == [[104]])

        stop_repeating()
        self.say({"t": "bye", "n": "4c1d"}, "!down c6", "!up c6")
        self.until("hello")
        self.state(lambda s: s["lights"] == ["000000"] * 6)
        self.say("!quit")
        self.assertEqual(self.pad.wait(PATIENCE_S), 0)

    def test_a_mistake_in_a_command_is_an_error(self):
        source, sink = os.pipe()
        self.addCleanup(os.close, source)
        os.write(sink, b"!down c9\n")
        os.close(sink)
        desk = desk_pad.Desk(stubs.World(), io.BytesIO())
        desk.read_forever(source)
        with self.assertRaisesRegex(SystemExit, "unknown command: !down c9"):
            desk.sleep(0)


if __name__ == "__main__":
    unittest.main()
