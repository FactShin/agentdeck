"""What the pad types while the companion is not running."""

from agentdeck import keynames, ticks

STALE_MS = 500  # an older press is not typed, for example after a hang
MAX_STEPS = 10  # knob steps typed at once
_HOWS = ("tap", "hold", "while_held")


class Plain:
    def __init__(self, actions, hold_ms, typist):
        self._actions = {}
        for control, action in actions.items():
            for how in action:
                if how not in _HOWS:
                    raise ValueError('config.py: PLAIN "' + control + '" has "' + how + '", use tap, hold or while_held')
            self._actions[control] = {how: keynames.codes(action[how]) for how in action}
        self._hold_ms = hold_ms
        self._typist = typist
        self._waiting = {}  # control -> when it went down, while tap or hold is open

    def down(self, control, when, now):
        action = self._actions.get(control)
        if action is None or ticks.diff(now, when) > STALE_MS:
            return
        if "while_held" in action:
            self._typist.hold(control, action["while_held"])
        elif "hold" in action:
            self._waiting[control] = when
        elif "tap" in action:
            self._typist.tap(action["tap"])

    def up(self, control, when, now):
        since = self._waiting.pop(control, None)
        if since is None or ticks.diff(now, when) > STALE_MS:
            return
        action = self._actions[control]
        how = "hold" if ticks.diff(when, since) >= self._hold_ms else "tap"
        if how in action:
            self._typist.tap(action[how])

    def turn(self, control, steps, when, now):
        action = self._actions.get(control)
        if action is None or "tap" not in action or ticks.diff(now, when) > STALE_MS:
            return
        for _ in range(min(steps, MAX_STEPS)):
            self._typist.tap(action["tap"])

    def tick(self, now):
        """Types the hold action as soon as a press is long enough."""
        for control in list(self._waiting):
            if ticks.diff(now, self._waiting[control]) >= self._hold_ms:
                del self._waiting[control]
                self._typist.tap(self._actions[control]["hold"])

    def forget(self):
        """Drops presses that have not typed anything yet."""
        self._waiting.clear()
