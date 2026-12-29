"""Arithmetic for supervisor.ticks_ms(), which wraps around at 2**29 ms.

Two times can only be compared if they are less than three days apart.
"""

_PERIOD = 1 << 29
_HALF = 1 << 28


def add(ticks, ms):
    return (ticks + ms) % _PERIOD


def diff(later, earlier):
    """Milliseconds from earlier to later. Negative if the order is reversed."""
    return (later - earlier + _HALF) % _PERIOD - _HALF
