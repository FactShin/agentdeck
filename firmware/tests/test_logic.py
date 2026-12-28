"""The parts that need no pad: time, power, lights, stick, text and key names."""

import unittest

import stubs

stubs.install(stubs.World())

from agentdeck import keynames, layout, lights, power, stick, ticks  # noqa: E402
from agentdeck.link import MAX_LINE, Lines  # noqa: E402

COLORS = {"i": (255, 255, 255), "w": (0, 80, 255), "a": (255, 140, 0), "d": (0, 200, 60), "e": (255, 0, 0)}
OFF = (0, 0, 0)


class Ticks(unittest.TestCase):
    def test_across_the_wrap(self):
        almost = (1 << 29) - 10
        self.assertEqual(ticks.add(almost, 30), 20)
        self.assertEqual(ticks.diff(20, almost), 30)
        self.assertEqual(ticks.diff(almost, 20), -30)


class Power(unittest.TestCase):
    def total(self, plan, leds, screen_ma=0):
        """The highest draw the plan allows, in mA."""
        screen = power.SCREEN_CHIP_MA + plan.backlight * (screen_ma - power.SCREEN_CHIP_MA)
        lights_ma = plan.brightness * leds * power.LED_FULL_MA
        self.assertLessEqual(round(lights_ma, 6), round(plan.light_ma, 6))
        return power.BOARD_MA + leds * power.LED_IDLE_MA + lights_ma + (screen if screen_ma else 0)

    def test_six_lights_without_a_screen(self):
        self.assertAlmostEqual(power.plan(6, 1.0).brightness, 0.15)

    def test_a_lower_setting_is_kept(self):
        self.assertEqual(power.plan(6, 0.1).brightness, 0.1)
        self.assertEqual(power.plan(6, -1).brightness, 0.0)

    def test_a_screen_lowers_the_lights_and_the_backlight(self):
        plan = power.plan(6, 1.0, 46)
        self.assertAlmostEqual(plan.brightness, 0.05)
        self.assertTrue(0.5 < plan.backlight < 1.0, plan.backlight)

    def test_a_small_screen_keeps_its_full_backlight(self):
        self.assertEqual(power.plan(2, 1.0, 20).backlight, 1.0)

    def test_never_above_the_budget(self):
        for leds in range(1, 61):
            for screen_ma in (0, 20, 46, 87, 150):
                plan = power.plan(leds, 1.0, screen_ma)
                self.assertGreaterEqual(plan.backlight, 0.0)
                self.assertLessEqual(plan.backlight, 1.0)
                if leds <= 40:
                    self.assertLessEqual(self.total(plan, leds, screen_ma), power.BUDGET_MA)
                else:
                    self.assertLess(plan.brightness, 0.01)

    def test_a_frame_is_limited_by_its_real_colors(self):
        frame = power.limit_frame(bytearray([255] * 18), 54)
        self.assertLessEqual(power.frame_ma(frame), 54)
        self.assertGreater(power.frame_ma(frame), 50)
        dim = bytearray([10] * 18)
        self.assertEqual(power.limit_frame(bytearray(dim), 54), dim)


class Render(unittest.TestCase):
    def view(self, states, makers="cccccc", selected=0):
        view = lights.View(COLORS)
        view.states, view.makers, view.selected = states, makers, selected
        return view

    def over_time(self, view, key, ms=8000):
        return [lights.render(view, now)[key - 1] for now in range(0, ms, 20)]

    def test_state_colors(self):
        view = self.view("-iwade")
        self.assertEqual(lights.render(view, 500), [OFF] + [COLORS[s] for s in "iwade"])

    def test_steady_unless_something_says_otherwise(self):
        self.assertEqual(set(self.over_time(self.view("wwwwww"), 1)), {COLORS["w"]})

    def test_waiting_at_the_screen_blinks_amber_half_the_time(self):
        seen = self.over_time(self.view("s-----"), 1)
        self.assertEqual(set(seen), {COLORS["a"], OFF})
        self.assertAlmostEqual(seen.count(OFF) / len(seen), 0.5, delta=0.02)

    def test_the_selected_key_pulses_in_its_own_color_and_never_goes_dark(self):
        view = self.view("ww----", selected=1)
        seen = self.over_time(view, 1)
        blues = [color[2] for color in seen]
        self.assertGreater(max(blues), 250)
        self.assertTrue(80 < min(blues) < 100, min(blues))
        self.assertLess(max(abs(a - b) for a, b in zip(blues, blues[1:])), 15)
        self.assertTrue(all(color[0] == 0 for color in seen))
        self.assertEqual(set(self.over_time(view, 2)), {COLORS["w"]})

    def test_a_codex_key_goes_dark_for_a_moment(self):
        seen = self.over_time(self.view("ww----", makers="xc----"), 1)
        self.assertEqual(set(seen), {COLORS["w"], OFF})
        self.assertLess(seen.count(OFF) / len(seen), 0.05)
        self.assertEqual(set(self.over_time(self.view("ww----", makers="xc----"), 2)), {COLORS["w"]})

    def test_nope(self):
        view = self.view("------")
        view.nope = (0, 1000)
        steps = [lights.render(view, 1000 + 60 + 120 * i)[4] for i in range(6)]
        self.assertEqual(steps, [lights.WHITE, OFF, lights.WHITE, OFF, OFF, OFF])
        view.nope = (2, 1000)
        self.assertEqual(lights.render(view, 1060), [OFF, lights.WHITE, OFF, OFF, OFF, OFF])

    def test_standby(self):
        off = {tuple(lights.render_standby(False, now)) for now in range(0, 9000, 20)}
        self.assertEqual(off, {(OFF,) * 6})
        glow = [lights.render_standby(True, now)[0][0] for now in range(0, 8000, 20)]
        self.assertTrue(0 < max(glow) <= 16)
        self.assertLess(sum(1 for level in glow if level), 40)

    def test_parse_color(self):
        self.assertEqual(lights.parse_color("#ff8c00"), (255, 140, 0))
        self.assertEqual(lights.parse_color("FF8C00"), (255, 140, 0))
        for bad in ("", "#ff8c0", "gg0000", "+f8c00", "ff8c000", None, 5):
            self.assertIsNone(lights.parse_color(bad), bad)


class StripFrames(unittest.TestCase):
    def strip(self, count=6, order=(1, 2, 3, 4, 5, 6), colors="GRB", plan=None):
        self.sent = []
        plan = plan or power.plan(count, 1.0)
        return lights.Strip(self.sent.append, count, order, colors, plan)

    def test_color_order_and_brightness(self):
        frame = self.strip().frame([(200, 100, 0)] + [OFF] * 5)
        self.assertEqual(list(frame[:3]), [15, 30, 0])

    def test_two_lights_per_key_and_one_that_stays_off(self):
        strip = self.strip(5, (2, 2, 1, 0, 9), "RGB", power.Plan(1.0, 1000, 0))
        frame = strip.frame([(1, 2, 3), (4, 5, 6)] + [OFF] * 4)
        self.assertEqual(list(frame), [4, 5, 6, 4, 5, 6, 1, 2, 3, 0, 0, 0, 0, 0, 0])

    def test_full_white_stays_inside_the_plan(self):
        for count in (1, 6, 12, 24):
            strip = self.strip(count, tuple(1 + i % 6 for i in range(count)))
            frame = strip.frame([lights.WHITE] * 6)
            total = power.BOARD_MA + count * power.LED_IDLE_MA + power.frame_ma(frame)
            self.assertLessEqual(total, power.BUDGET_MA - power.MARGIN_MA)

    def test_sent_on_a_change_and_once_a_second(self):
        strip = self.strip()
        for now in range(0, 2500, 10):
            strip.show([OFF] * 6, now)
        self.assertEqual(len(self.sent), 3)

    def test_a_bad_color_order_is_explained(self):
        with self.assertRaisesRegex(ValueError, "LED_COLOR_ORDER"):
            self.strip(colors="GRX")


class StickMoves(unittest.TestCase):
    def moves(self, points, **kwargs):
        moving = stick.Stick(32768, 32768, 0.5, **kwargs)
        moving.update(32768, 32768)
        return [move for move in (moving.update(x, y) for x, y in points) if move]

    def test_four_directions(self):
        mid, low, high = 32768, 0, 65535
        for point, name in (((mid, high), "ju"), ((mid, low), "jd"), ((low, mid), "jl"), ((high, mid), "jr")):
            self.assertEqual(self.moves([point, (mid, mid)]), [(name, "down"), (name, "up")])

    def test_shaking_at_the_edge_gives_one_push(self):
        edge = 32768 + 16384
        points = [(edge + (300 if i % 2 else -300), 32768) for i in range(50)]
        self.assertEqual(self.moves(points), [("jr", "down")])

    def test_rolling_around_the_rim_is_one_push(self):
        points = [(65535, 32768), (60000, 60000), (32768, 65535), (0, 32768), (32768, 32768)]
        self.assertEqual(self.moves(points), [("jr", "down"), ("jr", "up")])

    def test_reversed(self):
        self.assertEqual(self.moves([(65535, 32768)], x_reversed=True), [("jl", "down")])
        self.assertEqual(self.moves([(32768, 65535)], y_reversed=True), [("jd", "down")])

    def test_held_at_start_does_not_count(self):
        moving = stick.Stick(32768, 32768, 0.5)
        self.assertIsNone(moving.update(65535, 32768))
        self.assertIsNone(moving.update(32768, 32768))
        self.assertEqual(moving.update(65535, 32768), ("jr", "down"))

    def test_centre(self):
        self.assertEqual(stick.centre([30000] * 16), 30000)
        self.assertEqual(stick.centre([65535] * 16), 32768)
        self.assertEqual(stick.centre([0] * 16), 32768)

    def test_an_extreme_deadzone_still_works(self):
        for deadzone in (0, 5):
            moving = stick.Stick(32768, 32768, deadzone)
            moving.update(32768, 32768)
            self.assertIsNone(moving.update(33000, 32768))
            self.assertEqual(moving.update(65535, 32768), ("jr", "down"))


class Text(unittest.TestCase):
    def fit(self, lines):
        return layout.fit(lines, 240, 320, 6, 12)

    def test_short_text_is_large(self):
        page = self.fit(["web-shop", "Bash", "npm test"])
        self.assertEqual((page.scale, page.complete, page.header_rows), (3, True, 1))
        self.assertEqual(page.rows, ["web-shop", "Bash", "npm test"])

    def test_lines_that_fit_at_the_smaller_size_are_not_cut(self):
        lines = ["x" * 20] * 12
        page = self.fit(lines)
        self.assertEqual((page.scale, page.complete, page.rows), (2, True, lines))

    def test_nothing_is_lost_when_wrapping(self):
        text = "git  commit --message 'one two'   three " * 3
        page = self.fit(["head", text])
        self.assertTrue(page.complete)
        self.assertEqual("".join(page.rows[1:]), text)

    def test_long_words_are_cut(self):
        self.assertEqual(layout.wrap("x" * 25, 10), ["x" * 10, "x" * 10, "x" * 5])

    def test_too_much_text_says_so(self):
        page = self.fit(["head"] + ["y" * 150] * 4)
        self.assertFalse(page.complete)
        self.assertEqual(page.rows[-1], layout.MORE)
        self.assertEqual(len(page.rows), 13)

    def test_every_page_fits(self):
        for width, height in ((320, 240), (240, 320)):
            for length in range(0, 400, 7):
                page = layout.fit(["h" * 30, "z" * length], width, height, 6, 12)
                self.assertLessEqual(len(page.rows) * 12 * page.scale, height)
                for row in page.rows:
                    self.assertLessEqual(len(row) * 6 * page.scale, width)

    def test_hidden_characters_are_written_out(self):
        self.assertEqual(layout.printable("a\u202eb\tc"), "a\\u202eb\\u0009c")

    def test_no_lines(self):
        self.assertEqual(self.fit([]).rows, [])


class KeyNames(unittest.TestCase):
    def test_codes(self):
        for chord, codes in {
            "Shift+Up": [0xE1, 0x52],
            "Ctrl+Alt+K": [0xE0, 0xE2, 0x0E],
            "Cmd+0": [0xE3, 0x27],
            "f12": [0x45],
            "F13": [0x68],
            "F24": [0x73],
            "1": [0x1E],
            "z": [0x1D],
            "PageDown": [0x4E],
        }.items():
            self.assertEqual(keynames.codes(chord), codes, chord)

    def test_mistakes_are_explained(self):
        for chord in ("Foo", "Shfit+Up", "Up+Shift", "", "Shift+"):
            with self.assertRaisesRegex(ValueError, "config.py"):
                keynames.codes(chord)


class SerialLines(unittest.TestCase):
    def test_lines_across_reads(self):
        lines = Lines()
        self.assertEqual(lines.feed(b"ab"), [])
        self.assertEqual(lines.feed(b"c\nde\nf"), [b"abc", b"de"])
        self.assertEqual(lines.feed(b"\n"), [b"f"])

    def test_a_long_line_is_skipped_and_memory_stays_small(self):
        lines = Lines()
        for _ in range(100):
            self.assertEqual(lines.feed(b"x" * MAX_LINE), [])
            self.assertLessEqual(len(lines._start), MAX_LINE)
        self.assertEqual(lines.feed(b"x\nok\n"), [None, b"ok"])


if __name__ == "__main__":
    unittest.main()
