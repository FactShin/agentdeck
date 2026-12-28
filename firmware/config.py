# Settings for your pad. This is the only file you need to edit.
#
# Save it and the pad restarts with the new settings. After changing LOCKED,
# unplug the pad and plug it in again.
#
# If something here has a mistake, the first light blinks red and the console
# says what is wrong.

import board

# ---------------------------------------------------------------- pins ---
# GP numbers are printed on the back of the Pico 2 and are not the same as
# the pin numbers 1 to 40. Every key and both clicks go from their pin to GND.

AGENT_KEYS = (board.GP2, board.GP3, board.GP4, board.GP5, board.GP6, board.GP7)
COMMAND_KEYS = (board.GP8, board.GP9, board.GP10, board.GP11, board.GP12, board.GP13)

KNOB_A = board.GP14  # A and B have to be neighbours, such as GP14 and GP15
KNOB_B = board.GP15
KNOB_CLICK = board.GP16

STICK_CLICK = board.GP17
STICK_X = board.GP26  # only GP26, GP27 and GP28 can read a stick
STICK_Y = board.GP27  # power the stick from 3V3, never from 5 V

LED_DATA = board.GP22

# The optional screen: a 2 inch 240 x 320 ST7789 on SPI.
SCREEN_CLOCK = board.GP18
SCREEN_DATA = board.GP19
SCREEN_SELECT = board.GP20
SCREEN_COMMAND = board.GP21  # often marked DC
SCREEN_RESET = board.GP0
SCREEN_BACKLIGHT = board.GP1  # often marked BL

# ------------------------------------------------------------ security ---
# True hides the pad's drive and console, so programs on the computer cannot
# change what the pad does. To get them back, hold the knob down while you
# plug the pad in. The top of boot.py says what to do if that does not work.
LOCKED = False

# -------------------------------------------------------------- lights ---
LED_COUNT = 6

# Which agent key each light belongs to, starting at the light nearest the
# Pico. With two lights per key write (1, 1, 2, 2, ...). 0 keeps a light off.
LED_ORDER = (1, 2, 3, 4, 5, 6)

# The order the lights expect their colors in. Try "RGB" if red and green are
# swapped.
LED_COLOR_ORDER = "GRB"

# From 0.0 to 1.0. Anything above the safe limit for USB power is lowered to
# that limit: about 0.15 for 6 lights, less with more lights or a screen.
BRIGHTNESS = 0.15

# Used until the companion sends its own colors.
COLORS = {
    "idle": "#ffffff",
    "working": "#0050ff",
    "waiting": "#ff8c00",
    "done": "#00c83c",
    "error": "#ff0000",
}

# True gives a very dim glow every 8 seconds while the companion is not
# running, so you can see that the pad is alive.
STANDBY_GLOW = False

# ------------------------------------------------------ knob and stick ---
# If the knob needs two clicks for one step, use 2 here.
KNOB_DIVISOR = 4
KNOB_REVERSED = False

STICK_X_REVERSED = False
STICK_Y_REVERSED = False
# How far to push before it counts, from 0.2 to 0.9 of the way.
STICK_DEADZONE = 0.5

# -------------------------------------------------------------- screen ---
# Needs two libraries: adafruit_st7789 and adafruit_display_text.
SCREEN = False
# 0 or 180 for a screen standing up, 90 or 270 for one lying on its side. Lying
# down it holds 10 rows instead of 13, so fewer requests fit on it.
SCREEN_ROTATION = 0
# What the screen draws at full brightness, in mA. 46 is the maximum Waveshare
# gives for its 2 inch LCD Module. Look this up for yours: some draw 80 or more.
SCREEN_MA = 46

# ----------------------------------------------- without the companion ---
# What the controls type while the companion is not running. With the
# companion running, its own settings are used instead.
#
#   tap         when you press it. If there is also a hold, when you let go
#   hold        when you keep it down for HOLD_MS
#   while_held  stays pressed for as long as you hold it
#
# Key names: A to Z, 0 to 9, F1 to F24, Enter, Escape, Tab, Space, Backspace,
# Delete, Insert, Home, End, PageUp, PageDown, Up, Down, Left, Right, Minus,
# Equal. Join them with + after Ctrl, Shift, Alt or Win (Cmd on a Mac).
#
# Command keys 2, 3 and 4 need the companion, so they do nothing here.
PLAIN = {
    "c1": {"tap": "Shift+Up", "hold": "Shift+Down"},
    "c5": {"while_held": "F13"},
    "c6": {"tap": "Enter"},
    "kl": {"tap": "PageUp"},  # knob left
    "kr": {"tap": "PageDown"},  # knob right
    "kp": {"tap": "Enter"},  # knob click
    "ju": {"tap": "Shift+Tab"},  # stick up
    "jd": {"tap": "Escape"},  # stick down
    "jl": {"tap": "Ctrl+Home"},  # stick left
    "jr": {"tap": "Ctrl+End"},  # stick right
}
HOLD_MS = 600

# -------------------------------------------------------------- safety ---
# Restarts the pad if it hangs for 8 seconds, so a key can never stay down.
WATCHDOG = True
