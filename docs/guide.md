# The Deeptronics guide

Deeptronics is a workbench for electronics on your screen. You put parts on a canvas, wire them, and they work: lamps shine, capacitors fill, watches tick, computers compute. Everything can be measured, slowed down and opened up.

You don't need to know anything about electronics to start. If you do know it, skip to [the tour](#a-tour-of-the-circuits).

> **⚠ For learning only. Not for planning or building anything dangerous.** Never use Deeptronics for anything with mains voltage, high currents or energies, large batteries, or safety-related equipment. Please read the **[disclaimer](../DISCLAIMER.md)**.

![The window with the first circuit: battery, switch, resistor, LED, voltmeter and ammeter](guide/window.webp)

**Learn to use it**
1. [Your first circuit](#your-first-circuit)
2. [Finding your way around](#finding-your-way-around)
3. [Reading a circuit](#reading-a-circuit)
4. [Measuring](#measuring)
5. [Time](#time)
6. [Looking inside](#looking-inside)
7. [Order: groups, frames, notes, the library](#order-groups-frames-notes-the-library)
8. [Finding mistakes](#finding-mistakes)

**See what it can do**

9. [A tour of the circuits](#a-tour-of-the-circuits): [analog](#a-analog-electronics), [gates](#b-gates-and-memory), [chaos](#c-chaos), [the quartz watch](#d-counting-and-the-quartz-watch), [computers](#e-computers), [analog computers](#f-computing-with-voltages), [music](#g-music)
10. [The tutor](#the-tutor)

**Look things up**

11. [Saving and files](#saving-and-files)
12. [All the parts](#all-the-parts)
13. [All the shortcuts](#all-the-shortcuts)
14. [How true is it?](#how-true-is-it)
15. [When something goes wrong](#when-something-goes-wrong)

How to install and start it is in the [README](../README.md#start).

---

## Your first circuit

An LED, a resistor, a battery. It takes about two minutes, and you will have used most of what there is.

**1. Start empty.** Press **New** at the top.

**2. Add three parts.** Double-click the canvas. A search box opens. Type `bat` and press Enter: a battery. Do the same with `res` for a resistor and `led` for an LED.

![The search box with the parts that match "tr", each with a one-line explanation](guide/finder.webp)

You have this now. Nothing is connected, so nothing flows:

![Battery, resistor and LED side by side, not connected](guide/first-1-parts.webp)

**3. Wire them.** Drag from the battery's right pin (+) to the resistor's left pin. Then from the resistor's right pin to the LED's left pin. Then from the LED's right pin all the way back to the battery's left pin (−). The parts move by themselves so that the wires run neatly.

**4. Set the resistor.** Click its value, type `470` and press Enter.

![The same three parts wired in a circle; the LED shines and dots run along the wires](guide/first-2-wired.webp)

It shines. The moving dots are the current, and you see the most important thing about electricity at once: **a circuit is a circle**. The same 15.3 mA go through all three parts and come back to where they started. Remove any wire and everything stops.

**5. Play with it.** Put the mouse on the resistor's value and drag it up or down. Less resistance, more current, more light. The LED takes about 1.8 V whatever you do; the resistor gets the rest. That is why the sum is simple:

> (9 V − 1.8 V) / 470 Ω ≈ 15 mA

**6. Go too far.** Set the resistor to `47` and press **Check**. On a real bench there would now be a smell. Here you get a message, and ⌘Z takes it back.

(Check also says that there is no ground. Ground is the point you call zero volts. This circuit works without it, but it is good style to have one: add the part "Ground" and wire it to the battery's minus.)

---

## Finding your way around

> On Windows and Linux, read ⌘ as Ctrl and ⌥ as Alt.

**Move and zoom.** Two fingers on a trackpad move the canvas, pinching zooms. With a mouse, drag the empty canvas and turn the wheel. **Fit** (⌘0) shows the whole circuit.

**Add.** Double-click an empty place and type a part of the name.

**Wire.** Drag from pin to pin. Or click one pin, move to the other at your leisure, and click that. Esc drops the wire. For pins that are far apart, right-click a pin and choose **Connect to…**.

**Change a value.** Drag it up or down (with Shift: finely), or click and type. You can write as engineers do: `4k7` is 4,700, `100n` is 0.0000001. A part shows only its most important values; **▾ more** at the bottom shows the others.

**Select.** Click a part. Shift-click adds one, Shift-drag draws a box around several.

**Undo.** ⌘Z, up to 200 steps. The circuit keeps running meanwhile. What you undo is what you built, not what happened: switches stay as they are.

**You don't have to tidy up.** Wired parts arrange themselves whenever the wiring changes; parts without a wire stay where you put them. If you drag one somewhere, it stays there and the others make room. Space (or **Tidy up**, it's the same) arranges everything anew.

**Ask anything.** Rest the mouse on a part, a pin, a value or a button, and a short explanation appears. Hold **Shift** and you get all of it. There is one for every single thing in the program.

![The full explanation of an LED, shown while Shift is held](guide/tooltip.webp)

### The bar at the top

| | |
|---|---|
| The list, **Load** | Your circuits and the ones that come with it |
| **Browse** | Look at a circuit without leaving yours. You can copy parts out of it |
| **Save as…**, **New** | See [Saving and files](#saving-and-files) |
| **↶ ↷** | Undo, redo |
| **Tidy up**, **Fit** | Arrange everything, show everything |
| **Pause**, **Step**, **⏮**, speed | See [Time](#time) |
| **logic** | How many volts a digital 1 has: 5 V in the old days, 1.5 V in a watch |
| **•••** | The moving dots, on or off |
| **Wires** | What the colours of the wires mean |
| **The four stripes** | Colour rings on the resistors, on or off |
| **Check** | See [Finding mistakes](#finding-mistakes) |
| **Tutor** | See [The tutor](#the-tutor) |

---

## Reading a circuit

You don't need a meter to see what is going on. The drawing itself shows it.

**The colour of a wire is its voltage.** Warm is above zero, blue below, grey is zero. **The dots are the current**; they run from plus to minus. Point at a wire to read the numbers. The **Wires** button opens this legend:

<img src="guide/legend.webp" width="420" alt="The legend: colour is voltage, thick turquoise is a bus, dots are current, dashed is not driven, red is a short circuit">

**Each part shows its own numbers**: the voltage across it (orange) and the current through it (blue).

![A resistor with its colour rings, 7.17 V and 15.3 mA, beside a shining LED](guide/resistor.webp)

**The rings on a resistor are real.** Yellow, violet, brown is 4, 7 and one zero: 470 Ω. That is how you find the right one in the box when you build the circuit for real. Change the value and watch the rings change.

**Thick turquoise wires are buses**: several wires that carry a number together. Point at one to read it.

---

## Measuring

Four instruments, all under "Measuring" in the search box. They don't disturb the circuit.

**Voltmeter.** Wire its two pins to two points. Voltage is always *between* two points, like a difference in height.

**Ammeter.** It goes *into* the wire: the current has to pass through it.

**Oscilloscope.** Draws voltage over time, up to four signals at once. It waits until signal A rises through a level and then draws, so a wave that repeats stands still. **time/div** says how much time one square is.

![An oscilloscope with a small yellow wave and a larger blue one, upside down](guide/scope.webp)

Here the small yellow wave goes into a transistor amplifier, and the blue one comes out: 4.7 times larger and upside down. This is `a5_amplifier`.

**X-Y scope.** Draws one voltage against another. Two waves make a figure, and circuits that never repeat draw the most beautiful pictures in this guide.

<img src="guide/lissajous.webp" width="420" alt="An X-Y scope with a figure of loops, made of two waves">

---

## Time

Electronics is fast. A gate switches in some billionths of a second; a radio wave swings hundreds of thousands of times a second. So you can bend time.

- **P** pauses. Everything stays as it is: voltages, charges, counters. You can measure and rewire in peace.
- **.** (full stop) goes on by one single event while paused: the next gate that switches, or the next small step of the analog simulation.
- **The speed menu** goes from 100 times faster than real to 10 billionths of a second per second. At that speed you see a 1 walk through a chain of gates.
- **⏮** starts the circuit from the beginning, with empty capacitors.

Sometimes a percentage appears beside the time: the circuit is too much work for your computer at that speed, so it runs at this share of it. It is late, but not wrong.

Loudspeakers follow the speed. Slow a tone down and it gets lower.

---

## Looking inside

This is what gave Deeptronics its name. Most finished parts are not sealed: open them and see what they are made of. Then open what you find.

Let's take apart the counter from the electronic dice (`b4_dice`). Open the **⋯** menu on the part and choose **Look inside**.

**A counter** is a part that counts beats:

![The counter as one part, with its pins and its display](guide/inside-1-counter.webp)

**Inside it: three flip-flops**, one for each bit, and some gates that work out the next number:

![Inside the counter: flip-flops, multiplexers and gates](guide/inside-2-flipflops.webp)

**Inside a flip-flop: a handful of gates.** Look at how some of the wires run in circles, from an output back to an input. That is how a circuit remembers:

![Inside a flip-flop: NAND gates that feed each other](guide/inside-3-gates.webp)

**Inside a gate: four transistors.** This is the bottom, and it is how real chips are built:

![Inside a NAND gate: two P and two N transistors](guide/inside-4-transistors.webp)

And all of this still runs. The dice still works, with one of its gates now made of transistors.

What opens: all gates and flip-flops, registers, counters, adders, the ALU, multiplexers and decoders, RAM and ROM, the number displays' decoder and digit, the 555, op-amp, comparator, multiplier, electronic switch, and the quartz crystal. Whatever opens was compared with the closed part by tests, so the two do the same. The 6502 processor and the screens don't open.

Good to know:
- **Close again** in the same menu puts the part back. Changes you made inside are lost, but ⌘Z brings them back.
- Parts that remember start from 0 when opened.
- Transistors are much more work to simulate than a finished gate. Open many, and the circuit runs in slow motion.

---

## Order: groups, frames, notes, the library

Large circuits stay readable because they are made of blocks.

**Groups.** Select some parts and press ⌘G. They become one card with pins, and the circuit works as before. Double-click the card to zoom into it, zoom out to leave. Groups can hold groups, as deep as you like. The arrow ▸ opens one in place, and ⇧⌘G unpacks it.

![Three blocks of a quartz watch, each a group with a small picture of its inside](guide/watch.webp)

**Frames** (⌥⌘G) are only for the eye: a tinted area with a title. Nothing about the circuit changes.

**Notes.** Every card can carry one: ⋯ → **Note…**. For a free-standing note, add the part "Note". The circuits that come with Deeptronics explain themselves this way.

**The library.** ⋯ → **Save to library…** keeps a group for later. From then on you find it in the search box like any other part. A few are there already: adders, the watch's divider and motor driver, and the elements of an analog computer.

---

## Finding mistakes

**Check** looks the whole circuit over and marks what it finds.

![The check found a resistor that gets too hot and an LED with far too much current](guide/check.webp)

It finds, among other things, parts that get too hot, LEDs with too much current or the wrong way round, pins that nothing drives, wires that carry nothing, two outputs that fight over one wire, and a missing ground. Click a finding to go to the part.

Three more tricks:
- **Cut a pin off.** Right-click a pin and choose **Switch off**: the wire stays but carries nothing, as if you had bent up the leg of a chip. **Switch on** joins it again. "What if this weren't connected?" is one of the best questions in electronics.
- **Slow down** until you see what happens first.
- **Ask the tutor.** It can measure and look for the fault itself.

---

## A tour of the circuits

Deeptronics comes with 29 circuits. They build on each other from **a** to **g**, but you can jump in anywhere. Choose one in the list at the top left and press **Load**. Whatever you change, the original stays as it is until you save under the same name.

### a: analog electronics

| | |
|---|---|
| `a1_first_light` | An LED with its resistor and two meters |
| `a2_capacitor` | How a capacitor fills and empties |
| `a3_swing` | Coil and capacitor: an electric pendulum |
| `a4_rectifier` | From AC to a steady voltage |
| `a5_amplifier` | One transistor makes a wave larger |
| `a6_blinker_555` | The most famous timer chip there is |
| `a7_quartz_crystal` | A crystal that starts to swing by itself |
| `a8_radio` | A radio without a battery |
| `a9_two_waves_one_picture` | Lissajous figures |

![The capacitor circuit: the oscilloscope shows it filling and emptying](guide/capacitor.webp)

**Try this in `a2_capacitor`:** flip the switch and watch the curve. After one second it has come 63 % of the way. Double the resistor. What will it do now? Guess first, then look.

![The amplifier: one transistor with its resistors, a signal generator and the oscilloscope](guide/amplifier.webp)

**The amplifier** is a single transistor. A small current steers a large one. Raise the "volts" of the generator until the top of the wave is cut off: that is the sound of a guitar amplifier turned up too far.

![The radio: transmitter, tuned circuit, diode, amplifier and loudspeaker](guide/radio.webp)

**The radio** receives 600,000 swings a second and finds the tone hidden in them. Its first half needs no power: the coil and the capacitor pick out one station, and a single diode brings out the sound. Only the loudspeaker needs an amplifier. Turn the tuning capacitor and the station is gone.

### b: gates and memory

| | |
|---|---|
| `b1_not_from_transistors` | Two transistors turn a 1 into a 0 |
| `b2_nand_from_transistors` | The gate from which you can build all others |
| `b3_memory_of_one_bit` | Two gates that hold each other |
| `b4_dice` | An electronic die |

These four small circuits are the step from electricity to thinking. If you only look at one, take `b3_memory_of_one_bit`: press "set", let go, and it still knows.

### c: chaos

<img src="guide/chaos.webp" width="420" alt="The double scroll: a line circles two centres and never repeats">

`c1_chaos` has only a coil, two capacitors and a few other parts. Nothing in it is random, and still nobody can say what it will do next. The point circles one centre, then jumps to the other when you don't expect it.

**Try this:** turn the resistor called "the knob". At 2.1 kΩ it comes to rest, at 1.95 kΩ it runs in one loop, at 1.9 kΩ in loops within loops, and from 1.85 kΩ down it goes wild.

<img src="guide/scrolls.webp" width="420" alt="Three scrolls side by side: a line circles three centres and never repeats">

`c2_three_scrolls` adds a third centre. Here op-amps keep track of the point's position, velocity and acceleration, and two comparators decide which centre it circles. Give it a few seconds: the third scroll comes when it wants to.

**Try this:** set "Left Threshold" to −10 V and restart. The point never gets that far, and two scrolls are left.

### d: counting, and the quartz watch

`d1_counter_00_to_99` counts on two digits and shows how a carry works.

`d2_quartz_watch` answers a question that fits on your wrist: how does a watch know how long a second is?

1. A sliver of quartz swings 32,768 times a second.
2. Fifteen flip-flops each halve that. 32,768 is 2 × 2 × 2 …, fifteen times, so what comes out is exactly one beat a second.
3. Each beat sends a short pulse through a coil, and the coil turns a tiny magnet by half a turn.

The pulses have to change direction every time. This is the block that takes care of it:

![Inside the motor driver: two flip-flops and four gates](guide/watch-driver.webp)

**Try this:** double-click each block to zoom into it. Then turn on "real quartz" on the first one: now the crystal itself drives the watch. That is a lot to work out, so the watch runs slow.

### e: computers

| | |
|---|---|
| `e1_adder_from_gates` | Adding with gates, as on paper |
| `e2_alu_from_gates` | The calculating part of a processor, about 180 gates |
| `e3_processor_from_parts` | A whole processor you can follow step by step |
| `e4_computer_6502` | A computer with the processor of 1975, and a terminal |
| `e5_computer_6502_video` | The same with a picture, to draw on |
| `e6_home_computer_1977` | A home computer with BASIC, graphics and sound |
| `e7_picture_from_chips` | How simple chips made its picture |

**From gate to ALU.** In `e2_alu_from_gates` the same sum is done twice: by a finished ALU, and by one made of gates. The two always agree.

![The ALU as a part and from gates, both add 100 and 58](guide/alu.webp)

Zoom into the lower one. There are eight equal slices, one for each bit. This is one of them. It works out all the answers at once, and one line decides which gets through:

![One slice of the ALU: gates and a full adder](guide/alu-slice.webp)

**A processor you can understand.** `e3_processor_from_parts` has a counter that says which line of the program is next, a memory with the program, an ALU and a register. That is all a processor needs. It works out the Fibonacci numbers: 1, 1, 2, 3, 5, 8, 13 …

![The processor: program counter, ROM, RAM, ALU and register](guide/processor.webp)

**Try this:** set its clock to 1 Hz and follow one line of the program through the wires.

**A computer with a picture.** In `e5_computer_6502_video` the screen is a memory: the program writes a number, and a pixel gets that colour. Click the screen and draw with the arrow keys. The ball bounces off your lines.

<img src="guide/computer-screen.webp" width="520" alt="The screen with a blue frame, green lines drawn with the arrow keys and a yellow ball">

"Edit contents" on the ROM shows the program, in 6502 assembler. Change it, and it is translated for you.

**A home computer of 1977.** `e6_home_computer_1977` works much like the Apple II.

![The home computer after a BASIC program has drawn coloured lines](home-computer.png)

Click its screen and type, or paste one of these:

```basic
10 FOR I=1 TO 10
20 PRINT I, I*I
30 NEXT
RUN
```

A fan of fine lines:

```basic
NEW
10 HGR : HCOLOR=3
20 FOR X=0 TO 279 STEP 8
30 HPLOT 140,0 TO X,159
40 NEXT
RUN
```

And noise, by moving the loudspeaker's cone again and again:

```basic
NEW
10 S=PEEK(49200)
20 GOTO 10
RUN
```

Control-C stops a program, `TEXT` leaves the graphics, `LIST` shows the program, `NEW` forgets it.

**How did it make a picture?** There was no graphics chip. `e7_picture_from_chips` shows how it was done with counters, gates, an adder and a shift register. The processor and the picture share one memory and take turns within each beat, so neither ever waits.

<img src="guide/chips-screen.webp" width="620" alt="The television of e7 with the text the chips read from memory">

### f: computing with voltages

Before digital computers won, there was another way. In an analog computer nothing is counted: a voltage *is* the number, and the circuit behaves like the thing you want to know about.

| | |
|---|---|
| `f1_analog_computer_spring` | A weight on a spring |
| `f2_analog_computer_lorenz` | The butterfly of chaos |
| `f3_hourglass_attractor` | A chain of numbers that falls into an hourglass |
| `f4_analog_mandelbrot_set` | The Mandelbrot set |

![The spring: integrators, knobs and two scopes](guide/spring.webp)

**Start with the spring.** Two integrators in a circle, a knob for the stiffness, one for the friction. **Try this:** turn the friction to nothing, and it never stops.

<img src="guide/lorenz.webp" width="400" alt="The Lorenz butterfly"> <img src="guide/hourglass.webp" width="400" alt="The hourglass attractor, made of dots">

**The butterfly** comes from three short equations about warm air. Edward Lorenz found in 1963 that the smallest change at the start leads somewhere quite different, which is why nobody can tell you the weather in a month. **The hourglass** is a chain in which each number is made from the two before it.

**The Mandelbrot set** is calculated with voltages too: multipliers and op-amps do the formula, capacitors remember, a comparator sees when a point runs away. Only the bookkeeping is digital. It takes one to a few minutes, and the points appear one by one.

<img src="guide/mandelbrot.webp" width="520" alt="The Mandelbrot set in 64 by 64 points, calculated with voltages">

The note in the circuit tells honestly how well this would work with real parts.

### g: music

![The synthesizer: tune, note to voltage, oscillator, envelope, filter, loudness, loudspeaker](guide/synthesizer.webp)

`g1_synthesizer` plays by itself as soon as you load it. Follow the sound from left to right: a memory holds the tune, a ladder of resistors turns each note into a voltage, the oscillator turns the voltage into a buzzing wave, the filter carves it, the envelope makes it sound struck.

**Try this:** turn "cutoff" and "resonance" while it plays. Then set "you play" to 1, click the keyboard and play yourself: `A S D F G H J K L` are the white keys, `W E T Y U O` the black ones.

---

## The tutor

The tutor is an AI that sits beside you at the bench. It is optional; everything else in this guide works without it.

![The tutor's panel beside the first circuit, with the resistor selected](guide/tutor.webp)

It doesn't only talk. It sees your circuit, and it can build, wire, measure, open parts, look for faults and show you the part it means. Some things to ask:

- "How does this work?"
- "Why doesn't the LED light up?"
- "Build me a doorbell with a 555."
- "Give me an exercise about transistors, and check my answer."
- "Which parts do I have to buy to build this?"

**Select something first** and "this" means what you selected. The tutor also knows which block you have zoomed into and what you changed since its last answer. Everything it does for one request goes away with a single ⌘Z.

**To switch it on** you need an API key from [OpenAI](https://platform.openai.com/api-keys) or [Anthropic](https://platform.claude.com/settings/keys). Press **Tutor**, then **🔑**, and paste it.

- The key is stored nowhere, neither on disk nor in the browser. The program forgets it when you quit.
- If you don't want to enter it each time, set `OPENAI_API_KEY` or `ANTHROPIC_API_KEY` before starting.
- Each request costs a little, and that company sends you the bill. Click the model's name to choose another: small ones are cheaper and quicker, big ones build better. A line under each answer says how much it took.
- A long conversation costs more, as the AI reads all of it again with every step. Press **New chat** when you turn to something else; the circuit stays. A very long one is shortened by itself: a summary takes the place of its older part.
- Your questions and the circuit go to that company. Without the tutor, nothing leaves your computer.

**You can also speak.** Hold **Talk**, or the key to the left of 1. This needs an OpenAI key, and the microphone is on only while you hold.

An AI makes mistakes. The simulation doesn't take its word for anything, and neither should you: measure.

---

## Saving and files

**Save as…** writes the circuit into the folder `circuits`, under exactly the name you give it. Blanks and umlauts are fine. It asks before it replaces another one.

**Your last session comes back by itself** when you start again, even if you never saved.

**The files are plain text** (JSON). Copy them, send them to someone, put them under version control. A file you drop into `circuits` appears in the list at once.

**Your library** is in the folder `parts`, one file for each group.

What is not in the file: the picture on a screen and the contents of RAM. They come from running the circuit, and it runs again after loading.

If you want to keep your files somewhere else:

```
go run ./cmd/deeptronics -patches ~/my-circuits -parts ~/my-parts
```

---

## All the parts

Rest the mouse on any of them for an explanation.

| | |
|---|---|
| **Power & signals** | Battery, supply, ground, signal generator, current source |
| **Basic** | Resistor, potentiometer, capacitor, coil, transformer, quartz crystal, light bulb |
| **Switches** | Switch, push button, two-way switch, relay |
| **Semiconductors** | Diode, LED, Zener diode, transistors NPN and PNP, MOSFETs N and P |
| **Analog chips** | Op-amp, comparator, multiplier, electronic switch, timer 555 |
| **Sound & motion** | Loudspeaker, watch motor |
| **Measuring** | Voltmeter, ammeter, oscilloscope, X-Y scope |
| **Gates** | NOT, AND, OR, NAND, NOR, XOR, XNOR, buffer, three-state buffer |
| **Digital in and out** | Clock, digital input, digital button, game pad, number display, 7-segment digit and decoder, pull-up, pull-down |
| **Memory of a few bits** | SR latch, D latch, D, T and JK flip-flop, register, counter, shift register |
| **Choosing & computing** | Multiplexer, decoder, adder, number comparator, ALU |
| **Computers** | RAM, ROM, 6502 processor, terminal, screen with video RAM, RAM with a picture, television, keyboard |
| **Wiring** | Junction, net label, splitter, joiner, note |

**Analog and digital go together.** Wire a gate to an LED, or a potentiometer to a gate: Deeptronics translates between volts and bits.

**Net labels** save long wires: two labels with the same name are connected.

---

## All the shortcuts

| | |
|---|---|
| Double-click the canvas | Add a part |
| Double-click a group | Zoom into it |
| Double-click a title | Rename |
| Right-click a part, or ⋯ | Its menu |
| Shift-click, Shift-drag | Select several |
| Delete, Backspace | Remove what is selected |
| ⌘Z, ⇧⌘Z or ⌘Y | Undo, redo |
| ⌘C, ⌘V | Copy, paste |
| ⌘D | Duplicate |
| ⌘G, ⇧⌘G | Group, ungroup |
| ⌥⌘G | Frame |
| ⌘0 | Show everything |
| Space | Tidy up |
| P | Pause, go on |
| . | One step (while paused) |
| Esc | Drop the wire, close the search |
| Hold Shift | The full explanation of what the mouse is on |
| Hold the key left of 1 | Speak to the tutor |

---

## How true is it?

**What is simulated for real.** Analog circuits are solved for all voltages and currents, many thousand times a second, with the usual equations for diodes and transistors. Digital parts switch with delays. The simulator is tested against the formulas in the textbooks, and each circuit here has a test that it does what it says.

**What is simplified.** Real parts vary from one to the next, drift as they warm up, and pick up noise. Here they mostly don't. A resistor here is exact; from the shop it is off by up to 5 %. Nothing really breaks here; **Check** only tells you that it would.

**So** Deeptronics is good for understanding, and for trying an idea before you pick up the soldering iron. It doesn't replace the test on the bench. Above all, never use it to judge whether something is safe: see the [disclaimer](../DISCLAIMER.md). Sources end at 30 V, as no circuit here needs more than 12.

**If you want to know exactly**, read [How Deeptronics simulates](simulation.md): the equations of every part, how they are solved, how far the results are from the exact formulas, and what is left out.

---

## When something goes wrong

**It is slow.** Choose a slower speed, close parts you opened with Look inside, or pause what you don't need. Radio frequencies and real quartz crystals are heavy work for any computer.

**It says "no solution".** For some part of the circuit the program finds no voltages that fit together. Press **Check**, and undo your last changes one by one to see which of them causes it.

**I hear nothing.** Is there a loudspeaker in the circuit, and is it turned up? Is the speed "real time"? If you unplugged a headset, Deeptronics goes silent to be polite: press **Unmute**.

**The LED stays dark.** Is the circle closed? Is the LED the right way round? Is the resistor too large? **Check** knows most of these.

**A part is gone.** ⌘Z. Or ⌘0, in case it is only out of sight.

**The page doesn't open.** The program has to be running in the terminal. Another program may be using its address; then start it with another one, such as `-addr localhost:8780`.

**Something else.** Tell us in the [issues](https://github.com/Ruebennase/Deeptronics/issues). A saved circuit that shows the problem helps most.

---

The pictures in this guide were taken from the running program by `tools/guide.mjs`.
