# Turns the lights off, then starts the pad.

import board
import digitalio
import neopixel_write

# The lights may still show an old state, so they go dark before anything that
# takes time or could fail.
led_pin = board.GP22
try:
    from config import LED_DATA as led_pin
except Exception:
    pass  # reported below, where config is needed
leds = digitalio.DigitalInOut(led_pin)
leds.switch_to_output(False)
BLACK = bytes(3 * 64)  # more lights than any pad has, which does no harm
neopixel_write.neopixel_write(leds, BLACK)


def show_stopped(error):
    """Explains the problem on the console and blinks the first light red."""
    import time
    import traceback

    traceback.print_exception(error)
    print("agentdeck stopped because of the error above.")
    print("If it names config.py or a setting, correct that file and save it.")
    while True:
        # One light at a tenth of full red draws about 2 mA.
        neopixel_write.neopixel_write(leds, bytes((0, 24, 0)) + BLACK)
        time.sleep(0.3)
        neopixel_write.neopixel_write(leds, BLACK)
        time.sleep(1.2)


try:
    from agentdeck import main

    main.run(leds)
except Exception as error:
    show_stopped(error)
