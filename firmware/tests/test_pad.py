"""The whole pad against the contract in docs/design.md."""

import unittest

import stubs
from desk import Desk

SHIFT, CTRL = 0xE1, 0xE0
UP, DOWN, ENTER, F13 = 0x52, 0x51, 0x28, 0x68


class Hello(unittest.TestCase):
    def test_sent_every_second_until_welcomed(self):
        desk = Desk()
        desk.run(3500)
        hellos = desk.received()
        self.assertEqual(len(hellos), 4)
        hello = hellos[0]
        self.assertEqual(
            {k: hello[k] for k in ("t", "p", "fw", "screen", "locked")},
            {"t": "hello", "p": 1, "fw": "0.1.0", "screen": 0, "locked": 0},
        )
        self.assertRegex(hello["boot"], "^[0-9a-f]{8}$")
        desk.welcome()
        desk.run(2500)
        self.assertEqual([m["t"] for m in desk.received()], ["hb"] * 2)

    def test_boot_differs_between_starts(self):
        boots = set()
        for _ in range(4):
            desk = Desk()
            desk.run(10)
            boots.add(desk.received()[0]["boot"])
        self.assertEqual(len(boots), 4)

    def test_locked_is_reported_when_the_console_is_off(self):
        def lock(world):
            import usb_cdc

            usb_cdc.console = None

        desk = Desk(before=lock)
        desk.run(10)
        self.assertEqual(desk.received()[0]["locked"], 1)

    def test_every_line_is_short_ascii(self):
        desk = Desk()
        desk.run(10)
        desk.send("welcome", n="n" * 32, p=1)
        desk.run(10)
        desk.send("st", n="n" * 32, k="a-----", m="c-----", sel=1, r="r" * 32)
        desk.run(10)
        desk.world.knob += 99999
        desk.tap("c2")
        for line in desk.world.port.written.split(b"\n"):
            self.assertLessEqual(len(line), 200)
            line.decode("ascii")


class Welcome(unittest.TestCase):
    def test_messages_without_the_nonce_are_ignored(self):
        desk = Desk()
        desk.welcome()
        desk.send("st", n="ffff", k="iiiiii", m="cccccc", sel=0, r="")
        desk.send("key", n="ffff", e="tap", k=[ENTER])
        desk.run(100)
        self.assertEqual(desk.lights(), [(0, 0, 0)] * 6)
        self.assertEqual(desk.world.typed(), [])

    def test_wrong_protocol_or_bad_nonce_is_not_a_welcome(self):
        for fields in ({"n": "4c1d", "p": 2}, {"n": "", "p": 1}, {"n": 'a"b', "p": 1}, {"n": 7, "p": 1}):
            desk = Desk()
            desk.run(5)
            desk.send("welcome", **fields)
            desk.run(50)
            desk.send("st", k="iiiiii", m="cccccc", sel=0, r="")
            desk.run(100)
            self.assertEqual(desk.lights(), [(0, 0, 0)] * 6, fields)

    def test_the_same_welcome_twice_changes_nothing(self):
        desk = Desk()
        desk.welcome()
        desk.world.press("c5")
        desk.run(20)
        desk.send("key", e="hold", k=[F13], c="c5")
        desk.run(20)
        desk.send("welcome", p=1)
        desk.run(20)
        self.assertEqual(desk.world.held_codes(), [F13])
        desk.tap("c1")
        self.assertEqual([m["s"] for m in desk.received("in")], [1, 2, 3])

    def test_a_new_welcome_replaces_the_connection(self):
        desk = Desk()
        desk.welcome()
        desk.world.press("c5")
        desk.run(20)
        desk.send("key", e="hold", k=[F13], c="c5")
        desk.run(20)
        desk.received()
        desk.send("welcome", n="aaaa", p=1)
        desk.run(20)
        self.assertEqual(desk.world.held_codes(), [])
        desk.world.release("c5")
        desk.run(20)
        self.assertEqual(desk.received("in"), [])


class Leaving(unittest.TestCase):
    def linked(self):
        desk = Desk()
        desk.welcome()
        desk.send("st", k="iiiiii", m="cccccc", sel=0, r="")
        desk.world.press("c5")
        desk.run(40)
        desk.send("key", e="hold", k=[F13], c="c5")
        desk.run(40)
        self.assertNotEqual(desk.lights()[0], (0, 0, 0))
        self.assertEqual(desk.world.held_codes(), [F13])
        desk.received()
        return desk

    def check_plain(self, desk):
        self.assertEqual(desk.lights(), [(0, 0, 0)] * 6)
        self.assertEqual(desk.world.held_codes(), [])
        typed = len(desk.world.typed())
        desk.world.release("c5")
        desk.run(40)
        self.assertEqual(len(desk.world.typed()), typed)
        self.assertEqual(desk.received("in"), [])
        desk.tap("c6")
        self.assertEqual(desk.world.typed()[-1], [ENTER])

    def test_three_seconds_of_silence(self):
        desk = self.linked()
        desk.run(2800)
        self.assertEqual(desk.world.held_codes(), [F13])
        desk.run(300)
        self.assertEqual(desk.received()[-1]["t"], "hello")
        self.check_plain(desk)

    def test_a_state_every_second_keeps_it_alive(self):
        desk = self.linked()
        for _ in range(5):
            desk.run(1000)
            desk.send("st", k="iiiiii", m="cccccc", sel=0, r="")
        desk.run(100)
        self.assertEqual(desk.world.held_codes(), [F13])

    def test_bye(self):
        desk = self.linked()
        desk.send("bye")
        desk.run(50)
        self.check_plain(desk)

    def test_a_closed_port(self):
        desk = self.linked()
        desk.world.port.connected = False
        desk.run(50)
        self.check_plain(desk)

    def test_nothing_after_bye_is_carried_out(self):
        desk = self.linked()
        desk.send("bye")
        desk.send("key", e="tap", k=[ENTER])
        desk.run(50)
        self.assertNotIn([ENTER], desk.world.typed())


class Reopening(unittest.TestCase):
    def test_old_bytes_are_dropped_and_hello_comes_at_once(self):
        desk = Desk()
        desk.welcome()
        desk.world.port.connected = False
        desk.run(50)
        desk.world.port.stuck = b"old"
        desk.world.port.incoming = b'{"t":"key","n":"4c1d","e":"tap","k":[40]}\n'
        desk.world.port.connected = True
        desk.run(10)
        self.assertEqual([m["t"] for m in desk.received()], ["hello"])
        self.assertEqual(desk.world.typed(), [])

    def test_hello_after_a_very_long_time_without_a_port(self):
        desk = Desk()
        desk.world.port.connected = False
        for _ in range(8):
            desk.world.ms += 1 << 26
            desk.pad.step()
        desk.world.port.connected = True
        desk.run(10)
        self.assertEqual(desk.received()[0]["t"], "hello")


class Presses(unittest.TestCase):
    def test_down_and_up_with_count_tag_and_age(self):
        desk = Desk()
        desk.welcome()
        desk.send("st", k="a-----", m="c-----", sel=1, r="7be1")
        desk.run(50)
        desk.world.press("c2")
        desk.world.ms += 200  # busy with something else
        desk.pad.step()
        down = desk.received("in")[0]
        self.assertEqual(
            down, {"t": "in", "n": "4c1d", "s": 1, "c": "c2", "e": "down", "r": "7be1", "age": 200}
        )
        desk.world.release("c2")
        desk.run(5)
        up = desk.received("in")[0]
        self.assertEqual((up["s"], up["c"], up["e"], up["r"]), (2, "c2", "up", "7be1"))

    def test_a_press_keeps_the_tag_that_was_showing_when_it_was_made(self):
        desk = Desk()
        desk.welcome()
        desk.send("st", k="a-----", m="c-----", sel=1, r="aaaa")
        desk.run(50)
        # Press, then the next request arrives before the pad looks at either.
        desk.world.press("c2")
        desk.world.ms += 20
        desk.send("st", k="a-----", m="c-----", sel=1, r="bbbb")
        desk.run(10)
        self.assertEqual(desk.received("in")[0]["r"], "aaaa")
        desk.world.release("c2")
        desk.run(10)
        self.assertEqual(desk.received("in")[0]["r"], "bbbb")

    def test_no_tag_without_a_request(self):
        desk = Desk()
        desk.welcome()
        desk.tap("c2")
        self.assertNotIn("r", desk.received("in")[0])

    def test_all_controls_have_the_names_in_the_contract(self):
        desk = Desk()
        desk.welcome()
        for control in stubs.KEY_PINS:
            desk.tap(control)
        names = [m["c"] for m in desk.received("in") if m["e"] == "down"]
        self.assertEqual(names, list(stubs.KEY_PINS))

    def test_a_key_held_at_start_is_not_a_press(self):
        world = stubs.World()
        world.low_pins.add(stubs.KEY_PINS["c2"])
        desk = Desk(world)
        desk.welcome()
        desk.world.release("c2")
        desk.run(50)
        self.assertEqual(desk.received("in"), [])

    def test_an_event_from_the_first_scan_is_dropped_too(self):
        def press_at_once(world):
            import keypad

            class Keys(keypad.Keys):
                def __init__(self, *args, **kwargs):
                    super().__init__(*args, **kwargs)
                    self.events.record(stubs.KeyEvent(7, True, world.ticks_ms()))

            keypad.Keys = Keys

        desk = Desk(before=press_at_once)
        desk.welcome()
        desk.run(50)
        self.assertEqual(desk.received("in"), [])

    def test_the_takeover_ends_a_press(self):
        desk = Desk()
        desk.world.press("c1")
        desk.world.press("c5")
        desk.run(50)
        self.assertEqual(desk.world.held_codes(), [F13])
        desk.welcome()
        self.assertEqual(desk.world.held_codes(), [F13])  # still physically held
        desk.run(700)
        desk.send("st", k="------", m="------", sel=0, r="")
        desk.world.release("c1")
        desk.world.release("c5")
        desk.run(50)
        self.assertEqual(desk.received("in"), [])
        self.assertEqual(desk.world.held_codes(), [])
        self.assertEqual(desk.world.typed(), [[F13]])


class Keys(unittest.TestCase):
    def test_tap(self):
        desk = Desk()
        desk.welcome()
        desk.send("key", e="tap", k=[SHIFT, UP])
        desk.run(10)
        self.assertEqual(desk.world.typed(), [[SHIFT, UP]])
        self.assertEqual(desk.world.held_codes(), [])

    def test_a_tap_does_not_end_a_hold(self):
        desk = Desk()
        desk.welcome()
        desk.world.press("c5")
        desk.run(20)
        desk.send("key", e="hold", k=[SHIFT, F13], c="c5")
        desk.send("key", e="tap", k=[SHIFT, UP])
        desk.run(20)
        self.assertEqual(desk.world.held_codes(), [SHIFT, F13])
        desk.world.release("c5")
        desk.run(20)
        self.assertEqual(desk.world.held_codes(), [])

    def test_the_computer_can_end_a_hold(self):
        desk = Desk()
        desk.welcome()
        desk.world.press("c5")
        desk.run(20)
        desk.send("key", e="hold", k=[F13], c="c5")
        desk.run(20)
        for control in (None, ["c5"], "kl"):
            desk.send("key", e="release", c=control)
        desk.run(20)
        self.assertEqual(desk.world.held_codes(), [F13])
        desk.send("key", e="release", c="c5")
        desk.run(20)
        self.assertEqual(desk.world.held_codes(), [])
        desk.world.release("c5")
        desk.run(20)
        self.assertEqual(desk.world.held_codes(), [])

    def test_a_hold_for_a_released_control_is_ignored(self):
        desk = Desk()
        desk.welcome()
        desk.tap("c5")
        desk.send("key", e="hold", k=[F13], c="c5")
        desk.send("key", e="hold", k=[F13], c="kl")
        desk.send("key", e="hold", k=[F13])
        desk.send("key", e="hold", k=[F13], c=["c5"])
        desk.run(50)
        self.assertEqual(desk.world.typed(), [])

    def test_bad_codes_are_ignored(self):
        desk = Desk()
        desk.welcome()
        for codes in ([], [0], [3], [0xDE], [0xE8], ["a"], [True], "40", None, [4.0], [4] * 9):
            desk.send("key", e="tap", k=codes)
            desk.run(10)
        self.assertEqual(desk.world.typed(), [])


class Turns(unittest.TestCase):
    def test_steps_are_batched_per_direction(self):
        desk = Desk()
        desk.welcome()
        for _ in range(12):
            desk.world.knob += 1
            desk.run(5)
        desk.run(50)
        turns = desk.received("in")
        self.assertLess(len(turns), 5)
        self.assertEqual({m["c"] for m in turns}, {"kr"})
        self.assertEqual(sum(m["d"] for m in turns), 12)
        desk.world.knob -= 2
        desk.run(50)
        turn = desk.received("in")[0]
        self.assertEqual((turn["c"], turn["e"], turn["d"]), ("kl", "turn", 2))

    def test_unsent_steps_are_added_up(self):
        desk = Desk()
        desk.welcome()
        desk.world.port.stuck = b"x"
        for _ in range(20):
            desk.world.knob += 1
            desk.run(40)
        desk.world.port.stuck = b""
        desk.run(5)
        turns = desk.received("in")
        self.assertEqual([m["d"] for m in turns], [20])
        self.assertGreater(turns[0]["age"], 700)

    def test_reversed(self):
        desk = Desk(KNOB_REVERSED=True)
        desk.welcome()
        desk.world.knob += 1
        desk.run(50)
        self.assertEqual(desk.received("in")[0]["c"], "kl")


class StickPushes(unittest.TestCase):
    def test_one_down_and_up_per_push(self):
        desk = Desk()
        desk.welcome()
        for value in (40000, 50000, 60000, 65535, 52000, 47000, 60000, 33000, 32768):
            desk.world.stick["GP26"] = value
            desk.run(20)
        self.assertEqual([(m["c"], m["e"]) for m in desk.received("in")], [("jr", "down"), ("jr", "up")])


class FullQueues(unittest.TestCase):
    def test_lost_key_events_release_everything_and_start_over(self):
        desk = Desk()
        desk.welcome()
        desk.world.press("c5")
        desk.run(20)
        desk.send("key", e="hold", k=[F13], c="c5")
        desk.run(20)
        desk.received()
        for _ in range(40):
            desk.world.press("c2")
            desk.world.release("c2")
        desk.run(20)
        self.assertEqual(desk.world.held_codes(), [])
        self.assertEqual([m["t"] for m in desk.received()], ["hello"])
        desk.welcome("bbbb")
        desk.world.release("c5")
        desk.run(20)
        self.assertEqual(desk.received("in"), [])
        desk.tap("c2")
        self.assertEqual([m["e"] for m in desk.received("in")], ["down", "up"])

    def test_a_companion_that_does_not_read(self):
        desk = Desk()
        desk.welcome()
        desk.world.port.reading = False
        for _ in range(20):
            desk.tap("c6", ms=10)
        self.assertLess(len(desk.world.port.stuck), 256)
        # Nothing left over from the lost connection may be typed.
        self.assertEqual(desk.world.typed(), [])
        desk.world.port.resume()
        desk.run(20)
        self.assertEqual(desk.received()[-1]["t"], "hello")

    def test_a_partial_write_is_finished_first(self):
        desk = Desk()
        desk.world.port.room = 7
        desk.run(200)
        desk.world.port.room = 256
        self.assertEqual([m["t"] for m in desk.received()], ["hello"])


class BadLines(unittest.TestCase):
    def test_reading_goes_on_at_the_next_line(self):
        desk = Desk()
        desk.welcome()
        for junk in (b"", b"{", b"[1]", b"null", b"\xff\xfe", b'"x"', b"[" * 300, b"x" * 5000):
            desk.send_raw(junk + b"\n")
            desk.send("key", e="tap", k=[ENTER])
            desk.run(150)
        self.assertEqual(desk.world.typed(), [[ENTER]] * 8)

    def test_wrong_types_never_stop_the_pad(self):
        desk = Desk()
        desk.welcome()
        bad = [None, 1, -1, 1.5, "x", "", [], {}, True, "abcdef", ["a"], 10**12]
        for kind in ("st", "pal", "key", "txt", "show", "nope", "welcome", 5, None, [1]):
            for value in bad:
                fields = dict.fromkeys(("k", "m", "sel", "r", "e", "c", "l", "x", "i", "w", "p"), value)
                desk.send(kind, **fields)
                desk.run(5)
        desk.send("st", k="i?----", m="cccccc", sel=0, r="", extra=1)
        desk.run(50)
        self.assertNotEqual(desk.lights()[0], (0, 0, 0))
        self.assertEqual(desk.lights()[1], (0, 0, 0))

    def test_split_lines(self):
        desk = Desk()
        desk.welcome()
        for byte in b'{"t":"key","n":"4c1d","e":"tap","k":[40]}\n':
            desk.send_raw(bytes([byte]))
            desk.run(5)
        self.assertEqual(desk.world.typed(), [[ENTER]])


class Lights(unittest.TestCase):
    def test_colors_from_the_companion(self):
        desk = Desk()
        desk.welcome()
        desk.send("pal", i="00ff00", w="bad", a="0000ff", d="ffffff", e="ff0000")
        desk.send("st", k="iwa---", m="ccc---", sel=0, r="")
        desk.run(50)
        green, working, blue = desk.lights()[:3]
        self.assertEqual((green[0], green[2]), (0, 0))
        self.assertGreater(green[1], 0)
        self.assertEqual(working[0], 0)  # the bad color left the old one
        self.assertGreater(working[2], working[1])
        self.assertEqual(blue[:2], (0, 0))

    def test_nope_blinks_and_ends(self):
        desk = Desk()
        desk.welcome()
        desk.send("nope", k=3)
        seen = set()
        for _ in range(20):
            desk.run(35)
            seen.add(desk.lights()[2] != (0, 0, 0))
            self.assertEqual(desk.lights()[1], (0, 0, 0))
        self.assertEqual(seen, {True, False})
        self.assertEqual(desk.lights()[2], (0, 0, 0))


class Closing(unittest.TestCase):
    def test_close_releases_keys_and_turns_the_lights_off(self):
        desk = Desk()
        desk.world.press("c5")
        desk.run(50)
        desk.pad.close()
        self.assertEqual(desk.world.held_codes(), [])
        self.assertEqual(desk.lights(), [(0, 0, 0)] * 6)


class NoDataPort(unittest.TestCase):
    def test_the_pad_still_types(self):
        def without(world):
            import usb_cdc

            usb_cdc.data = None

        desk = Desk(before=without)
        desk.tap("c6")
        self.assertEqual(desk.world.typed(), [[ENTER]])


if __name__ == "__main__":
    unittest.main()
