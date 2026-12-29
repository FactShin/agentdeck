"""Typing: plain mode, and what happens when the computer does not listen."""

import unittest

import stubs
from desk import Desk

SHIFT, CTRL = 0xE1, 0xE0
UP, DOWN, ENTER, F13, TAB, ESCAPE = 0x52, 0x51, 0x28, 0x68, 0x2B, 0x29
HOME, END, PAGE_UP, PAGE_DOWN = 0x4A, 0x4D, 0x4B, 0x4E


class PlainMode(unittest.TestCase):
    def test_command_1_tap_and_hold(self):
        desk = Desk()
        desk.tap("c1", ms=200)
        self.assertEqual(desk.world.typed(), [[SHIFT, UP]])
        desk.world.press("c1")
        desk.run(550)
        self.assertEqual(len(desk.world.typed()), 1)
        desk.run(100)
        self.assertEqual(desk.world.typed()[1:], [[SHIFT, DOWN]])
        desk.world.release("c1")
        desk.run(50)
        self.assertEqual(len(desk.world.typed()), 2)

    def test_keys_that_need_the_companion_do_nothing(self):
        desk = Desk()
        for control in ("c2", "c3", "c4", "jp", "a1", "a2", "a3", "a4", "a5", "a6"):
            desk.tap(control)
        self.assertEqual(desk.world.typed(), [])

    def test_push_to_talk(self):
        desk = Desk()
        desk.world.press("c5")
        desk.run(2000)
        self.assertEqual(desk.world.held_codes(), [F13])
        desk.tap("c6")
        self.assertEqual(desk.world.held_codes(), [F13])
        desk.world.release("c5")
        desk.run(10)
        self.assertEqual(desk.world.held_codes(), [])
        self.assertEqual(desk.world.typed(), [[F13], [F13, ENTER]])

    def test_knob_and_stick(self):
        desk = Desk()
        desk.world.knob += 2
        desk.run(50)
        desk.world.knob -= 1
        desk.run(50)
        desk.tap("kp")
        self.assertEqual(desk.world.typed(), [[PAGE_DOWN], [PAGE_DOWN], [PAGE_UP], [ENTER]])
        for pin, value, codes in (
            ("GP27", 65535, [SHIFT, TAB]),
            ("GP27", 0, [ESCAPE]),
            ("GP26", 0, [CTRL, HOME]),
            ("GP26", 65535, [CTRL, END]),
        ):
            desk.world.stick[pin] = value
            desk.run(50)
            desk.world.stick[pin] = 32768
            desk.run(50)
            self.assertEqual(desk.world.typed()[-1], codes)
        self.assertEqual(len(desk.world.typed()), 8)

    def test_an_old_press_is_not_typed(self):
        desk = Desk()
        desk.world.press("c6")
        desk.world.ms += 900
        desk.pad.step()
        desk.run(50)
        self.assertEqual(desk.world.typed(), [])

    def test_mistakes_in_the_settings_are_explained(self):
        for plain in ({"c1": {"tap": "Shfit+Up"}}, {"c1": {"double": "Up"}}):
            with self.assertRaisesRegex(ValueError, "config.py"):
                Desk(PLAIN=plain)


class Interrupted(unittest.TestCase):
    """A reload or Ctrl-C can land anywhere, also between two reports."""

    def interrupt_after(self, desk, reports, act):
        world, device = desk.world, desk.world_keyboard()
        send, left = device.send_report, [reports]

        def send_report(report):
            if left[0] == 0:
                left[0] = -1
                raise KeyboardInterrupt
            left[0] -= 1
            send(report)

        device.send_report = send_report
        try:
            with self.assertRaises(KeyboardInterrupt):
                act()
        finally:
            device.send_report = send
        desk.pad.close()
        self.assertEqual(world.held_codes(), [])

    def test_in_the_middle_of_a_tap(self):
        desk = Desk()
        desk.run(10)
        self.interrupt_after(desk, 1, lambda: desk.tap("c6"))
        self.assertEqual(desk.world.typed(), [[ENTER]])

    def test_while_letting_go(self):
        desk = Desk()
        desk.world.press("c5")
        desk.run(50)
        self.assertEqual(desk.world.held_codes(), [F13])
        desk.world.release("c5")
        self.interrupt_after(desk, 0, lambda: desk.run(50))


class SleepingComputer(unittest.TestCase):
    def test_nothing_is_typed_and_nothing_hangs(self):
        world = stubs.World()
        world.usb_connected = False
        desk = Desk(world)
        desk.tap("c6")
        desk.world.press("c5")
        desk.run(100)
        self.assertEqual(desk.world.reports, [])
        desk.world.usb_connected = True
        desk.run(100)
        self.assertEqual(desk.world.typed(), [])
        self.assertEqual(desk.world.held_codes(), [])

    def test_a_held_key_is_let_go_after_sleep(self):
        desk = Desk()
        desk.world.press("c5")
        desk.run(50)
        desk.world.usb_connected = False
        desk.run(50)
        desk.world.release("c5")
        desk.run(50)
        self.assertEqual(desk.world.held_codes(), [F13])  # the computer missed it
        desk.world.usb_connected = True
        desk.run(50)
        self.assertEqual(desk.world.held_codes(), [])

    def test_a_release_that_was_silently_dropped_is_sent_again(self):
        desk = Desk()
        desk.world.press("c5")
        desk.run(50)
        desk.world.hid_wait_ms = 2000
        desk.world.release("c5")
        desk.run(10)
        self.assertEqual(desk.world.held_codes(), [F13])
        desk.world.hid_wait_ms = 0
        desk.run(2500)
        self.assertEqual(desk.world.held_codes(), [])


class BusyComputer(unittest.TestCase):
    def test_a_failed_release_is_retried(self):
        desk = Desk()
        desk.world.press("c5")
        desk.run(50)
        desk.world.hid_error = True
        desk.world.release("c5")
        desk.run(3000)
        self.assertEqual(desk.world.held_codes(), [F13])
        desk.world.hid_error = False
        desk.run(2500)
        self.assertEqual(desk.world.held_codes(), [])

    def test_a_failed_tap_leaves_nothing_behind(self):
        desk = Desk()
        desk.run(10)
        desk.world.hid_error = True
        desk.tap("c1")
        desk.world.hid_error = False
        desk.tap("c6")
        self.assertEqual(desk.world.typed(), [[ENTER]])
        self.assertEqual(desk.world.held_codes(), [])

    def test_the_watchdog_is_fed_around_slow_sends(self):
        desk = Desk()
        desk.run(10)
        before = desk.world.fed
        desk.world.hid_wait_ms = 1900
        desk.world.press("c1")
        desk.world.release("c1")
        desk.pad.step()
        self.assertGreaterEqual(desk.world.fed - before, 4)

    def test_keys_left_down_by_an_earlier_run_are_released_at_start(self):
        desk = Desk()
        desk.run(10)
        self.assertEqual(desk.world.reports, [bytes(8)])


if __name__ == "__main__":
    unittest.main()
