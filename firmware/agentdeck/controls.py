"""Reads the keys, the knob and the stick as one list of events."""

from agentdeck import ticks

# The order the pins are given to keypad.Keys.
NAMES = ("a1", "a2", "a3", "a4", "a5", "a6", "c1", "c2", "c3", "c4", "c5", "c6", "kp", "jp")

KNOB_BATCH_MS = 30


class Event:
    """One physical change. kind is "down", "up" or "turn"."""

    def __init__(self, control, kind, when, steps=0):
        self.control = control
        self.kind = kind
        self.when = when  # supervisor.ticks_ms() time
        self.steps = steps


class Controls:
    def __init__(self, keys, knob, stick, read_stick, knob_reversed, now):
        self._events = keys.events
        self._knob = knob
        self._knob_sign = -1 if knob_reversed else 1
        self._position = knob.position
        self._knob_read_at = now
        self._knob_ready_at = now
        self._stick = stick
        self._read_stick = read_stick
        self._polled_at = now
        # A key held at start is seen by the first scan, before this line.
        self._events.clear()

    def poll(self, now):
        """Returns the events since the last call, or None if some were lost."""
        if self._events.overflowed:
            self._events.clear()
            self._polled_at = now
            return None

        found = []
        event = self._events.get()
        while event is not None:
            kind = "down" if event.pressed else "up"
            found.append(Event(NAMES[event.key_number], kind, event.timestamp))
            event = self._events.get()

        # The knob and stick carry no time of their own. They moved at some point
        # since they were last read, so the oldest possible time is used.
        since = self._polled_at
        self._polled_at = now

        if ticks.diff(now, self._knob_ready_at) >= 0:
            position = self._knob.position
            steps = (position - self._position) * self._knob_sign
            if steps:
                control = "kr" if steps > 0 else "kl"
                found.append(Event(control, "turn", self._knob_read_at, abs(steps)))
                self._position = position
            self._knob_read_at = now
            self._knob_ready_at = ticks.add(now, KNOB_BATCH_MS) if steps else now

        change = self._stick.update(*self._read_stick())
        if change is not None:
            found.append(Event(change[0], change[1], since))
        return found
