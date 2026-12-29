"""The optional screen, and when the pad says that a request is showing."""

import unittest

import stubs
from desk import Desk


class ScreenTest(unittest.TestCase):
    def desk(self, **settings):
        desk = Desk(SCREEN=True, **settings)
        desk.welcome()
        return desk

    def request(self, desk, tag, *lines):
        desk.send("st", k="a-----", m="c-----", sel=1, r=tag)
        for number, line in enumerate(lines):
            desk.send("txt", l=number, x=line)
        desk.send("show", r=tag)
        desk.run(20)

    def rows(self, desk):
        rows = [part.text for part in desk.world.drawn[-1] if hasattr(part, "text")]
        while rows and not rows[-1]:
            rows.pop()
        return rows

    def test_hello_says_there_is_a_screen(self):
        desk = Desk(SCREEN=True)
        desk.run(10)
        self.assertEqual(desk.received()[0]["screen"], 1)

    def test_shown_comes_after_the_drawing(self):
        desk = self.desk()
        written = []
        desk.world.during_draw = lambda: written.append(desk.world.port.written)
        self.request(desk, "7be1", "claude  web-shop", "npm test")
        self.assertNotIn(b"shown", written[0])
        self.assertEqual(desk.received("shown"), [{"t": "shown", "n": "4c1d", "r": "7be1"}])
        self.assertEqual(self.rows(desk), ["claude  web-shop", "npm test"])

    def test_the_header_is_amber_only_for_a_request(self):
        desk = self.desk()
        self.request(desk, "7be1", "claude  web-shop", "npm test")
        bar, header, body = desk.world.drawn[-1][:3]
        self.assertEqual(bar.pixel_shader.colors, [(255, 140, 0)])
        self.assertEqual((header.color, body.color), (0x000000, 0xFFFFFF))
        self.request(desk, "", "claude  web-shop", "working")
        self.assertEqual({part.color for part in desk.world.drawn[-1]}, {0xFFFFFF})
        self.assertEqual(desk.received("shown"), [{"t": "shown", "n": "4c1d", "r": "7be1"}])

    def test_a_request_that_does_not_fit_is_never_shown(self):
        desk = self.desk()
        self.request(desk, "7be1", "claude  web-shop", *["x" * 140] * 4)
        self.assertEqual(self.rows(desk)[-1], "... see the computer")
        self.assertEqual(desk.received("shown"), [])

    def test_text_that_was_lost_on_the_way_is_never_shown(self):
        for lost in (b'{"t":"txt","n":"4c1d","l":2,"x":"rm -rf', b"x" * 400, b'{"t":"txt","n":"4c1d","l":99,"x":"a"}'):
            desk = self.desk()
            desk.send_raw(lost + b"\n")
            self.request(desk, "7be1", "claude  web-shop", "npm test")
            desk.send("show", r="7be1")
            desk.run(100)
            self.assertEqual(desk.received("shown"), [])
            self.request(desk, "8c02", "claude  web-shop", "npm test")
            self.assertEqual([m["r"] for m in desk.received("shown")], ["8c02"])

    def test_a_full_page_from_the_companion_is_shown_as_it_is(self):
        desk = self.desk()
        lines = ["Claude on this PC"] + ["%02d" % row + "x" * 18 for row in range(11)]
        self.request(desk, "7be1", *lines)
        self.assertEqual(self.rows(desk), lines)
        self.assertEqual(len(desk.received("shown")), 1)

    def test_a_countdown_only_redraws_its_row(self):
        desk = self.desk()
        self.request(desk, "7be1", "Claude on this PC", "web-shop", "59 s left", "npm test")
        before = desk.world.labels_changed
        self.request(desk, "7be1", "Claude on this PC", "web-shop", "58 s left", "npm test")
        self.assertEqual(desk.world.labels_changed - before, 1)
        self.assertEqual(self.rows(desk)[2], "58 s left")

    def test_no_text_is_never_shown(self):
        desk = self.desk()
        self.request(desk, "7be1")
        self.assertEqual(desk.received("shown"), [])

    def test_lines_stay_until_they_are_replaced(self):
        desk = self.desk()
        self.request(desk, "7be1", "head", "one", "two")
        desk.send("txt", l=2, x="")
        desk.send("show", r="7be1")
        desk.run(20)
        self.assertEqual(self.rows(desk), ["head", "one"])

    def test_a_press_while_the_old_request_is_still_drawn_is_for_neither(self):
        desk = self.desk()
        self.request(desk, "aaaa", "head", "one")
        desk.world.draw_ms = 200
        desk.world.during_draw = lambda: desk.world.press("c2")
        self.request(desk, "bbbb", "head", "two")
        desk.run(20)
        press = desk.received("in")[0]
        self.assertNotIn("r", press)
        self.assertGreaterEqual(press["age"], 200)
        desk.world.during_draw = None
        desk.tap("c3")
        self.assertEqual(desk.received("in")[0]["r"], "bbbb")

    def test_the_backlight_follows_the_plan_and_the_companion(self):
        desk = self.desk()
        self.assertEqual(desk.world.pwm["GP1"], 0)
        self.request(desk, "7be1", "head", "one")
        self.assertEqual(desk.world.pwm["GP1"], int(65535 * desk.plan.backlight))
        self.assertLess(desk.plan.backlight, 1.0)
        desk.send("bye")
        desk.run(20)
        self.assertEqual(desk.world.pwm["GP1"], 0)

    def test_a_screen_that_does_not_start_leaves_the_rest_working(self):
        world = stubs.World()
        world.screen_error = True
        desk = Desk(world, SCREEN=True)
        desk.run(10)
        self.assertEqual(desk.received()[0]["screen"], 0)
        self.assertEqual(world.pwm["GP1"], 0)
        desk.welcome()
        self.request(desk, "7be1", "head", "one")
        desk.tap("c2")
        self.assertEqual([m["t"] for m in desk.received()], ["in", "in"])

    def test_missing_libraries_leave_the_rest_working(self):
        def remove(world):
            import sys

            sys.modules["adafruit_st7789"] = None

        desk = Desk(before=remove, SCREEN=True)
        desk.run(10)
        self.assertEqual(desk.received()[0]["screen"], 0)

    def test_a_screen_that_fails_later_is_reported(self):
        desk = self.desk()
        self.request(desk, "5a5a", "head", "zero")
        desk.received()
        self.assertGreater(desk.world.pwm["GP1"], 0)
        desk.world.screen_error = True
        self.request(desk, "7be1", "head", "one")
        self.assertEqual(desk.world.pwm["GP1"], 0)  # the old request is gone
        self.assertEqual([(m["t"], m["screen"]) for m in desk.received()], [("hello", 0)])
        desk.tap("c6")
        self.assertEqual(desk.world.typed(), [])  # not plain mode, just a moment
        desk.welcome("bbbb")
        desk.tap("c6")
        self.assertEqual(len(desk.received("in")), 2)

    def test_the_other_way_up(self):
        for rotation in (0, 90, 180, 270):
            desk = self.desk(SCREEN_ROTATION=rotation)
            self.request(desk, "7be1", "head", "one")
            self.assertEqual(len(desk.received("shown")), 1)


if __name__ == "__main__":
    unittest.main()
