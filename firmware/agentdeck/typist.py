"""Types keys on the computer, and never leaves one held down by mistake.

Sending can fail or be slow: CircuitPython waits up to 2 seconds for the
computer, then raises OSError. If the computer is asleep it drops the report
without an error instead. In both cases the wanted state is sent again later.
"""

from agentdeck import ticks

RETRY_MS = 2000
_DROPPED_MS = 1000  # a send that took this long was probably dropped


class Typist:
    def __init__(self, make_keyboard, usb_ready, clock, feed):
        self._make_keyboard = make_keyboard
        self._usb_ready = usb_ready
        self._clock = clock
        self._feed = feed  # the watchdog, because one send can take 2 seconds
        self._keyboard = None
        self._held = {}  # control -> the codes it keeps down
        self._sent = []  # what the keyboard object last put in a report
        # True at start, so keys left down by an earlier run are let go.
        self._unsent = True
        self._retry_at = clock()

    def tap(self, codes):
        """Presses the codes together and lets them go."""
        if self._ready():
            self._sync(self._held_codes() + codes)
            self._sync(self._held_codes())

    def hold(self, control, codes):
        """Keeps the codes down until release(control)."""
        if self._ready():
            self._held[control] = codes
            self._sync(self._held_codes())

    def release(self, control):
        if self._held.pop(control, None) is not None:
            self._let_go()

    def release_all(self):
        if self._held:
            self._held.clear()
            self._let_go()

    def close(self):
        """Lets go of every key, whatever was going on.

        A reload or Ctrl-C can land between pressing and letting go. Then the
        lists here no longer match what the computer sees, so this doesn't look
        at them. It has to be the library's release_all(), because release()
        without codes sends the last report again, with the key still in it.
        """
        self._held.clear()
        self._sent = []
        if self._keyboard is not None and self._usb_ready():
            self._send(self._keyboard.release_all, ())

    def tick(self, now):
        """Finishes what could not be sent before. Call this often."""
        if not self._usb_ready():
            # The computer is asleep or gone. Start clean when it is back.
            self._held.clear()
            self._unsent = True
            self._retry_at = now
        elif self._unsent and ticks.diff(now, self._retry_at) >= 0 and self._ready():
            self._sync(self._held_codes())

    def _let_go(self):
        self._unsent = True
        if self._ready():
            self._sync(self._held_codes())

    def _ready(self):
        if not self._usb_ready():
            return False
        if self._keyboard is None:
            # Not made earlier, because this waits for a computer.
            try:
                self._keyboard = self._make_keyboard()
            except OSError:
                return False
        return True

    def _held_codes(self):
        codes = []
        for held in self._held.values():
            codes += [code for code in held if code not in codes]
        return codes

    def _sync(self, wanted):
        """Makes the computer see exactly these codes as pressed."""
        gone = [code for code in self._sent if code not in wanted]
        new = [code for code in wanted if code not in self._sent]
        self._sent = list(wanted)
        if gone or (self._unsent and not new):
            self._send(self._keyboard.release, gone)
        if new:
            self._send(self._keyboard.press, new)

    def _send(self, action, codes):
        # Every report holds the full state, so a later one makes up for this.
        self._feed()
        started = self._clock()
        try:
            action(*codes)
            self._unsent = ticks.diff(self._clock(), started) >= _DROPPED_MS
        except OSError:
            self._unsent = True
        self._retry_at = ticks.add(self._clock(), RETRY_MS)
        self._feed()
