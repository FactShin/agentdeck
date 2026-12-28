"""boot.py, code.py, config.py, the main loop and the wiring check."""

import contextlib
import io
import re
import runpy
import sys
import unittest

import stubs

BOOT = str(stubs.FIRMWARE / "boot.py")
CODE = str(stubs.FIRMWARE / "code.py")


class Stop(Exception):
    """Ends a loop that would run forever."""


def fake_config(**settings):
    module = type(sys)("config")
    for name, value in settings.items():
        setattr(module, name, value)
    sys.modules["config"] = module


class BrokenConfig:
    """Raises on import, like a config.py with a typing mistake."""

    def find_spec(self, name, path=None, target=None):
        if name == "config":
            raise SyntaxError("invalid syntax")
        return None


class Boot(unittest.TestCase):
    def boot(self, world=None, **settings):
        self.world = world or stubs.World()
        stubs.install(self.world)
        if settings:
            import board

            fake_config(KNOB_CLICK=board.GP16, **settings)
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            runpy.run_path(BOOT)
        self.output = output.getvalue()
        return self.world.boot_calls

    def assert_open(self, calls):
        self.assertIn(("enable", (), {"console": True, "data": True}), calls)
        self.assertNotIn("disable_usb_drive", [name for name, _, _ in calls])
        self.assertNotIn(("enable", (), {"console": False, "data": True}), calls)

    def test_as_shipped(self):
        calls = self.boot()
        self.assert_open(calls)
        names = {name: kwargs for name, _, kwargs in calls}
        self.assertIn("disable_midi", names)
        self.assertEqual(
            names["set_usb_identification"], {"manufacturer": "agentdeck", "product": "agentdeck"}
        )
        for which in ("data_control_interface_name", "data_data_interface_name"):
            self.assertEqual(names["set_names"][which], "CircuitPython CDC2 agentdeck")

    def test_locked(self):
        calls = self.boot(LOCKED=True)
        self.assertIn("disable_usb_drive", [name for name, _, _ in calls])
        self.assertEqual(calls[-1], ("enable", (), {"console": False, "data": True}))

    def test_locked_with_the_knob_held(self):
        world = stubs.World()
        world.low_pins.add("GP16")
        self.assert_open(self.boot(world, LOCKED=True))

    def test_only_true_locks(self):
        for value in ("yes", 1, None, "False"):
            self.assert_open(self.boot(LOCKED=value))

    def test_a_config_without_the_setting(self):
        self.assert_open(self.boot(BRIGHTNESS=0.1))
        self.assertIn("starts unlocked", self.output)

    def test_a_broken_config(self):
        world = stubs.World()
        stubs.install(world)
        finder = BrokenConfig()
        sys.meta_path.insert(0, finder)
        try:
            output = io.StringIO()
            with contextlib.redirect_stdout(output):
                runpy.run_path(BOOT)
        finally:
            sys.meta_path.remove(finder)
        self.assert_open(world.boot_calls)
        self.assertIn("starts unlocked", output.getvalue())

    def test_no_failing_step_stops_the_others(self):
        steps = ["enable", "set_names", "set_usb_identification", "disable_midi", "disable_usb_drive"]
        for broken in steps:
            world = stubs.World()
            world.broken_boot_steps.add(broken)
            done = {name for name, _, _ in self.boot(world, LOCKED=True)}
            self.assertEqual(done, set(steps) - {broken})

    def test_the_console_stays_if_the_drive_cannot_be_hidden(self):
        world = stubs.World()
        world.broken_boot_steps.add("disable_usb_drive")
        self.assert_open(self.boot(world, LOCKED=True))


class Code(unittest.TestCase):
    def test_the_lights_go_dark_first_and_errors_are_explained(self):
        world = stubs.World()
        stubs.install(world)
        import config

        config.PLAIN = {"c1": {"tap": "Oops"}}
        output = io.StringIO()
        with contextlib.redirect_stdout(output), contextlib.redirect_stderr(output):
            self.run_code_until_blinking()
        self.assertEqual(set(world.frames[0]), {0})
        self.assertGreaterEqual(len(world.frames[0]), 18)
        self.assertEqual(world.frames[-1][:3], bytes((0, 24, 0)))
        self.assertEqual(set(world.frames[-1][3:]), {0})
        self.assertIn("Oops", output.getvalue())
        self.assertIn("correct that file", output.getvalue())

    def test_a_broken_config_still_turns_the_lights_off(self):
        world = stubs.World()
        stubs.install(world)
        finder = BrokenConfig()
        sys.meta_path.insert(0, finder)
        output = io.StringIO()
        try:
            with contextlib.redirect_stdout(output), contextlib.redirect_stderr(output):
                self.run_code_until_blinking()
        finally:
            sys.meta_path.remove(finder)
        self.assertEqual(set(world.frames[0]), {0})
        self.assertIn("agentdeck stopped", output.getvalue())

    def run_code_until_blinking(self):
        import time

        def sleep(seconds):
            if seconds == 0.3:  # the red blink
                raise Stop

        real, time.sleep = time.sleep, sleep
        try:
            with self.assertRaises(Stop):
                runpy.run_path(CODE)
        finally:
            time.sleep = real


class MainLoop(unittest.TestCase):
    def loop(self, passes, **settings):
        """Runs the real loop for some passes. The clock moves in sleep()."""
        self.world = stubs.World()
        stubs.install(self.world)
        import config
        from agentdeck import main

        for name, value in settings.items():
            setattr(config, name, value)
        self.modes = []

        def sleep(seconds):
            self.world.ms += max(1, seconds * 1000)
            self.modes.append(self.world.watchdog_mode)
            if len(self.modes) == passes // 2:
                self.world.press("c5")
            if len(self.modes) >= passes:
                raise Stop

        main.time = type(sys)("time")
        main.time.sleep = sleep
        with self.assertRaises(Stop):
            main.run(object())

    def test_it_runs_feeds_the_watchdog_and_cleans_up(self):
        self.loop(100)
        self.assertEqual(self.modes[-1], "reset")
        self.assertGreater(self.world.fed, 90)
        self.assertEqual(self.world.typed(), [[0x68]])
        self.assertEqual(self.world.held_codes(), [])  # let go on the way out
        self.assertEqual(set(self.world.frames[-1]), {0})
        self.assertIsNone(self.world.watchdog_mode)
        self.assertIn(b"hello", self.world.port.written)

    def test_the_watchdog_can_be_turned_off(self):
        self.loop(20, WATCHDOG=False)
        self.assertEqual(set(self.modes), {None})

    def test_a_missing_pin_is_explained(self):
        import board

        with self.assertRaisesRegex(ValueError, "6 pins"):
            self.loop(20, AGENT_KEYS=(board.GP2,))


class WiringCheck(unittest.TestCase):
    def test_command_6_at_start_runs_it(self):
        world = stubs.World()
        world.press("c6")
        stubs.install(world)
        from agentdeck import main, selftest

        sleeps = []

        def sleep(seconds):
            sleeps.append(seconds)
            world.ms += 10
            if len(sleeps) == 30:
                world.press("a3")
            if len(sleeps) > 60:
                raise Stop

        fake = type(sys)("time")
        fake.sleep = sleep
        main.time = selftest.time = fake
        output = io.StringIO()
        with contextlib.redirect_stdout(output), self.assertRaises(Stop):
            main.run(object())
        self.assertIn("a3 down", output.getvalue())
        self.assertEqual([bool(any(world.frames[-1][i : i + 3])) for i in range(0, 18, 3)], [False, False, True] + [False] * 3)
        self.assertEqual(world.port.written, b"")
        self.assertEqual(world.reports, [])

    def test_the_picture(self):
        stubs.install(stubs.World())
        from agentdeck import lights, selftest
        from agentdeck.controls import Event

        picture = selftest.Picture()
        self.assertEqual(picture.colors(), [lights.BLACK] * 6)
        picture.take(Event("a2", "down", 0))
        picture.take(Event("c6", "down", 0))
        self.assertEqual((picture.colors()[1], picture.colors()[5]), (lights.WHITE, selftest.BLUE))
        picture.take(Event("a2", "up", 0))
        picture.take(Event("c6", "up", 0))
        picture.take(Event("kl", "turn", 0, 1))
        self.assertEqual(picture.colors()[5], selftest.GREEN)
        picture.take(Event("jr", "down", 0))
        self.assertEqual(picture.colors()[3], selftest.PURPLE)
        picture.take(Event("jp", "down", 0))
        self.assertEqual(picture.colors(), [selftest.PURPLE] * 6)


class Config(unittest.TestCase):
    PINS = {
        "KNOB_A": "GP14", "KNOB_B": "GP15", "KNOB_CLICK": "GP16", "STICK_CLICK": "GP17",
        "LED_DATA": "GP22", "STICK_X": "GP26", "STICK_Y": "GP27", "SCREEN_CLOCK": "GP18",
        "SCREEN_DATA": "GP19", "SCREEN_SELECT": "GP20", "SCREEN_COMMAND": "GP21",
        "SCREEN_RESET": "GP0", "SCREEN_BACKLIGHT": "GP1",
    }  # fmt: skip

    def setUp(self):
        stubs.install(stubs.World())
        import config

        self.config = config

    def test_the_pin_map(self):
        config = self.config
        self.assertEqual([pin.name for pin in config.AGENT_KEYS], ["GP%d" % n for n in range(2, 8)])
        self.assertEqual([pin.name for pin in config.COMMAND_KEYS], ["GP%d" % n for n in range(8, 14)])
        for name, pin in self.PINS.items():
            self.assertEqual(getattr(config, name).name, pin, name)

    def test_no_pin_is_used_twice(self):
        config = self.config
        pins = list(config.AGENT_KEYS + config.COMMAND_KEYS) + [getattr(config, n) for n in self.PINS]
        self.assertEqual(len({pin.name for pin in pins}), len(pins))

    def test_the_screen_pins_belong_to_one_spi_unit(self):
        # The rule in CircuitPython 11.0.1, common-hal/async_spi/SPI.c.
        clock = int(self.config.SCREEN_CLOCK.name[2:])
        data = int(self.config.SCREEN_DATA.name[2:])
        self.assertEqual((clock % 4, data % 4), (2, 3))
        self.assertEqual(clock // 8 % 2, data // 8 % 2)

    def test_the_defaults(self):
        config = self.config
        self.assertIs(config.LOCKED, False)
        self.assertIs(config.SCREEN, False)
        self.assertIs(config.STANDBY_GLOW, False)
        self.assertEqual(config.LED_COUNT, 6)
        self.assertEqual(config.KNOB_DIVISOR, 4)
        for control in ("c2", "c3", "c4", "jp"):
            self.assertNotIn(control, config.PLAIN)


class Portable(unittest.TestCase):
    """Things desktop Python accepts and CircuitPython does not."""

    MISSING = re.compile(
        r"\.(isalnum|ljust|rjust|zfill|removeprefix|removesuffix|casefold|title|expandtabs)\("
        r"|:=|^\s*match .*:$|\[\*|\{\*\*|\(\*\w+, \*\w|^\s*del \w+\[.*:.*\]|dataclass|typing|__future__|\) -> "
    )

    def test_no_unsupported_features(self):
        files = list(stubs.FIRMWARE.glob("*.py")) + list(stubs.FIRMWARE.glob("agentdeck/*.py"))
        self.assertGreater(len(files), 10)
        for path in files:
            for number, line in enumerate(path.read_text(encoding="ascii").splitlines(), 1):
                self.assertIsNone(self.MISSING.search(line), "%s:%d %s" % (path.name, number, line))


if __name__ == "__main__":
    unittest.main()
