"""Turns "Shift+Up" into USB keyboard codes, using the names in agentdeck.toml."""

_MODIFIERS = {"ctrl": 0xE0, "shift": 0xE1, "alt": 0xE2, "win": 0xE3, "cmd": 0xE3}

_KEYS = {
    "enter": 0x28,
    "escape": 0x29,
    "backspace": 0x2A,
    "tab": 0x2B,
    "space": 0x2C,
    "minus": 0x2D,
    "equal": 0x2E,
    "insert": 0x49,
    "home": 0x4A,
    "pageup": 0x4B,
    "delete": 0x4C,
    "end": 0x4D,
    "pagedown": 0x4E,
    "right": 0x4F,
    "left": 0x50,
    "down": 0x51,
    "up": 0x52,
}
_KEYS.update({chr(97 + i): 0x04 + i for i in range(26)})
_KEYS.update({"1234567890"[i]: 0x1E + i for i in range(10)})
_KEYS.update({"f" + str(1 + i): 0x3A + i for i in range(12)})
_KEYS.update({"f" + str(13 + i): 0x68 + i for i in range(12)})


def codes(chord):
    """The codes for a key combination, modifiers first."""
    names = chord.lower().split("+")
    result = []
    for name in names[:-1]:
        if name not in _MODIFIERS:
            raise ValueError('config.py: "' + name + '" in "' + chord + '" is not Ctrl, Shift, Alt, Win or Cmd')
        result.append(_MODIFIERS[name])
    if names[-1] not in _KEYS:
        raise ValueError('config.py: there is no key called "' + names[-1] + '" in "' + chord + '"')
    result.append(_KEYS[names[-1]])
    return result
