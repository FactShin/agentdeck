"""Joins the controls, the companion, the keyboard, the lights and the screen."""

from agentdeck import lights, ticks
from agentdeck.link import is_tag

# Who a pressed control belongs to. A press that was made before the companion
# came or went belongs to nobody, and only lets go of what it holds.
_PLAIN = "plain"
_LINK = "link"

RENDER_MS = 33
MAX_TEXT_LINES = 32
_TAG_KEPT_MS = 10000
_WELCOME_WAIT_MS = 3000


class Tags:
    """The request tag that was showing at a given moment."""

    def __init__(self):
        self._changes = [(None, "")]  # (since, tag), newest last. None is long ago

    def set(self, tag, now):
        if tag != self._changes[-1][1]:
            self._changes.append((now, tag))

    def at(self, when):
        for since, tag in reversed(self._changes):
            if since is None or ticks.diff(when, since) >= 0:
                return tag
        return ""

    def expire(self, now):
        """Forgets old changes, before their times can wrap around."""
        while len(self._changes) > 1 and self._is_old(self._changes[1], now):
            self._changes.pop(0)
        if self._is_old(self._changes[0], now):
            self._changes[0] = (None, self._changes[0][1])

    def _is_old(self, change, now):
        return change[0] is not None and ticks.diff(now, change[0]) > _TAG_KEPT_MS


class Pad:
    def __init__(self, controls, link, typist, plain, strip, screen, colors, glow, clock):
        self._controls = controls
        self._link = link
        self._typist = typist
        self._plain = plain
        self._strip = strip
        self._screen = screen
        self._colors = colors
        self._glow = glow
        self._clock = clock
        self._presses = {}  # control -> _PLAIN, _LINK or None
        self._joined = False
        self._paused_at = None  # when the pad ended a working connection itself
        self._tags = Tags()
        self._rendered_at = ticks.add(clock(), -RENDER_MS)
        self._reset_view()

    def step(self):
        """One pass of the main loop.

        The controls come first. A press counts for what the pad was showing
        when it was made, not for a message read just after it.
        """
        now = self._clock()
        if self._paused_at is not None and ticks.diff(now, self._paused_at) > _WELCOME_WAIT_MS:
            self._paused_at = None
        self._take_controls(now)
        self._take_messages(now)
        if self._linked() and not self._link.alive(now):
            self._leave(now)
        self._typist.tick(now)
        self._plain.tick(now)
        self._draw_text()
        self._link.send(self._clock())
        self._draw_lights(self._clock())
        self._tags.expire(now)

    def close(self):
        """Lets go of every key and turns everything off."""
        try:
            self._typist.close()
        finally:
            self._strip.show([lights.BLACK] * 6, self._clock())
            if self._screen is not None:
                self._screen.off()

    # ------------------------------------------------------------ controls

    def _linked(self):
        return self._link.nonce is not None

    def _take_controls(self, now):
        events = self._controls.poll(now)
        if events is None:
            self._start_over(now)
            return
        for event in events:
            if not self._handle(event, now):
                self._start_over(now)
                return

    def _handle(self, event, now):
        """Returns False if there was no room to report the event."""
        control = event.control
        if self._paused_at is not None and event.kind != "up":
            return True  # belongs to nobody
        if event.kind == "turn":
            if self._linked():
                return self._report(event)
            self._plain.turn(control, event.steps, event.when, now)
        elif event.kind == "down":
            if self._linked():
                self._presses[control] = _LINK
                return self._report(event)
            self._presses[control] = _PLAIN
            self._plain.down(control, event.when, now)
        else:
            owner = self._presses.pop(control, None)
            self._typist.release(control)
            if owner == _LINK:
                return self._report(event)
            if owner == _PLAIN:
                self._plain.up(control, event.when, now)
        return True

    def _report(self, event):
        tag = self._tags.at(event.when)
        return self._link.add(event.control, event.kind, event.when, tag, event.steps)

    def _start_over(self, now):
        """Something went wrong here, so nothing that is held can be trusted.

        The companion may be fine and answer the next hello. Until then the pad
        does not fall back to plain mode, where a press could type Enter.
        """
        self._disown()
        self._typist.release_all()
        if self._linked():
            self._leave(now)
            self._paused_at = now

    def _disown(self):
        for control in self._presses:
            self._presses[control] = None
        self._plain.forget()

    # ----------------------------------------------------------- companion

    def _take_messages(self, now):
        for message in self._link.messages(now):
            kind = message.get("t")
            if kind == "welcome":
                self._join()
            elif kind == "bye":
                self._leave(now)
            elif kind == "st":
                self._show_state(message)
            elif kind == "pal":
                self._set_colors(message)
            elif kind == "key":
                self._type(message)
            elif kind == "txt":
                self._take_text(message)
            elif kind == "show":
                self._show_text(message)
            elif kind == "nope":
                self._show_nope(message)

    def _join(self):
        """A companion took over. Keys held by plain mode stay until let go."""
        self._disown()
        if self._joined:  # it replaces another one, whose keys end with it
            self._typist.release_all()
        self._reset_view()
        self._joined = True
        self._paused_at = None

    def _leave(self, now):
        self._joined = False
        self._link.drop(now)
        self._disown()
        self._typist.release_all()
        self._reset_view()
        if self._screen is not None:
            self._screen.off()

    def _reset_view(self):
        self._view = lights.View(self._colors)
        self._request = ""  # the tag in the last st message
        self._on_screen = ""  # the tag the pad's screen shows
        self._text = {}
        self._text_damaged = self._link.damaged
        self._damaged_tag = None
        self._waiting_text = None  # the tag of a show message not drawn yet
        self._tags.set("", self._clock())

    def _show_state(self, message):
        states = message.get("k")
        if not isinstance(states, str) or len(states) != 6:
            return
        makers = message.get("m")
        selected = message.get("sel")
        request = message.get("r")
        self._view.states = "".join(s if s in lights.STATES else "-" for s in states)
        self._view.makers = makers if isinstance(makers, str) and len(makers) == 6 else "------"
        self._view.selected = selected if _is_int(selected, 0, 6) else 0
        self._request = request if is_tag(request) else ""
        self._update_tag()

    def _update_tag(self):
        # While the pad's own screen still shows another request, it is not
        # clear which one a press is meant for. Then it is for neither.
        clash = self._on_screen not in ("", self._request)
        self._tags.set("" if clash else self._request, self._clock())

    def _set_colors(self, message):
        colors = dict(self._view.colors)
        for state in colors:
            color = lights.parse_color(message.get(state))
            if color is not None:
                colors[state] = color
        self._view.colors = colors

    def _type(self, message):
        if message.get("e") == "release":  # a prompt appeared that it could answer
            if isinstance(message.get("c"), str):
                self._typist.release(message["c"])
            return
        codes = message.get("k")
        if not _are_codes(codes):
            return
        if message.get("e") == "tap":
            self._typist.tap(codes)
        elif message.get("e") == "hold":
            # If the control was let go in the meantime, nothing would ever
            # release the keys again.
            control = message.get("c")
            if isinstance(control, str) and self._presses.get(control) == _LINK:
                self._typist.hold(control, codes)

    def _show_nope(self, message):
        if _is_int(message.get("k"), 0, 6):
            self._view.nope = (message["k"], self._clock())

    # -------------------------------------------------------------- screen

    def _take_text(self, message):
        line = message.get("l")
        text = message.get("x")
        if _is_int(line, 0, MAX_TEXT_LINES - 1) and isinstance(text, str):
            self._text[line] = text
        else:
            self._text_damaged = -1

    def _show_text(self, message):
        tag = message.get("r")
        tag = tag if is_tag(tag) else ""
        if self._text_damaged != self._link.damaged:
            self._damaged_tag = tag
            self._text_damaged = self._link.damaged
        self._waiting_text = tag

    def _draw_text(self):
        if self._waiting_text is None:
            return
        tag, self._waiting_text = self._waiting_text, None
        if self._screen is None:
            return
        last = max([line for line in self._text if self._text[line]] + [-1])
        rows = [self._text.get(line, "") for line in range(last + 1)]
        if not rows:
            self._screen.off()
            self._on_screen = ""
            self._update_tag()
            return
        color = self._view.colors["a"] if tag else None
        try:
            complete = self._screen.draw(rows, color)
        except Exception as error:
            print("The screen stopped working:", error)
            # Dark, so that no old request stays readable. The object is kept,
            # because the pin of a freed one floats, and many screens then
            # light up again.
            self._screen.off()
            self._dark_screen, self._screen = self._screen, None
            self._link.screen = False
            self._start_over(self._clock())  # the next hello says there is no screen
            return
        self._on_screen = tag
        self._update_tag()
        if tag and complete and tag != self._damaged_tag:
            self._link.shown(tag)

    # -------------------------------------------------------------- lights

    def _draw_lights(self, now):
        if ticks.diff(now, self._rendered_at) < RENDER_MS:
            return
        self._rendered_at = now
        if self._linked():
            if self._view.nope and ticks.diff(now, self._view.nope[1]) > 1000:
                self._view.nope = None
            colors = lights.render(self._view, now)
        else:
            colors = lights.render_standby(self._glow, now)
        self._strip.show(colors, now)


def _is_int(value, low, high):
    return type(value) is int and low <= value <= high


def _are_codes(value):
    """True for a list of USB keyboard codes: keys, or modifiers from 0xE0."""
    return (
        isinstance(value, list)
        and 1 <= len(value) <= 8
        and all(_is_int(code, 0x04, 0xDD) or _is_int(code, 0xE0, 0xE7) for code in value)
    )
