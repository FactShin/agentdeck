<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/hero-dark.svg">
  <img src="docs/art/hero-light.svg" width="100%" alt="agentdeck: a desk pad with a knob, a thumb stick, six lit agent keys and six ivory command keys. Rings of light rise from the agent keys in white, blue, amber, green and red.">
</picture>

# agentdeck

**A small USB pad for your desk that shows what your coding agents are doing, and lets you answer them with a real key.**

Each Claude Code or Codex session gets its own lit key. Blue means it's working, amber means it needs you, green means it's done. When one asks for permission, you see what it wants to do and press **Approve** or **Decline**. Only that session is answered.

You can build it from this page with a Raspberry Pi Pico 2, twelve switches, a knob, a stick and six lights.

> [!IMPORTANT]
> **Nobody has built this in hardware yet.** The software was tried with the real Claude Code and Codex on Windows and a simulated pad. The wiring comes from data sheets and has not been tested on a real board. [What has been tested](#what-has-been-tested) has the full list.

**On this page:** [What it does](#what-it-does) · [Parts](#parts) · [Pin map](#pin-map) · [Wiring](#wiring) · [Flash the board](#flash-the-board) · [Test each part](#test-each-part) · [Install the companion](#install-the-companion) · [Add the hooks](#add-the-hooks) · [Remap it](#remap-it) · [Other computers](#other-computers) · [Problems and fixes](#problems-and-fixes) · [Remove it](#remove-it)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/rule-dark.svg">
  <img src="docs/art/rule-light.svg" width="100%" alt="">
</picture>

## What it does

### Every session has a light

<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/states-dark.svg">
  <img src="docs/art/states-light.svg" width="520" alt="Nine keys that show what each light means. The table below says the same in words.">
</picture>
</p>

| Light | Meaning |
|---|---|
| Off | No session on this key |
| White | Idle, ready for a new prompt |
| Blue | Working |
| Amber | Needs you. The pad can answer it |
| Amber, slow blink | Needs an answer at the computer |
| Green | Finished, and you haven't looked yet |
| Red | The turn failed |

The selected key pulses in its own color. A Codex key goes dark for a moment every four seconds, and a Claude Code key doesn't, so you can tell them apart.

With more than six sessions, each keeps its key. One that needs you takes the key of the session that has been idle longest. The selected session, and any that are working or waiting, never lose theirs.

### One press settles one request

<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/approval-dark.svg">
  <img src="docs/art/approval-light.svg" width="520" alt="An approval in three steps. 1: agent key 2 turns amber and a card shows the command npm test. 2: you press Approve. 3: key 2 turns blue and that session goes on.">
</picture>
</p>

1. The key turns amber. Tap it, and a card on your screen shows the request.
2. Press **Approve** or **Decline**. Or hold **Decline** to answer at the computer instead.
3. That session goes on, and the others keep waiting.

> [!WARNING]
> **A command is shown in full. A file change is not.** For an edit, the card names the file and says how many lines change, but it doesn't show the new text. To read the change first, hold **Decline** and answer at the computer.

If the pad is unplugged, the companion is stopped, or you don't answer in time, the agent shows its normal prompt. A failure never counts as a yes.

### How a question reaches your finger

<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/journey-dark.svg">
  <img src="docs/art/journey-light.svg" width="520" alt="A message travels from the agent to agentdeck-hook, then to the agentdeck companion, then over USB to the pad. The answer goes back the same way.">
</picture>
</p>

- **`agentdeck-hook`** is started by Claude Code or Codex at each step. It passes the event on, and for a permission request it waits for your answer.
- **`agentdeck`** is the companion. It runs on your computer, decides which key lights up, and shows the card.
- **The pad** reads the keys and drives the lights. It talks to the companion over USB.

### The controls

<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/layout-dark.svg">
  <img src="docs/art/layout-light.svg" width="520" alt="The pad from above. Row 1: knob, A1, A2, stick. Row 2: A3 to A6. Row 3: C1 effort, C2 approve, C3 decline, C4 new. Row 4: an empty place, C5 hold to talk at double width, C6 enter.">
</picture>
</p>

| Control | Tap | Hold |
|---|---|---|
| A1 to A6 | Select that session. Double press: bring its window to the front | Take the session off the pad |
| C1 Effort | Raise the reasoning effort | Lower it |
| C2 Approve | Allow the request you can see | |
| C3 Decline | Refuse it | Answer at the computer |
| C4 New | Open a new session in the same folder | |
| C5 Talk | | Holds F13. Set that as push to talk in your dictation app |
| C6 Enter | Enter | |
| Knob | Turn: page up and down. Click: Enter | |
| Stick | Up: Shift+Tab. Down: Escape. Left and right: Ctrl+Home and Ctrl+End | |

You can [change all of them](#remap-it).

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/rule-dark.svg">
  <img src="docs/art/rule-light.svg" width="100%" alt="">
</picture>

## Parts

| Part | Quantity | What it's for |
|---|---|---|
| Raspberry Pi Pico 2, the plain one without W | 1 | Runs the pad |
| MX style switch with a clear housing | 6 | Agent keys. The clear housing lets the light through |
| MX style switch, any kind | 6 | Command keys |
| Clear or translucent keycap, 1u | 6 | Agent keys |
| Keycap, 1u | 5 | C1, C2, C3, C4 and C6 |
| Keycap, 2u | 1 | C5. A 2u stabilizer keeps it from tilting |
| EC11 rotary encoder with push click, and a knob | 1 | The knob |
| Analog stick module, KY-023 type | 1 | The stick |
| WS2812B light, single, on a small board | 6 | One under each agent key |
| 74AHCT125, DIP-14 | 1 | Raises the light signal from 3.3 V to 5 V |
| Resistor, 330 Ω | 1 | In the data line, protects the first light |
| Resistor, 4.7 kΩ | 1 | Keeps the light signal quiet while the Pico starts |
| Capacitor, 100 nF ceramic | 7 | One at each light and one at the 74AHCT125 |
| Capacitor, 4.7 µF, 10 V or more | 1 | Steadies the 5 V for the lights |
| Micro-USB cable that carries data | 1 | Power and data |
| Plate, 1.5 mm thick, about 85 x 85 mm | 1 | Holds the switches |
| Small perfboard | 1 | For the 74AHCT125 and its parts |
| Thin wire, solder | | |

You also need a soldering iron and a multimeter.

- **Buy the AHCT type.** A 74AHC125, without the T, does not accept the Pico's 3.3 V signal reliably.
- **Don't add a big capacitor.** Many guides put 470 µF or more on the lights. USB allows a device 10 µF at most, and this pad gets its power from USB. All the capacitors here add up to about 5.4 µF.
- **Your lights may already have their 100 nF capacitor.** If there's a tiny part next to the LED on its board, leave out the extra one.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/rule-dark.svg">
  <img src="docs/art/rule-light.svg" width="100%" alt="">
</picture>

## Pin map

<!-- pins: checked against firmware/config.py by go test ./tools/art -->

| Part | GP number | Pin on the board | Other side |
|---|---|---|---|
| A1 | GP2 | 4 | GND |
| A2 | GP3 | 5 | GND |
| A3 | GP4 | 6 | GND |
| A4 | GP5 | 7 | GND |
| A5 | GP6 | 9 | GND |
| A6 | GP7 | 10 | GND |
| C1 | GP8 | 11 | GND |
| C2 | GP9 | 12 | GND |
| C3 | GP10 | 14 | GND |
| C4 | GP11 | 15 | GND |
| C5 | GP12 | 16 | GND |
| C6 | GP13 | 17 | GND |
| knob A | GP14 | 19 | |
| knob B | GP15 | 20 | |
| knob click | GP16 | 21 | GND |
| stick click | GP17 | 22 | |
| stick X | GP26 | 31 | |
| stick Y | GP27 | 32 | |
| LED data | GP22 | 29 | |
| screen CLK | GP18 | 24 | |
| screen DIN | GP19 | 25 | |
| screen CS | GP20 | 26 | |
| screen DC | GP21 | 27 | |
| screen RST | GP0 | 1 | |
| screen BL | GP1 | 2 | |

<!-- pins end -->

- **Power:** 5 V for the lights comes from VBUS, pin 40. The stick and the screen get 3.3 V from 3V3, pin 36.
- **GND** is on pins 3, 8, 13, 18, 23, 28, 33 and 38. They are all connected, so use whichever is close.
- **The screen is optional.** Without one, leave its six pins empty.
- **To use other pins,** change them in [`firmware/config.py`](firmware/config.py). A and B of the knob need two GP numbers in a row, and the stick needs two of GP26, GP27 and GP28.

## Wiring

<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/wiring-dark.svg">
  <img src="docs/art/wiring-light.svg" width="680" alt="Wiring of the whole pad with every wire at its pin. The pin map above lists the same connections. The LED data goes from GP22 through the 74AHCT125 and a 330 ohm resistor to the lights.">
</picture>
</p>

Do it in this order. Keep the USB cable unplugged while you solder.

1. Cut the plate and click the switches in.
2. Wire the keys, the knob and the stick.
3. [Flash the board](#flash-the-board) and [test](#test-each-part) those parts.
4. Unplug it and wire the lights.
5. Check for shorts, plug it in, and test the lights.

### 1. The plate

<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/plate-dark.svg">
  <img src="docs/art/plate-light.svg" width="520" alt="The plate from above in millimetres. Each switch needs a 14.0 mm square hole. Neighbouring keys are 19.05 mm apart, middle to middle. The knob needs a round 7 mm hole. C5 sits halfway between columns 2 and 3.">
</picture>
</p>

- Each switch needs a square hole of 14.0 mm. From the middle of one key to the next is 19.05 mm.
- The knob needs a round hole of 7 mm.
- Measure your stick for its hole. Its board is wider than one key, so mount it lower than the switches or give it more room.
- C5 is a double key. Its switch sits halfway between columns 2 and 3. A stabilizer needs extra holes, which are not in the drawing.

There is no case design yet.

### 2. The keys

<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/switch-dark.svg">
  <img src="docs/art/switch-light.svg" width="520" alt="The underside of a switch. One metal pin goes to the key's GP pin, for A1 that is GP2 on pin 4. The other goes to any GND pin.">
</picture>
</p>

Each switch has two metal pins. Connect one to the key's own GP pin and the other to GND. Either way round works. You can run one GND wire from switch to switch.

### 3. The knob

<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/knob-dark.svg">
  <img src="docs/art/knob-light.svg" width="520" alt="The EC11 encoder from the front. On the side with three pins, A goes to GP14 on pin 19, the middle pin C to GND, and B to GP15 on pin 20. On the side with two pins, D goes to GP16 on pin 21 and E to GND.">
</picture>
</p>

| Knob pin | Goes to |
|---|---|
| A | GP14, pin 19 |
| C, the middle one of three | GND |
| B | GP15, pin 20 |
| D, on the side with two pins | GP16, pin 21 |
| E, the other one of the two | GND |

### 4. The stick

<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/stick-dark.svg">
  <img src="docs/art/stick-light.svg" width="520" alt="The stick module. GND goes to GND on pin 33, the pin marked +5V to 3V3 on pin 36, VRx to GP26 on pin 31, VRy to GP27 on pin 32, and SW to GP17 on pin 22.">
</picture>
</p>

> [!WARNING]
> Connect the stick's pin marked **+5V** to **3V3, pin 36**. With 5 V there, the stick sends up to 5 V into the Pico and can destroy it.

| Stick pin | Goes to |
|---|---|
| GND | GND, pin 33 |
| +5V | 3V3, pin 36 |
| VRx | GP26, pin 31 |
| VRy | GP27, pin 32 |
| SW | GP17, pin 22 |

### 5. The lights

<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/stack-dark.svg">
  <img src="docs/art/stack-light.svg" width="520" alt="A lit key taken apart. From top to bottom: a clear keycap, a switch with a clear housing, the plate, and a WS2812B light under the switch that faces up.">
</picture>
</p>

Put one light under each agent key, facing up, below the small window in the switch.

<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/lights-dark.svg">
  <img src="docs/art/lights-light.svg" width="680" alt="The light chain: GP22, the 74AHCT125 with all its pins, the 330 ohm and 4.7 kilohm resistors, and the lights with their capacitors. The tables below list every connection.">
</picture>
</p>

**The 74AHCT125.** Pin 1 is at the top left when the notch is at the top.

| Chip pin | Goes to |
|---|---|
| 2 | GP22, pin 29. Also through 4.7 kΩ to GND |
| 3 | Through 330 Ω to DIN of the first light |
| 14, 13, 10, 4 | 5 V, which is VBUS, pin 40 |
| 7, 1, 5, 9, 12 | GND |
| 6, 8, 11 | Nothing. Leave them open |

Solder one 100 nF capacitor between pins 14 and 7, close to the chip.

**The lights.** The first one belongs under A1, the last one under A6.

| Pin on each light | Goes to |
|---|---|
| VDD, also marked 5V or + | 5 V |
| VSS, also marked GND | GND, pin 38 |
| DIN, also marked DI or IN | DOUT of the light before it. For the first light: the 330 Ω resistor |
| DOUT, also marked DO or OUT | DIN of the next light. On the last light: nothing |

- Solder one 100 nF capacitor across VDD and VSS of each light.
- Solder the 4.7 µF capacitor across 5 V and GND where the power reaches the first light. If one of its legs is marked with a minus, that leg goes to GND.
- Before you plug it in, measure between VBUS (pin 40) and GND. If your multimeter beeps, there's a short. Find it first.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/rule-dark.svg">
  <img src="docs/art/rule-light.svg" width="100%" alt="">
</picture>

## Flash the board

Get this repo first: press **Code** at the top of the page, then **Download ZIP**, and unpack it.

1. Download **CircuitPython 11** for the [Pico 2](https://circuitpython.org/board/raspberry_pi_pico2/). It's a `.uf2` file. The one for the Pico 2 W does not fit.
2. Hold the **BOOTSEL** button on the Pico while you plug it in, then let go. A drive named `RP2350` appears.
3. Copy the `.uf2` file onto that drive. The Pico restarts, and a drive named `CIRCUITPY` appears.
4. Download the [library bundle](https://circuitpython.org/libraries) for version 11 and unpack it. Copy its folder `lib/adafruit_hid` into the `lib` folder on `CIRCUITPY`.
5. From this repo's `firmware` folder, copy these to the top of `CIRCUITPY`, and replace what's there:
   - `boot.py`
   - `code.py`
   - `config.py`
   - the folder `agentdeck`
6. Unplug the pad and plug it in again. `boot.py` only runs then.

When you're done, `CIRCUITPY` looks like this:

```
CIRCUITPY
├── boot.py
├── code.py
├── config.py
├── agentdeck
└── lib
    └── adafruit_hid
```

## Test each part

The pad can check its own wiring, without any software on your computer. **Hold C6 while you plug it in.** The lights come on one after the other, first in red, then green, then blue. After that:

| Do this | You should see |
|---|---|
| Press A1 to A6 | That key's own light turns white |
| Press C1 to C6 | Lights 1 to 6 turn blue |
| Turn the knob | A green dot moves one light for each click |
| Click the knob | All lights turn green |
| Push the stick up, down, left, right | Light 1, 2, 3 or 4 turns purple |
| Click the stick | All lights turn purple |

No lights yet? The pad also prints the name of each control. To read it, open [code.circuitpython.org](https://code.circuitpython.org) in Chrome or Edge, choose **USB** and pick the pad. If it's listed twice, try one and then the other.

Unplug the pad to leave the test. Something wrong? See [Problems and fixes](#problems-and-fixes).

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/rule-dark.svg">
  <img src="docs/art/rule-light.svg" width="100%" alt="">
</picture>

## Install the companion

The computer with the pad needs Windows for now. Macs and Linux computers can [join over Tailscale](#other-computers).

1. Install [Go](https://go.dev/dl/), version 1.27 or newer.
2. Open a terminal in this repo's folder and build both programs:

   ```powershell
   go build -o bin/ ./cmd/...
   ```

3. Try it with a simulated pad and made-up sessions. Your browser opens. Press Ctrl+C in the terminal to stop:

   ```powershell
   ./bin/agentdeck sim
   ```

## Add the hooks

1. See what would change. This changes nothing:

   ```powershell
   ./bin/agentdeck install --dry-run
   ```

2. Install. It copies the programs to `.agentdeck/bin` in your home folder and shows you the changes before it makes them:

   ```powershell
   ./bin/agentdeck install
   ```

3. **Only for Codex:** start `codex`, type `/hooks`, and approve the agentdeck hooks. Codex ignores new hooks until you do.
4. Start the companion with the command that `install` printed at the end.
5. Start new Claude Code and Codex sessions. Ones that were already open don't have the hooks yet.
6. To start the companion each time you log in:

   ```powershell
   ./bin/agentdeck autostart on
   ```

Your own hooks and settings stay as they are. The installer adds its entries to `~/.claude/settings.json` and `~/.codex/hooks.json` and keeps a copy of each file next to it. To set up only one of the two tools, add `--no-codex` or `--no-claude`.

To see what's going on, run `./bin/agentdeck status`. To stop the companion, also one that started when you logged in, run `./bin/agentdeck stop`.

## Remap it

Copy [`agentdeck.example.toml`](agentdeck.example.toml) to `.agentdeck/agentdeck.toml` in your home folder and change what you like. The file explains each setting. Afterwards run `./bin/agentdeck stop` and start the companion again.

```toml
[controls.command_1]      # raise and lower the effort
tap = "key:Shift+Up"
hold = "key:Shift+Down"

[controls.knob]           # arrow keys instead of page up and down
left = "key:Up"
right = "key:Down"
```

An action is one of these:

| Action | What it does |
|---|---|
| `approve` | Allows the request showing on the selected key |
| `decline` | Refuses it |
| `to_screen` | Hands it to the agent's own prompt |
| `new_session` | Opens a new session in the selected session's folder |
| `focus_window` | Brings the selected session's window to the front |
| `forget_session` | Takes the session off the pad |
| `key:Ctrl+Alt+K` | Presses a key combination |
| `none` | Nothing |

The same file sets the colors and how long a request waits for you. Pins, brightness and what the pad types when the companion isn't running are in `config.py` on the pad.

## Other computers

Sessions on your other computers can show up on the same pad. Both computers need [Tailscale](https://tailscale.com) and have to be on the same tailnet. A computer you haven't paired can't connect.

1. On the computer with the pad, put this in `.agentdeck/agentdeck.toml` in your home folder. Then run `agentdeck stop` and start the companion again:

   ```toml
   [network]
   enabled = true
   ```

2. On the other computer, build the programs the same way and add the hooks:

   ```sh
   ./bin/agentdeck install
   ```

   Then put this in `.agentdeck/agentdeck.toml` in the home folder there:

   ```toml
   role = "satellite"
   ```

3. On the computer with the pad, choose a name for the other one. You'll be asked whether the pad may approve its requests, and then you get a code:

   ```powershell
   ./bin/agentdeck pair laptop
   ```

4. On the other computer, use that code within 10 minutes, then start the companion:

   ```sh
   ./bin/agentdeck join CODE
   ./bin/agentdeck run
   ```

You can change your mind later with `agentdeck approve laptop off` or `agentdeck unpair laptop`. If the Tailscale address of the pad's computer changes, pair the others again.

## The optional screen

<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/screen-dark.svg">
  <img src="docs/art/screen-light.svg" width="520" alt="A 2 inch ST7789 screen that shows a request from Claude. VCC goes to 3V3 on pin 36, GND to GND, DIN to GP19 on pin 25, CLK to GP18 on pin 24, CS to GP20 on pin 26, DC to GP21 on pin 27, RST to GP0 on pin 1, BL to GP1 on pin 2.">
</picture>
</p>

A 2 inch, 240 x 320 ST7789 screen can show the request on the pad itself.

1. Wire it as shown.
2. From the library bundle, copy `adafruit_st7789.mpy` and the folder `adafruit_display_text` into `lib` on `CIRCUITPY`.
3. In `config.py`, set `SCREEN = True`. Set `SCREEN_MA` to what your screen draws.

Mount it standing up. On its side it has fewer rows, so longer requests don't fit and can't be approved from it. The lights get dimmer with a screen, because both share the 100 mA the pad may use.

## Lock it

Any program on your computer can write to the `CIRCUITPY` drive, and so could change what the pad does. When everything works, set `LOCKED = True` in `config.py` and plug the pad in again. That hides the drive and the console.

To get them back, hold the knob down while you plug the pad in. If the knob is broken, plug the pad in and press BOOTSEL within the first second, while the small light on the Pico blinks.

Locking doesn't make the pad safe on a computer that is already hacked. A program there can still restart the Pico into its bootloader and replace the firmware.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/art/rule-dark.svg">
  <img src="docs/art/rule-light.svg" width="100%" alt="">
</picture>

## Problems and fixes

### The pad

| Problem | Try this |
|---|---|
| No `CIRCUITPY` drive | Use another cable. Many only carry power. If `LOCKED` is on, hold the knob while you plug it in |
| The first light blinks red | There's a mistake in `config.py`. The console says which line |
| No lights at all | Check 5 V on chip pin 14, GND on pins 7 and 1, and that the chip is a 74AHCT125 |
| Lights stop partway along the chain | Check DOUT to DIN after the last light that works, and its 5 V and GND |
| Red and green are swapped | Set `LED_COLOR_ORDER = "RGB"` |
| The wrong key lights up | Change `LED_ORDER` |
| A key does nothing | Measure from its GP pin to GND. It should connect only while you press |
| A key is always pressed | Look for a solder bridge between its pin and the one next to it |
| The knob needs two clicks for one step | Set `KNOB_DIVISOR = 2` |
| The knob or the stick goes the wrong way | Set `KNOB_REVERSED`, `STICK_X_REVERSED` or `STICK_Y_REVERSED` to `True` |
| The knob skips steps | Add a 3.3 kΩ resistor from A to 3V3 and another from B to 3V3 |
| The Pico keeps restarting | Look for a solder bridge between pins 29 and 30. Pin 30 resets the board |

### The companion

| Problem | Try this |
|---|---|
| `status` says there is no pad | Unplug the pad and plug it in again. Close other programs that use its serial port, such as a serial console |
| A session doesn't show up | Start a new one. Hooks only load when a session starts |
| Codex sessions never show up | Type `/hooks` in Codex and approve the agentdeck hooks |
| Approve does nothing | It only counts while the request is visible. Select the amber key, and close anything that covers the card |
| Amber blinks slowly | The pad can't answer this one. It's a question, or too long to show in full. Answer it at the computer |
| The card shows something like `<U+043E>` | That character can't be seen or looks like another one, so the card shows its code. Read that command with care |
| No key ever turns amber | Something has to show you the request. On Windows, turn the card on under `[card]`. On macOS and Linux there is no card, so the pad needs [its own screen](#the-optional-screen) |
| Codex doesn't show its prompt | It waits 30 seconds for the pad first. Hold Decline to get it at once |
| Enter or Shift+Tab does nothing | They could approve something by accident, so the pad holds them back while a request waits in another window |
| Double press raises the window but not the right tab | Windows doesn't let agentdeck choose a tab in Windows Terminal, or one of several VS Code windows |

## Remove it

1. Remove the hooks. Your own hooks stay:

   ```powershell
   ./bin/agentdeck uninstall
   ```

2. Run `./bin/agentdeck stop`, then delete the `.agentdeck` folder in your home folder.
3. To empty the pad, delete everything on `CIRCUITPY`. To use the Pico for something else, hold BOOTSEL while you plug it in and copy other firmware onto it.

## Your data

- Nothing leaves your computer unless you [connect it to another one](#other-computers). Then a joined computer sends its session states, folders and requests, with the full command, to the computer with the pad. That goes over Tailscale and to no one else.
- Prompts, code and commands are never written to disk. The log holds a short piece of the session id, the folder name and the state. `sessions.json` holds the full session id, so that each session gets its key back after a restart. Look through a log before you share it, because an error can contain your user name.
- The [design notes](docs/design.md) explain how it all works and what it can't do.

## What has been tested

| Part | State |
|---|---|
| Approving, declining, answering on the screen, Esc and not answering, with the real Claude Code 2.1.358 and Codex 0.178.0 on Windows | Tried by hand with a simulated pad, before the last round of safety fixes. Those have automatic tests |
| Engine, companion, hook program, installer, networking | Automatic tests on Windows and Ubuntu |
| Firmware logic | Automatic tests on a computer, with stand-ins for the board |
| Firmware on a real Pico 2 | **Not tested** |
| Wiring, parts list, plate | **Not tested** |
| Optional screen | **Not tested** |
| Two real computers over Tailscale | **Not tested** |
| Linux with real agents | **Not tested** |
| macOS | It builds, but has **never been run** |

## The pictures

Every picture here is drawn by the program in [`tools/art`](tools/art), which reads the pins from `firmware/config.py`. If your system asks for reduced motion, they stand still. To draw them again:

```sh
go run ./tools/art
```
