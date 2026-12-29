# How agentdeck works

This is the contract the parts are built against. If code and this page disagree, one of them is a bug.

Nothing here has been tested on real hardware yet. The hooks were tried with Claude Code 2.1.358 and Codex 0.178.0 on Windows, together with the simulated pad.

## The parts

| Part | Where it runs | What it does |
|---|---|---|
| Firmware | the pad | Reads the controls, draws the lights, types keys, talks to the companion over USB |
| `agentdeck` | every computer with agents | The companion. On the computer with the pad it is the **hub**. On any other computer it is a **satellite** that passes events to the hub |
| `agentdeck-hook` | started by Claude Code and Codex | Turns one hook call into one message for the companion, and for a permission request waits for the answer |

```
Claude Code / Codex -> agentdeck-hook -> companion (hub) <-> pad
                                            ^
Claude Code / Codex -> agentdeck-hook -> satellite, over the tailnet
```

## Rules that are never traded away

1. An allow is sent only after a physical press of Approve, and only for the request that was showing on the selected key at the moment of the press.
2. Every failure means "no decision", so the agent shows its own prompt. That covers a missing pad, a stopped companion, a lost network, a timeout, a crash, a bad message and an unknown field.
3. A decision goes back only to the hook process that asked. It is never matched by session or by tool name.
4. Prompts, code and tool contents are never written to disk. Logs hold a shortened session id, the folder name and the state.
5. The hub listens on a private local socket. It listens on the network only when told to, and then only on this computer's Tailscale address.
6. The simulated pad can never approve a real request.

## Session states

| State | Code | Light | Meaning |
|---|---|---|---|
| none | `-` | off | No session on this key |
| idle | `i` | white | Waiting for a prompt |
| working | `w` | blue | Working |
| asking | `a` | amber | A request the pad can answer |
| screen | `s` | amber, slow blink | Needs an answer that has to be given at the computer |
| done | `d` | green | Finished, not looked at yet |
| error | `e` | red | The turn failed |

The selected key pulses in its own color. A Codex key gives a short dark tick every few seconds and a Claude Code key does not.

### What moves a session between states

A session is identified by computer, tool and session id. Subagents share their parent's session id, so they never get a key of their own.

- **start** gives a new session `idle`. A start caused by compaction changes nothing.
- **working** sets `working`, unless a request is still open.
- **ask** sets `asking` if the pad can answer it, otherwise `screen`.
- **screen_wait** sets `screen`, unless a held request is open.
- **resolved** means a tool finished. It closes an open request with the same fingerprint, which is how an answer given on the screen is noticed. If both name their subagent, it has to be the same one.
- **error** and **interrupted** close every open request of that session. Interrupted sets `idle`.
- **done** and a new **prompt** close the main agent's requests. Background subagents outlive a turn, so what they ask on the pad stays open while their hooks wait. Claude Code also reports a prompt when a background subagent is finished.
- Hooks may arrive out of order. An event made up to 10 seconds before the last change of turn, but arriving after it, changes nothing, and a late request goes to the screen.
- **model_failed** (Codex) becomes `error` only if no other model event arrives for that session within 8 seconds.
- **end** frees the key. If the same process starts another session within 5 seconds (as `/clear` does), the new one takes over the key.
- Pressing a key on a `done` or `error` session marks it as looked at and sets `idle`.
- A session is dropped when its process is gone, or after `forget_after` with no events. One that is working stays if the companion can see that its process runs. For another computer the satellite there looks, and tells the hub when the process is gone. One with a held request always stays. Codex does not reliably say when a session ends, so the hook looks for the Codex process that started it.
- Another computer can have at most 64 sessions. Its sessions leave the pad within a few seconds after it is unpaired.
- After a restart of the companion, sessions keep their keys. One that was waiting comes back as `screen`, because its prompt may still be there. One that was working comes back `idle`.

## Which session gets a key

- A session keeps its key until it ends.
- A new session takes the lowest free key.
- With no free key, a session that needs you takes the key of the session that has been idle longest, then the longest finished, then the longest in error. The selected session and any that are working, asking or waiting at the screen are never moved.
- If nothing can be moved, the session has no key and its request goes straight to the on-screen prompt.
- A freed key goes to a waiting session first, then to the most recently active one.

## Approving

1. The agent starts `agentdeck-hook` for a permission request. The hook makes a random id, sends the request, and keeps its connection open. **The open connection is the request.** If it closes, the request is gone.
2. The hub decides at once whether to hold it. It replies "no decision" immediately when any of these is true:
   - no real pad is connected
   - neither the pop-up card nor a pad screen can show it in full
   - the session has no key
   - the request came from a computer without approve permission
   - the tool needs a real answer rather than a yes: questions, plans, `write_stdin`
   - the command hides a part of itself in blank space, or the request has fields that the hook or the hub does not know
3. Otherwise the key turns amber. Selecting it shows the request on the pop-up card, and on the pad's screen if it has one.
4. Approve counts only if all of these hold:
   - the press names the request tag that was showing
   - that request is the oldest open one on the selected session
   - it has been on show for at least 400 ms
   - the press is less than 500 ms old
   - the pop-up card or the pad's screen shows that request in full right now, unless `require_view` is off

   If input from the pad was lost, or the companion was held up for more than 250 ms, controls that seem to be down are forgotten. Nobody knows how long they were down.
5. The decision goes down that one connection and the hook prints it.
6. Holding Decline hands the request to the screen. So does running out of time.
7. While it waits, the hook asks the companion every 5 seconds for its status on a second connection. After two misses it gives up, so a frozen companion cannot hold up the agent.

**The new text of a file change is not shown.** The card names every file and says how many lines change, then says that the content is not shown. That counts as shown in full in the rules above, so the pad can approve an edit whose text you have not read. Whoever wants to read it holds Decline and answers at the computer. A change in a form the hook does not recognize is shown as it came. Commands, and the arguments of other tools, are shown complete or not offered.

With `require_view` off, Approve also allows a request that nothing has shown. That is approving blind.

The card and the pad's screen say which folder a command runs in unless it is certainly the one the session is known by. The name of a session does not change while one of its requests is open. The agent's own description of a command is marked as such, because it can say anything.

### Characters that mislead

The card writes a character as a code such as `<U+043E>` if a person could take it for another one or not see it at all. It draws each character off screen with its own font and compares the picture with those of the plain ASCII characters and with nothing. That catches a Cyrillic `о` in an English word and letters that leave no ink. A whole word in another alphabet stays readable if at least one of its letters looks like none of ours. More than three accents on one letter are written as codes too, and each line is cut off at its own edges, so nothing can paint over the line above. The pad's screen has only ASCII and writes everything else as codes.

A session can have several requests open, because agents run tools in parallel. They queue, oldest first, and each needs its own press.

### How long a request is held

| Case | Default | Why |
|---|---|---|
| Codex | 30 s | Codex shows its own prompt only after the hook returns |
| Claude Code subagent | 30 s | Users report the same there |
| Claude Code main session | 9 min | Its prompt stays usable while the hook waits. An answer there also ends the request on the pad |

### Keys that could approve by accident

Enter accepts a prompt in both tools. In Claude Code, Shift+Tab can approve a plan or allow an action for the whole session. So while any session on this computer is `asking` or `screen`, the pad holds back Enter and everything terminals treat as Enter (with any modifier, Ctrl+M and Ctrl+J), Shift+Tab, Space, letters and digits. The exception is when the selected session is the one waiting, its window is in front, and no other waiting session shares that window.

A key that is held down, for example Space for dictation, is let go when such a prompt appears.

Without the companion the pad cannot know any of this, so this guard only works while the companion is running.

## Private local socket

- Everything lives in `~/.agentdeck` on every system. On Windows that is under the user profile and not in `AppData`, because other tools add their own access rules there.
- The folder is limited to the current user: mode 0700 on macOS and Linux. On Windows it gets an explicit access list with inheritance turned off, because Go ignores the mode there. The companion checks it at start and refuses to run if it is wrong. The hook checks it before every connection, because anyone who could write there could put a companion of their own in its place.
- The hook connects to a Unix socket at `~/.agentdeck/run/hook.sock`. Go supports these on Windows.
- `AGENTDECK_HOME` moves the whole folder. Tests and the simulator use it.
- One connection carries one JSON line from the hook. For a request, one JSON line comes back.
- `agentdeck status` and `agentdeck stop` use the same socket.

The Go types are in [`internal/wire`](../internal/wire/wire.go).

## Other computers

- Every companion makes its own key and self-signed certificate the first time it needs one.
- `agentdeck pair` on the hub prints a one-time code, valid for 10 minutes and one use. It holds the hub's address, the hub certificate's fingerprint and a random secret. It asks once whether requests from that computer may be approved on the pad. The default answer is no.
- `agentdeck join CODE` on the other computer connects, checks the hub's fingerprint, proves it has the secret, and hands over its own certificate.
- Wrong tries do not use up the code. The secret is too long to guess, and a limit would let any computer on the tailnet cancel the code.
- After that both sides use TLS 1.3 and accept only the certificate they paired with. There is no shared password.
- The hub names a computer by its certificate. It ignores any name in the messages.
- `agentdeck unpair NAME` ends the connection and forgets the certificate.
- The pairing code holds the hub's address. If that address ever changes, the other computers have to be paired again.
- The hub accepts connections only on its Tailscale address and only from Tailscale addresses. It keeps trying if Tailscale starts later, and moves if the address changes.
- A satellite answers its own hooks at once when the link is down. Either side counts the link as lost after 5 seconds of silence. Every request held over a lost link becomes "no decision".
- With every ping the hub checks that its own main loop still answers within 2 seconds. If not, it ends the link, because the other computer cannot see that.
- A request or an answer with a field that this version does not know becomes "no decision".

## Pad messages

JSON lines in ASCII over the USB data port, at most 200 bytes each, ended by a newline. Unknown types and unknown fields are ignored. A line that cannot be read is dropped and reading continues at the next newline.

The companion never writes to a port until that port has sent a valid `hello`, because it might be the CircuitPython console.

### Pad to companion

| Message | Meaning |
|---|---|
| `{"t":"hello","p":1,"boot":"9f3a01c2","fw":"0.1.0","screen":0,"locked":0}` | Sent every second until welcomed. `boot` is random for each start |
| `{"t":"in","n":"4c1d","s":17,"c":"c2","e":"down","r":"7be1","age":3}` | A control changed. `s` counts up by one. `r` is the request tag that was showing when it happened. `age` is how many ms ago that was |
| `{"t":"in","n":"4c1d","s":18,"c":"kr","e":"turn","d":2,"age":1}` | The knob turned two steps |
| `{"t":"hb","n":"4c1d"}` | Alive, every second |
| `{"t":"shown","n":"4c1d","r":"7be1"}` | The pad's screen is showing this request |

`s` starts again at 1 after each `welcome`. The pad sends `hello` again if it lost input, and needs a new `welcome` then. `shown` is sent only if every line fitted in full and the screen has finished drawing it.

Controls: `a1` to `a6` agent keys, `c1` to `c6` command keys, `kp` knob press, `kl` and `kr` knob turn, `jp` stick press, `ju` `jd` `jl` `jr` stick directions. Every control except the turns sends `down` and `up`.

### Companion to pad

| Message | Meaning |
|---|---|
| `{"t":"welcome","p":1,"n":"4c1d"}` | Starts a connection. Everything after it carries this `n`. Anything else is ignored |
| `{"t":"pal","n":"4c1d","i":"ffffff","w":"0050ff","a":"ff8c00","d":"00c83c","e":"ff0000"}` | Colors |
| `{"t":"st","n":"4c1d","k":"iwad--","m":"ccxc--","sel":3,"r":"7be1"}` | All six keys. `m` is `c` for Claude Code and `x` for Codex. `sel` is 0 when none is selected. Sent on every change and at least once a second |
| `{"t":"key","n":"4c1d","e":"tap","k":[225,82]}` | Type these USB keyboard codes together |
| `{"t":"key","n":"4c1d","e":"hold","k":[104],"c":"c5"}` | Hold them until control `c` is released |
| `{"t":"key","n":"4c1d","e":"release","c":"c5"}` | Let go of what is held for `c5` now |
| `{"t":"txt","n":"4c1d","l":0,"x":"claude  web-shop"}` | One line for the pad's screen, 20 characters at most, `l` from 0 to 11. A line stays until it is replaced |
| `{"t":"show","n":"4c1d","r":"7be1"}` | Draw the lines sent so far. `r` is empty when no request is showing |
| `{"t":"nope","n":"4c1d","k":3}` | That did nothing. Blink key 3, or all of them for 0 |
| `{"t":"bye","n":"4c1d"}` | The companion is closing |

If the pad hears nothing for 3 seconds, or gets `bye`, it turns the lights off, lets go of every key it is holding, and works as a plain macro pad until the next `welcome`.

## Firmware safety

- **Locked mode.** Any program on the computer could rewrite the pad's code through its USB drive, or drive it through the console, and make it send a press nobody made. With `LOCKED = True` the pad hides both. Hold the knob down while plugging it in to get them back.
- **What locking cannot stop.** Closing a CircuitPython serial port at 1200 baud restarts the board into its bootloader, and Python cannot turn that off. A hostile program running as you could use it to replace the firmware. On Windows the companion holds the port while it runs, which blocks this, but not while it is stopped. Locking raises the bar. It does not make the pad safe on a computer that is already compromised.
- **Power.** CircuitPython asks the computer for 100 mA, so the whole pad has to stay under that. The firmware works out the highest safe brightness from the number of LEDs and whether a screen is fitted. A higher setting is lowered to that limit.
- **Old presses.** Presses made while the pad was busy are sent with their age, and the companion ignores stale ones.

## Optional screen

A two-inch 240 x 320 ST7789 SPI screen on pins the rest of the pad does not use. It is off unless `SCREEN = True`. Standing up it holds a full page of 20 x 12 characters. On its side it holds fewer rows, so longer requests are not shown there and cannot be approved from it. With it on, the LED brightness limit drops to leave room for the backlight.

## What is not covered

- On Windows a double press raises the right window, but cannot choose a tab inside Windows Terminal, or one of several windows of the same program, such as VS Code.
- A Windows notification can cover the card in the bottom right corner. Approve does nothing until it is gone.
- Some prompts reach no hook at all, such as the site prompt in the Claude desktop app's browser pane or a Codex request for extra folder permissions. The key stays blue for those.
- Opening a new session from the pad works only for sessions on the hub.
- macOS and Linux work only as satellites, because the pop-up card and window focus exist only on Windows. The tests have run on Windows and Ubuntu, never on a Mac.
