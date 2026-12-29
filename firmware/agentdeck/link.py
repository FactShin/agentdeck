"""The USB serial connection to the companion. See "Pad messages" in docs/design.md."""

import json

from agentdeck import ticks

SILENCE_MS = 3000  # without a message for this long, the companion is gone
HELLO_MS = 1000
BEAT_MS = 1000
MAX_LINE = 256  # messages are at most 200 bytes
MAX_QUEUE = 32


def is_tag(value):
    """True for a nonce or a request tag. Empty is not one."""
    if not isinstance(value, str) or not 0 < len(value) <= 32:
        return False
    return all("!" <= c <= "~" and c not in '"\\' for c in value)


class Lines:
    """Cuts incoming bytes into lines, and skips lines that are too long."""

    def __init__(self):
        self._start = b""
        self._skipping = False

    def feed(self, data):
        """Returns the complete lines. None stands for a line that was skipped."""
        lines = []
        parts = data.split(b"\n")
        for i, part in enumerate(parts):
            if not self._skipping:
                self._start += part
                if len(self._start) > MAX_LINE:
                    self._start = b""
                    self._skipping = True
            if i < len(parts) - 1:
                lines.append(None if self._skipping else self._start)
                self._start = b""
                self._skipping = False
        return lines


def decode(line):
    """Returns a message as a dict, or None if it cannot be read."""
    if line is None:
        return None
    try:
        message = json.loads(line.decode("ascii"))
    except (ValueError, RuntimeError):  # RuntimeError: nested too deeply
        return None
    return message if isinstance(message, dict) else None


class Link:
    """Speaks to one companion at a time. nonce is None while there is none.

    The port has to have the methods of usb_cdc.data. It is None if boot.py has
    not run, and then there is never a companion.
    """

    def __init__(self, port, boot, version, screen, locked, now):
        self._port = port
        if port is not None:
            port.timeout = 0
            port.write_timeout = 0
        self._hello = {"t": "hello", "p": 1, "boot": boot, "fw": version, "locked": locked}
        self.screen = screen
        self.nonce = None
        # Counts lines that could not be read, so missing text is noticed.
        self.damaged = 0
        self._attached = False
        self._lines = Lines()
        self._queue = []
        self._rest = b""  # the part of a line the port had no room for
        self._count = 0
        self._heard_at = now
        self._hello_at = now
        self._beat_at = now

    def messages(self, now):
        """Yields the messages of this connection, and every new welcome."""
        if not self._check_port(now) or not self._port.in_waiting:
            return
        for line in self._lines.feed(self._port.read(self._port.in_waiting)):
            message = decode(line)
            if message is None:
                self.damaged += 1
            elif message.get("t") == "welcome":
                if self._welcome(message, now):
                    yield message
            elif self.nonce is not None and message.get("n") == self.nonce:
                self._heard_at = now
                yield message

    def alive(self, now):
        """False once the companion has closed the port or gone quiet."""
        return self._attached and ticks.diff(now, self._heard_at) <= SILENCE_MS

    def drop(self, now):
        """Ends the connection and starts saying hello again."""
        self.nonce = None
        self._queue = []
        self._hello_at = now

    def add(self, control, kind, when, tag, steps=0):
        """Queues one control change. Returns False if the queue is full."""
        last = self._queue[-1] if self._queue else None
        if kind == "turn" and last and last[:2] == ["turn", control] and last[3] == tag:
            last[4] += steps
            return True
        if len(self._queue) >= MAX_QUEUE:
            return False
        self._queue.append([kind, control, when, tag, steps])
        return True

    def shown(self, tag):
        """Queues the news that the pad's screen shows this request."""
        if len(self._queue) < MAX_QUEUE:
            self._queue.append(["shown", None, 0, tag, 0])

    def send(self, now):
        """Writes what is due without ever waiting for the computer."""
        if not self._check_port(now):
            return
        if self._rest and not self._write(self._rest):
            return
        # One line at a time, and only once the last one is on its way. A line
        # that sat in the buffer would arrive with an age that is too low.
        while not self._port.out_waiting:
            message = self._next(now)
            if message is None or not self._write(json.dumps(message).encode() + b"\n"):
                return

    def _check_port(self, now):
        attached = self._port is not None and self._port.connected
        if attached and not self._attached:
            # Bytes from before belong to a program that is gone.
            self._port.reset_input_buffer()
            self._port.reset_output_buffer()
            self._lines = Lines()
            self._rest = b""
            self._hello_at = now
        self._attached = attached
        return attached

    def _welcome(self, message, now):
        nonce = message.get("n")
        if message.get("p") != 1 or not is_tag(nonce):
            return False
        self._heard_at = now
        if nonce == self.nonce:
            return False  # the answer to an earlier hello
        self.nonce = nonce
        self._queue = []
        self._count = 0
        self._beat_at = now
        return True

    def _next(self, now):
        if self.nonce is None:
            if ticks.diff(now, self._hello_at) < 0:
                return None
            self._hello_at = ticks.add(now, HELLO_MS)
            self._hello["screen"] = 1 if self.screen else 0
            return self._hello
        if self._queue:
            return self._encode(self._queue.pop(0), now)
        if ticks.diff(now, self._beat_at) < 0:
            return None
        self._beat_at = ticks.add(now, BEAT_MS)
        return {"t": "hb", "n": self.nonce}

    def _encode(self, item, now):
        kind, control, when, tag, steps = item
        if kind == "shown":
            return {"t": "shown", "n": self.nonce, "r": tag}
        self._count += 1
        message = {
            "t": "in",
            "n": self.nonce,
            "s": self._count,
            "c": control,
            "e": kind,
            "age": max(0, ticks.diff(now, when)),
        }
        if tag:
            message["r"] = tag
        if kind == "turn":
            message["d"] = steps
        return message

    def _write(self, data):
        """Returns True if everything fitted."""
        self._rest = data[self._port.write(data) :]
        return not self._rest
