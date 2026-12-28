"""Turns stick readings into one down and one up for each push."""

_FULL = 65535
_MIDDLE = 32768
_LET_GO = 0.6  # a push ends at this part of the distance that started it


def centre(samples):
    """The rest position of one axis.

    A stick at rest reads close to the middle. Anything else means it was
    pushed, or is not connected, while it was measured.
    """
    average = sum(samples) // len(samples)
    if abs(average - _MIDDLE) > _FULL * 0.2:
        return _MIDDLE
    return average


class Stick:
    def __init__(self, centre_x, centre_y, deadzone, x_reversed=False, y_reversed=False):
        self._centre_x = centre_x
        self._centre_y = centre_y
        self._x_sign = -1 if x_reversed else 1
        self._y_sign = -1 if y_reversed else 1
        self._push = max(0.2, min(0.9, deadzone))
        self._pushed = None
        # A stick held over at start has to come back before it counts.
        self._ready = False

    def update(self, raw_x, raw_y):
        """Returns (control, "down" or "up"), or None if nothing changed."""
        x = self._x_sign * _travel(raw_x, self._centre_x)
        y = self._y_sign * _travel(raw_y, self._centre_y)
        distance = max(abs(x), abs(y))

        if distance < self._push * _LET_GO:
            self._ready = True
            if self._pushed is not None:
                control, self._pushed = self._pushed, None
                return control, "up"
        elif distance >= self._push and self._ready:
            self._ready = False
            if abs(x) > abs(y):
                self._pushed = "jr" if x > 0 else "jl"
            else:
                self._pushed = "ju" if y > 0 else "jd"
            return self._pushed, "down"
        return None


def _travel(raw, middle):
    """How far from the middle, from -1.0 to 1.0, equal in both directions."""
    offset = raw - middle
    return offset / ((_FULL - middle) if offset > 0 else middle)
