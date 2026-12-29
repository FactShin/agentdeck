"""A pad on a pretend desk: the real firmware, a fake clock, short commands."""

import json

import stubs

NONCE = "4c1d"


class Desk:
    def __init__(self, world=None, before=None, **settings):
        self.world = world or stubs.World()
        stubs.install(self.world)
        if before:
            before(self.world)
        import config

        for name, value in settings.items():
            assert hasattr(config, name), name
            setattr(config, name, value)
        from agentdeck import main

        screen_ma = config.SCREEN_MA if config.SCREEN else 0
        self.plan = main.power.plan(config.LED_COUNT, config.BRIGHTNESS, screen_ma)
        strip = main._strip(object(), self.plan)
        self.pad = main.build(main._controls(), strip, self.plan)
        self._read_to = 0

    def run(self, ms, step=5):
        end = self.world.ms + ms
        while self.world.ms < end:
            self.world.ms += step
            self.pad.step()

    def send(self, t, n=NONCE, **fields):
        self.send_raw(json.dumps({"t": t, "n": n, **fields}).encode() + b"\n")

    def send_raw(self, data):
        self.world.port.incoming += data

    def welcome(self, n=NONCE):
        self.run(5)  # like the companion, wait for the first hello
        self.send("welcome", n=n, p=1)
        self.run(10)
        self.received()

    def received(self, t=None):
        """The messages the companion got since the last call."""
        data = self.world.port.written[self._read_to :]
        self._read_to = len(self.world.port.written)
        messages = [json.loads(line) for line in data.split(b"\n") if line]
        return [m for m in messages if t is None or m["t"] == t]

    def tap(self, control, ms=50):
        self.world.press(control)
        self.run(ms)
        self.world.release(control)
        self.run(10)

    def world_keyboard(self):
        """The USB keyboard that the firmware sends its reports to."""
        import usb_hid

        return usb_hid.devices[0]

    def lights(self):
        """The colors of the last frame as (r, g, b), one per LED."""
        frame = self.world.frames[-1]
        return [(frame[i + 1], frame[i], frame[i + 2]) for i in range(0, len(frame), 3)]
