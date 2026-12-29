"""Fits text on the screen, and knows whether all of it is visible."""

SCALES = (3, 2)  # times the built-in font. Smaller than 2 is hard to read
MORE = "... see the computer"


def printable(text):
    """Writes out every character that could be invisible or mistaken."""
    return "".join(c if " " <= c <= "~" else "\\u%04x" % ord(c) for c in text)


def wrap(text, columns):
    """Cuts text into rows without dropping anything, after a space if possible."""
    rows = []
    while len(text) > columns:
        cut = text.rfind(" ", 0, columns) + 1
        if cut <= columns // 2:
            cut = columns
        rows.append(text[:cut])
        text = text[cut:]
    rows.append(text)
    return rows


class Page:
    """Rows of text at one size. complete is False if some did not fit."""

    def __init__(self, scale, rows, header_rows, complete=True):
        self.scale = scale
        self.rows = rows
        self.header_rows = header_rows
        self.complete = complete


def fit(lines, width, height, font_width, font_height):
    """Lays out the lines in the largest size that shows all of them.

    The companion sends lines that are already cut to 20 characters, so a size
    that leaves them as they are comes first.
    """
    lines = [printable(line) for line in lines]
    for scale in SCALES:
        columns = width // (font_width * scale)
        room = height // (font_height * scale)
        if len(lines) <= room and all(len(line) <= columns for line in lines):
            return Page(scale, lines, min(1, len(lines)))
    header = wrap(lines[0], columns)
    rows = header + [row for line in lines[1:] for row in wrap(line, columns)]
    if len(rows) <= room:
        return Page(scale, rows, len(header))
    rows = rows[: room - 1] + [MORE[:columns]]
    return Page(scale, rows, min(len(header), room - 1), False)
