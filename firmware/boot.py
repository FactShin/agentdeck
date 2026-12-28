# Sets up USB. The Pico runs this once, each time it is plugged in.
#
# Locked out? There are always two ways back in:
#
#   1. Hold the knob down while you plug the pad in. That ignores LOCKED once.
#   2. If the knob is broken: plug the pad in, and within the first second,
#      while the small light on the Pico blinks, press the BOOTSEL button. That
#      is safe mode, which skips this file, so the CIRCUITPY drive comes back.
#      Set LOCKED = False in config.py, then unplug the pad and plug it in.
#      Do not hold BOOTSEL while plugging in. That is for installing
#      CircuitPython itself.
#
# Nothing in here may stop the file halfway, so every step stands on its own.

import time

import supervisor
import usb_cdc
import usb_midi

NAME = "agentdeck"


def attempt(step, *args, **kwargs):
    """Runs one step and reports whether it worked. The text goes to boot_out.txt."""
    try:
        step(*args, **kwargs)
        return True
    except Exception as error:
        print("boot.py:", error)
        return False


def wants_lock():
    """True only if config.py asks for it and the knob is not held down."""
    try:
        import config

        if config.LOCKED is not True:
            return False

        import digitalio

        knob = digitalio.DigitalInOut(config.KNOB_CLICK)
        try:
            knob.switch_to_input(pull=digitalio.Pull.UP)
            time.sleep(0.002)  # the pull-up needs a moment
            return knob.value  # low means held down
        finally:
            knob.deinit()
    except Exception as error:
        print("config.py has a mistake, so the pad starts unlocked:", error)
        return False


def hide_drive_and_console():
    import storage

    storage.disable_usb_drive()
    usb_cdc.enable(console=False, data=True)


attempt(usb_midi.disable)
attempt(usb_cdc.enable, console=True, data=True)
attempt(supervisor.set_usb_identification, manufacturer=NAME, product=NAME)
# The part before the name is what other CircuitPython tools look for.
attempt(
    usb_cdc.set_names,
    console_control_interface_name="CircuitPython CDC " + NAME,
    console_data_interface_name="CircuitPython CDC " + NAME,
    data_control_interface_name="CircuitPython CDC2 " + NAME,
    data_data_interface_name="CircuitPython CDC2 " + NAME,
)
if wants_lock():
    attempt(hide_drive_and_console)
