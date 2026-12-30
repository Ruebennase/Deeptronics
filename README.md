# Deeptronics

An electronics studio in your browser. Build a circuit, watch the volts and the current move, and zoom into any block to see what it is made of: from a lamp with its resistor to a quartz watch, a radio and a computer from 1977.

![A quartz watch: oscillator, divider, motor driver, watch motor and oscilloscope](docs/quartz-watch.png)

- **It really simulates.** Analog parts are solved for voltage and current, digital ones switch with their delays, and both work together in one circuit.
- **You can look inside.** Double-click a block to zoom into it. Many single parts open too, level by level: counter → flip-flop → gate → transistor.
- **You can measure.** Voltmeter, ammeter, oscilloscope, X-Y scope. Slow time down until you see single gates switch.
- **It explains.** Every part, pin and value has a text: point at it. An optional AI tutor explains, measures, finds faults and builds with you.

**[The guide](docs/guide.md)** shows all of it, with many pictures: your first circuit, measuring, looking inside, a tour of the 29 circuits, the tutor, and every shortcut (and here is an overview **[Youtube video](https://youtu.be/Sw_5LbnqJSw)**). **[How it simulates](docs/simulation.md)** is for those who want to know the physics and the maths behind it, and how exact it is.

> **⚠ For learning only. Not for planning or building anything dangerous.** Deeptronics simulates harmless, low-power electronics. Its results, and the tutor's answers, can be wrong and never show that a real circuit is safe. Do not use it for anything that involves mains voltage, high currents or energies, large batteries, or safety-related equipment. No warranty, no liability: read the **[disclaimer](DISCLAIMER.md)**.

## Start

You need [Go](https://go.dev/dl/) 1.27 or later and a C compiler, for the sound (on a Mac: `xcode-select --install`).

```
git clone https://github.com/Ruebennase/Deeptronics
cd Deeptronics
go run ./cmd/deeptronics
```

Then open <http://localhost:8770>. The first start takes a little longer, as Go fetches and builds everything.

It is developed and tested on a Mac with Chrome. Linux, Windows and other browsers may work, but nobody has tried yet.

## The circuits

They are in the menu at the top left. Each has a note that explains it. Go through them in order, or jump in:

| | |
|---|---|
| **a** | Analog: LED, capacitor, amplifier, blinker, quartz crystal, radio |
| **b** | Gates from transistors, a memory of one bit, a dice |
| **c** | Chaos on the oscilloscope, round two centres and round three |
| **d** | A counter, and how a quartz watch works |
| **e** | Computers: an adder, an ALU, a small processor, two 6502 computers, a home computer of 1977 with BASIC, and the chips that made its picture |
| **f** | An analog computer: a spring, the Lorenz butterfly, the hourglass attractor, and the Mandelbrot set calculated with voltages |
| **g** | Music: a synthesizer that plays by itself or from your keyboard, from the melody in its memory down to the transistors |

![The home computer of 1977 after a BASIC program has drawn coloured lines](docs/home-computer.png)

The home computer works much like the Apple II; its notes tell the differences. Click its screen and type, or paste a program:

```
10 GR
20 COLOR=INT(RND(1)*16)
30 PLOT INT(RND(1)*40),INT(RND(1)*40)
40 GOTO 20
RUN
```

## Using it

| | |
|---|---|
| Add a part | Double-click the canvas |
| Wire | Drag from pin to pin |
| Read a wire | Point at it. Its colour is the voltage, the moving dots are the current. **Wires** shows a legend |
| Change a value | Drag it up or down, or type it: `4k7`, `100n` |
| Make a group | Select parts, then ⌘G (Ctrl-G) |
| Open a part | **Look inside** in its ⋯ menu; **Close again** puts it back |
| Time | `P` pauses, `.` steps, the speed menu slows it down |
| Find mistakes | **Check** |

More in [the guide](docs/guide.md).

## The tutor

It is optional and needs an API key from [OpenAI](https://platform.openai.com/api-keys) or [Anthropic](https://platform.claude.com/settings/keys). Press **Tutor**, then **🔑**, and paste it.

The key is stored nowhere, neither on disk nor in the browser: it lives in the memory of the program and is forgotten when you quit. If you don't want to enter it each time, set `OPENAI_API_KEY` or `ANTHROPIC_API_KEY` before you start the program instead.

Your questions and the circuit then go to that company, and you pay it for the use. Without the tutor, nothing leaves your computer.

## Good to know

This is for learning, within the limits of the [disclaimer](DISCLAIMER.md). Real parts vary, get hot and break; a circuit that works here can still fail or be dangerous on the bench. Voltages end at 30 V.

Deeptronics was created with the help of [Claude Code](https://claude.com/claude-code).

## Changing it

`go test ./...` runs the tests. The simulator is in `internal/circuit`, the parts and their explanations in `internal/parts`, the shipped circuits in `internal/demos` (`go run ./tools/circuits` writes them out), the tutor in `internal/ai`, and the page in `web`, in plain JavaScript without a build step. The guide's pictures are taken by `tools/guide.mjs`.

## Thanks

Deeptronics stands on the work of others: [Microsoft's BASIC for the 6502](https://github.com/microsoft/BASIC-M6502), [THE ANALOG THING](https://github.com/anabrid/the-analog-thing) by anabrid, Bernd Ulmann's notes on analog computing, Steve Wozniak's design of the Apple II, [elkjs](https://github.com/kieler/elkjs) and more. [CREDITS.md](CREDITS.md) says what comes from whom, with the licences.

This is a hobby project, not connected with Apple, Microsoft, anabrid or any other company named here. It contains none of Apple's ROMs or code.

## Licence

[MIT](LICENSE), except for the included work of others, which keeps its own licence.
