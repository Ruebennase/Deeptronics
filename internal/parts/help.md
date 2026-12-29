# Deeptronics help

The UI shows these explanations: hover over anything for the short
version, hold Shift for the full one. The AI tutor reads them too.

How this file is read:
- `## name` starts a part (its name in patches, e.g. `resistor`). The
  text after it explains the part.
- `### in name`, `### out name` and `### ui name` explain a pin or value
  on the left, a pin on the right, or a control.
- In each of those, the first paragraph is the tooltip; the paragraphs
  after a blank line are the full explanation.
- `## common` explains pins and values that many parts share.

A test checks that every part, pin and value is explained here.


## common
Shared by many parts.

### in a
First input (or one end of the part).
### in b
Second input.
### out b
The other end of the part.
### out y
The output.
### in clk
Clock: the part acts at the moment this goes from 0 to 1.

Between those moments its other inputs may change as they like. That is
what makes large digital machines possible: everything has until the next
clock to settle.
### in en
Enable: 1 lets it work, 0 stops it. Not wired: it works.
### in clr
Clear: 1 sets everything to 0 at once, without waiting for the clock.
### in set
Set: 1 makes the stored bit 1 at once, without waiting for the clock.
### in load
1 takes over the number at d at the next clock.
### in d
The data to be stored.
### in oe
Output enable: 0 lets go of the output, so that other parts can use the same bus. Not wired: always on.
### in addr
The address: which word of the memory is meant.
### in cs
Chip select: 1 (or not wired) and this chip takes part; 0 and it lets go of the bus.
### in rw
1 reads, 0 writes (as on the 6502).
### out d
The data bus: the word at the address when reading; when writing, the number to be stored comes in here.
### out q
The stored value.
### out nq
The stored value turned round: always the opposite of q.
### in delay
How long the output takes to follow.

Real gates need a few nanoseconds (74HC: about 10 ns). It adds up along a
chain, and that is what limits the speed of a computer. Turn it up to
milliseconds, or slow the simulation down, and you can watch the signal
travel.
### ui bits
How many bits wide the pins are.
### ui inputs
How many inputs it has.
### ui addr
How many address bits: n bits reach 2ⁿ words.
### ui each
How many bits each of the small pins carries.


## battery
Holds a steady voltage between its two ends, whatever is connected (until
too much is asked of it).

Voltage always is *between* two points, like a height difference. A
battery is a pump that lifts charge from − to +. What then flows depends
on what you connect. Its inner resistance is why a battery's voltage sags
under load, and why a short circuit doesn't give infinite current.
### in -
The minus pole. Usually joined to ground.
### out +
The plus pole.
### in volts
The voltage with nothing connected.
### in inner
Inner resistance: a fresh 9 V block has about 2 Ω, an AA cell 0.15 Ω.

Under a load of I amperes the voltage drops by I × this.

## supply
A lab power supply against ground, with a single pin: saves the wire back.

The other pole is the ground, 0 V. A circuit with a Supply needs a Ground
somewhere, or the current can't come back.
### out +
The voltage, measured against ground.
### in volts
The voltage it holds.

## ground
The point all voltages are measured from: 0 V by agreement.

Every circuit needs one. All Ground symbols are the same point, joined
without a wire. In a real device it is usually the battery's minus pole
and the metal case.
### in 0V
0 volts.

## generator
Makes a repeating voltage: the lab instrument for testing how a circuit
answers.

Sine is the pure tone from which all other waves can be composed. Square
is digital life. Triangle and saw rise evenly, good for sweeping.
### in -
The reference end, usually on ground.
### out +
The signal.
### in wave
The shape of the wave.
### in hertz
Repetitions per second.
### in volts
Amplitude: from the middle to the top.

The full swing from bottom to top is twice this.
### in offset
A steady voltage added to it.
### in duty
For square and pulse: which part of the period is high.
### in inner
The generator's own resistance: 50 Ω for lab instruments.

## current
Pushes the same current through whatever is connected, at whatever voltage
that takes. The counterpart of a battery.

LED drivers and the insides of op-amps use them. Never leave one with
nowhere to go: its voltage would rise without limit.
### in -
The current goes in here …
### out +
… and comes out here.
### in amps
How much current.

## resistor
Resists: to push a current I through it takes the voltage V = R × I
(Ohm's law).

The mechanical twin is friction: force makes speed, and the energy
becomes heat (P = V × I). Resistors limit currents (an LED needs one),
divide voltages (two in a row) and turn currents into voltages.

The coloured rings are how real ones say their value: black 0, brown 1,
red 2, orange 3, yellow 4, green 5, blue 6, violet 7, grey 8, white 9.
Read them from the end where they sit close together:

- Rings 1 and 2 are digits: yellow 4, violet 7, so 47.
- Ring 3 is what to multiply by, as a number of zeros: red is 2 zeros, × 100. So 47 × 100 = 4700 Ω.
- The last ring, a little apart, is how exact it is: gold ± 5 %. It doesn't change the value.

Below 10 Ω there are no zeros to add, so ring 3 is a metal colour that
makes the number smaller: gold × 0.1, silver × 0.01. Brown, black, silver
is 10 × 0.01 = 0.1 Ω. So gold means × 0.1 as ring 3, but ± 5 % as the last.

Exact resistors (last ring brown, ± 1 %) have three digits and so five
rings. In the simulator a resistor has exactly the value you type. "Rings"
in the header turns the colours off and on.

Mind the letters: 100 mΩ is a tenth of an ohm, 100 MΩ is a hundred million.
### in a
One end. It doesn't matter which.
### out b
The other end.
### in ohms
The resistance. 1 kΩ lets 1 mA through per volt.
### in watts
How much heat it stands before it burns. Small ones: ¼ W.

Nothing burns here; the card warns you.

## pot
A resistor track with a wiper you slide along it. Volume knobs and dimmers
are potentiometers.

With the ends on a battery, the tap gives any voltage in between: a
voltage divider you can turn.
### in a
The end at position 0.
### out b
The end at position 1.
### out tap
The wiper.
### in ohms
The whole track from end to end.
### in position
Where the wiper is: 0 at a, 1 at b.

## capacitor
Two plates that hold charge: Q = C × V. It takes time to fill, so its
voltage cannot jump.

Mechanical twin: a spring (stretch it with charge, it pushes back with
voltage and gives the energy back). Through a resistor it fills to 63 %
in the time R × C, the basis of all simple timers. Steady current can't
pass, fast changes can: that makes it a filter.
### in a
One plate.
### out b
The other plate.
### in farads
The capacity. pF in radios, nF–µF in timers, mF in power supplies.
### in start
The voltage it begins with. Changing it charges the capacitor to that value at once.

## inductor
A coil of wire. Its magnetic field keeps the current going: to change the
current takes a voltage, V = L × (change of current per second).

Mechanical twin: mass. Force changes the speed, and once it moves it
wants to go on. Interrupt it suddenly and it makes a huge voltage (how a
spark plug works; put a diode across relay coils). With a capacitor it
swings back and forth, as a mass on a spring does: every radio is tuned
that way.
### in a
One end.
### out b
The other end.
### in henries
The inductance. µH in radios, mH in filters, H in big iron-core coils.
### in ohms
The resistance of its wire.

## transformer
Two coils on one iron core. A changing current in one makes a voltage in
the other, in the ratio of their turns.

Power stays the same: ten times less voltage, ten times more current. It
only works for changing currents, the reason why the mains is AC. The two
sides aren't connected electrically.
### in p1
Primary coil, first end.
### in p2
Primary coil, second end.
### out s1
Secondary coil, first end (same direction as p1).
### out s2
Secondary coil, second end.
### in henries
Inductance of the primary coil.
### in ratio
Turns of the secondary divided by turns of the primary: 0.1 makes 12 V into 1.2 V.
### in coupling
How much of the field reaches the other coil: 1 = all of it.

## crystal
A sliver of quartz cut like a tuning fork. Quartz is piezoelectric: bend
it and it makes a voltage, give it a voltage and it bends. So it can be
kept ringing electrically, and it rings at an extremely exact pitch.

In a watch it is 32,768 Hz = 2¹⁵: halve that 15 times and you have
exactly one pulse per second. Inside the simulation it is what it is in
reality: a mass (coil), a spring (tiny capacitor) and very little
friction (resistor), beside the capacity of its metal plates. It takes
thousands of swings to get going: about half a second in a watch.
### in a
One electrode.
### out b
The other electrode.
### in hertz
Its pitch. 32,768 Hz in watches, MHz in computers and radios.
### in quality
Q: how long it rings. A bell has about 1000, a watch crystal 20,000 and more.

After Q swings hardly anything is left. High Q means an exact pitch, and a
slow start.
### in motion
The electrical image of its springiness: a few femtofarads.
### in plates
The ordinary capacity between its electrodes.

## lamp
A thin wire that gets so hot that it glows.

Cold, it conducts ten times better than hot, so bulbs usually die in the
moment they are switched on. The light follows the heat, slowly: that is
why bulbs don't flicker much.
### in a
One contact.
### out b
The other contact.
### in volts
The voltage it is made for.
### in watts
The power it takes at that voltage.

## switch
Closed, it joins two wires. Open, it parts them. Click it.
### in a
One contact.
### out b
The other contact.
### in closed
Open or closed.

## button
A switch that is closed only while you hold it.

To make a logic 0 or 1 from it, add a pull-up or pull-down resistor: an
open contact alone is not a 0, it is nothing.
### in a
One contact.
### out b
The other contact.
### in pressed
Whether it is held.

## changeover
One wire goes to one of two others. Two of them switch a staircase light
from both ends.
### in com
The common contact.
### out up
Joined to com when the switch is up.
### out down
Joined to com when the switch is down.
### in to
Which way it points.

## relay
A coil pulls an iron arm that moves a switch. A small current switches a
large one, with no electrical contact between the two.

The first computers were built from relays (Konrad Zuse's Z3 had 2,600).
The coil keeps its current going when you switch it off, so give it a
diode in parallel.
### in c1
Coil, first end.
### in c2
Coil, second end.
### in com
The moving contact.
### out on
Joined to com while the coil pulls.
### out off
Joined to com while the coil is off.
### in ohms
Resistance of the coil.
### in pull in
The coil current at which the arm moves over. It lets go at about half of that.

## diode
Lets current through in the direction of the arrow only, for a toll of
about 0.7 V.

It turns AC into DC (a rectifier), and finds the sound in a radio wave.
Where two kinds of silicon meet, P and N, electrons only get across one
way: everything in electronics grew out of that.
### in a
Anode: the current goes in here.
### out k
Cathode: and comes out here (the end with the bar).

## led
A diode in which every electron that crosses gives off a grain of light.
Always put a resistor in series.

Below its voltage nearly nothing flows, a little above it far too much:
the resistor takes the rest of the voltage and sets the current.
R = (supply − LED voltage) / current. From 5 V, a red LED at 10 mA needs
(5 − 1.8) / 0.01 = 320 Ω.
### in a
Anode, the plus side (the longer leg).
### out k
Cathode, the minus side.
### in colour
Its colour, which also decides its voltage: red 1.8 V … blue 3.1 V.

Blue light has more energetic grains than red, so each electron has to
bring more voltage.

## zener
A diode made to break through backwards at an exact voltage. Used
backwards, behind a resistor, it holds that voltage.
### in a
Anode. In a voltage reference this is on ground.
### out k
Cathode. In a voltage reference the steady voltage is here.
### in volts
The voltage at which it conducts backwards.

## npn
A small current into the base lets a β times larger one flow from the
collector to the emitter.

As a switch: base current through a resistor on, and it conducts fully.
As an amplifier: keep it half open, and small changes at the base become
large ones at the collector. The base–emitter path is a diode: it takes
about 0.7 V.
### in b
Base: the control input. Give it a resistor in series.
### out c
Collector: the large current goes in here.
### out e
Emitter: both currents come out here.
### in beta
Current gain: collector current ÷ base current.

It differs a lot between two of the same type, so good circuits don't
depend on it.

## pnp
An NPN with every arrow turned round: it conducts when the base is about
0.7 V *below* the emitter.

Used on the plus side, for example to switch a load on from above.
### in b
Base: pull current out of it to open the transistor.
### out c
Collector: the large current comes out here.
### out e
Emitter: usually at plus.
### in beta
Current gain: collector current ÷ base current.

It differs a lot between two of the same type, so good circuits don't
depend on it.

## nmos
A voltage on the gate opens a channel between drain and source. The gate
is insulated: holding it takes no current at all.

Billions of these make a processor. The gate is a tiny capacitor, and
charging and discharging those is nearly all the power a computer uses.
An N and a P type together make a CMOS inverter, the simplest gate.
### in g
Gate: above the threshold (against the source), the channel conducts.
### out d
Drain: the side towards plus.
### out s
Source: usually on ground.
### in threshold
The gate voltage at which it begins to conduct.
### in gain
How strongly it conducts per volt above the threshold (squared).

Watch chips use tiny, weak transistors (µA/V²) to save the battery; power
switches have tens of A/V².
### in gate
Capacity of the gate: what has to be charged to switch it.

## pmos
The mirror image of the N type: conducts when its gate is *below* the
source, by the threshold. Its source usually sits at plus.
### in g
Gate: pull it low to switch on.
### out d
Drain.
### out s
Source: usually at plus.
### in threshold
How far the gate must be below the source.
### in gain
How strongly it conducts per volt beyond the threshold (squared).

P channels conduct two to three times worse than N channels of the same
size, so they are made wider.
### in gate
Capacity of the gate: what has to be charged to switch it.

## multiplier
Its output is X × Y divided by 10 V. In an analog computer 10 V stand for
the number 1, so 1 × 1 gives 1 again and nothing grows too large.

It makes squares (one signal at both inputs), changes a signal's loudness
with another, and lets equations bend back on themselves: without a
multiplier (or a bend) there is no chaos.
### in X
The first factor, plus or minus.
### in Y
The second factor, plus or minus.
### out out
X × Y / unit, with its sign.
### in unit
The voltage that stands for 1. In the AD633 it is 10 V.
### in limit
The output can't go further than this, up or down.
### in bandwidth
Faster signals come out smaller and late.
## analogswitch
Two wires that are joined while a voltage says so: the finger is replaced
by a circuit. Current goes through in both directions, as in a real
switch, but it has some resistance.
### in a
One contact.
### out b
The other contact.
### in on
The control voltage: above the threshold it counts as 1. Nothing flows into it. A digital output can drive it.
### in ohms
The resistance when closed: 50–100 Ω in chips like the DG212 or 4066.
### in threshold
From here up the control counts as 1.
### in closed
Whether a 1 or a 0 closes it.
## opamp
Output = (+ minus −) × about 100,000. Nobody uses it bare: a part of the
output is fed back to −, and then the output does whatever it takes to
make both inputs equal.

With that one rule you can work out nearly every op-amp circuit. Two
resistors make an amplifier with exactly the gain R2/R1. It can't go
beyond its supply voltages.
### in +
The non-inverting input: the output goes the same way.
### in -
The inverting input: the output goes the other way. Feedback comes here.
### out out
The output.
### in supply +
The most positive voltage the output can reach.
### in supply -
The most negative voltage the output can reach.
### in bandwidth
At this frequency its own gain is down to 1.

Gain × bandwidth is constant: an amplifier with gain 100 reaches a
hundredth of it.
### in slew
The fastest the output can move.

## comparator
High if + is above −, else 0. The door from the analog into the digital
world.
### in +
The voltage to be judged.
### in -
What it is compared with.
### out out
High if + is higher.
### in volts
The output voltage for "yes".
### in dead band
How far the inputs must cross before it changes its mind.

Without this (hysteresis) a slightly noisy voltage would make it flicker.

## timer555
Two comparators at ⅓ and ⅔ of the supply, a flip-flop, and a transistor
that empties a capacitor. From 1971, still made by the billion.

Blinker: the capacitor on thres and trig (joined), one resistor from vcc
to disch, a second from disch to the capacitor. Frequency ≈
1.44 / ((R1 + 2·R2) × C).
### in vcc
Supply, 4.5 to 16 V.
### in thres
Threshold: above ⅔ of the supply, the output goes low.
### in trig
Trigger: below ⅓ of the supply, the output goes high.
### in reset
Low holds the output low. Join to vcc if not used.
### in gnd
Ground.
### out out
The output: near vcc or near 0.
### out disch
Discharge: joined to ground while the output is low.
### out ctrl
The ⅔ point itself: change it, and the timing changes.

## speaker
You hear the voltage across it, through your real speakers.

It behaves like its resistance: 8 Ω is a heavy load for a transistor; put
a capacitor in series to keep steady current away. Sound is right at speed
×1; slower simulations sound lower, or not at all.
### in a
One contact.
### out b
The other contact.
### in ohms
Its resistance: 8 Ω for a loudspeaker, 32 Ω for headphones.
### in volume
How loud 1 volt is in your real speakers.

## watchmotor
The Lavet motor of a quartz watch: a coil, and a magnet the size of a
grain of rice which turns half round for each pulse. Gears make one second
of it.

The pulses must alternate: + then −. The same direction twice, and the
magnet stays where it is. That's why the watch circuit drives both ends of
the coil in turn.
### in a
One end of the coil.
### out b
The other end.
### in ohms
Resistance of the coil: thousands of turns of hair-thin wire.
### in start
What time the hands show at the start, in hours (10.15 = nine past ten).

## voltmeter
Shows the voltage between two points. It takes (nearly) no current, so you
can touch it to anything.

Below the present value: the average, the effective value (RMS) and the
frequency.
### in +
Measure here …
### in -
… against here. Not wired: against ground.

## ammeter
Shows the current that flows through it: cut the line and put it in
between.

It is as good as a wire. Never put it straight across a battery.
### in a
The current goes in …
### out b
… and out again.

## scope
Draws voltage against time: the eye of electronics. Up to four signals.

It waits until A rises through the trigger level and then draws, so a
repeating signal stands still. With slow simulations choose a time/div
that fits the *simulated* time.
### in A
Yellow. The trigger watches this one.
### in B
Blue.
### in C
Pink.
### in D
Green.
### in time/div
Simulated time per square; there are ten across.
### in level
The voltage at which A starts a picture.
### in trigger
Start each picture when A rises through the level, or just keep rolling.

## xyscope
Draws one voltage against another instead of against time: X moves the
light point sideways, Y up and down, and it leaves a glowing trail.

Two waves make a figure (a circle if they are alike and a quarter of a
swing apart); a part's current against its voltage makes its curve; a
circuit's two voltages show how it moves: a point at rest, a loop for a
steady swing, a tangle that never repeats for chaos.

A system that moves in steps (each value worked out from the last one)
is clearer in dots: wire its clock to Z and choose "dots when Z rises".
Then each step leaves one dot and the ways between are not drawn.
### in X
Moves the point to the right.
### in Y
Moves the point up.
### in Z
In dots mode: each time this rises through the level, a dot is drawn where the point is.

If a digital Z changes X or Y at the same instant, the dot is where the
point was just before. Drawing a line, Z does nothing.
### in glow
How long the trail glows, in simulated time. Long for attractors: the picture builds up.

At most the last 20,000 points are kept.
### in level
The voltage at which Z counts as risen.
### in draw
The whole path as a line, or single dots, one each time Z rises.


## not
The inverter: 1 becomes 0, 0 becomes 1.

Two transistors in CMOS. Three in a ring can't agree and oscillate.
## and
1 only when *all* inputs are 1. "If it rains and I'm outside, I get wet."
## or
1 when at least one input is 1.
## nand
AND turned round: 0 only when all inputs are 1.

Four transistors in CMOS, cheaper than AND. Every digital circuit there is
can be built from NAND alone; the Apollo computer did it with NOR.
## nor
OR turned round: 1 only when no input is 1.
## xor
1 when the inputs differ. With more than two inputs: when an odd number of
them is 1.

It is the sum of two bits without the carry, the heart of every adder.
## xnor
1 when the inputs are the same: compares bits.
## buffer
Passes the bit on unchanged. Makes a weak signal strong, or a delay.
## tristate
Passes the bit on while enabled, else lets go of the wire completely:
neither 0 nor 1.

So many chips can share one bus, as long as only one speaks at a time. If
two do, the wire turns red: a fight, in reality a short circuit.
### in a
The data.
### out y
The bus.

## clock
A perfect square wave between 0 and 1.

It stands for a finished quartz oscillator. To see how one works inside,
open the quartz patches.
### in hertz
Beats per second.
### in duty
Which part of each beat is 1.
### in run
Let it run or stop it. ⏵ on the card; "tick" gives a single pulse while stopped.
### out clk
The clock.

## input
A digital source you set by hand. One bit: click it. More bits: click the
single ones, or type the number.
### in value
The number it gives out.
### out y
The bits.

## key
A digital button: 1 while held, else 0. Clean, without a bounce.
### in pressed
Whether it is held.
### out y
1 while held.

## hexdisplay
Shows the number on its input as lamps (binary), hexadecimal and decimal.

Hexadecimal is binary in handy packages: each digit stands for four bits,
0–9 and then A–F for 10–15.
### in a
The number to show.

## seven
Seven bars (a–g) that make a digit.

Order: a top, b and c right, d bottom, e and f left, g middle.
### in a
Top bar.
### in b
Right, upper bar.
### in c
Right, lower bar.
### in d
Bottom bar.
### in e
Left, lower bar.
### in f
Left, upper bar.
### in g
Middle bar.

## gamepad
Eight keys that you can hold, several at once: for one player or two.

Click it (or a screen with video RAM), then use the keyboard: W and S for
the player on the left, the arrows for the one on the right, space and
Enter. Or hold the keys on the card with the mouse.
### in value
The keys held now, as a number.
### out y
One bit per key: 0 W, 1 S, 2 up, 3 down, 4 left, 5 right, 6 space, 7 Enter. For a computer's bus put a three-state buffer behind it.

## sevendecoder
Knows which bars make which digit: a 4-bit number in, seven bars out (0–9,
then A–F).

It is only a table; you can build it from gates, or from a small ROM.
### in n
The number, 0–15.
### out a
Top bar.
### out b
Right, upper bar.
### out c
Right, lower bar.
### out d
Bottom bar.
### out e
Left, lower bar.
### out f
Left, upper bar.
### out g
Middle bar.

## pullup
Holds a wire at 1, but so weakly that anything else wins. For buses, and
for buttons that connect to ground.
### in y
The wire to be held.

## pulldown
Holds a wire at 0, but so weakly that anything else wins. For buses, and
for buttons that connect to plus.
### in y
The wire to be held.

## srlatch
The simplest memory: set makes it 1, reset makes it 0, neither: it
remembers.

Inside are two NORs, each holding the other in place. Open the latch patch
to see the loop.
### in s
Set.
### in r
Reset.

## dlatch
While en is 1 it is transparent: q follows d. When en falls, it keeps the
last value.
### in d
The data.
### in en
1: follow; 0: hold.

## dff
Takes a snapshot of d at the moment the clock rises, and holds it until
the next one.

Two latches in a row, one open while the other is shut. All registers,
counters and processors are made of these.
### in d
What to remember.

## tff
Changes over at every clock while t is 1. So its output has half the
clock's frequency.

Fifteen in a row turn 32,768 beats per second into one: the quartz watch.
Connect nq to the next clk and the chain counts up in binary.
### in t
Toggle: 1 (or not wired) changes over at the clock, 0 holds.

## jkff
j sets, k resets, both change over, none holds.
### in j
Set at the next clock.
### in k
Reset at the next clock.

## register
Several D flip-flops with one clock: remembers a number.

A processor's A, X and Y are registers. With load at 0 it ignores the
clock.

## counter
Counts the clock: a register whose next number is its own plus one.
### in down
1: count down.
### out carry
1 while it stands at its last number: enable the next counter with it.
### in modulo
After how many counts it starts again at 0. 0: only when the bits are full.

10 makes a decimal digit, 60 seconds or minutes.

## shift
Every clock moves all bits one place up and takes a new one in at the
bottom.

Turns bits that come one after another into a number, and back: that is
how all serial cables work, USB too. Shifting by one also doubles the
number.
### in ser
The bit that comes in.
### out out
The bit that falls out at the top.

## mux
A selector switch: passes on the input whose number is at sel.

Whenever a computer decides *which* number goes somewhere, there is a
multiplexer.
### in sel
The number of the input to pass on.
### in 0
Input 0.
### in N
Input N.

## decoder
Turns a number into one line out of many: output number a is 1, all
others 0.

It selects which memory chip an address belongs to, and which step of an
instruction it is.
### in a
The number.
### out yN
1 when the number is N.

## adder
Adds two binary numbers, as in school: column by column with a carry.

One bit is two XORs, two ANDs and an OR (open the adder patch). For a − b,
invert b and put 1 into cin: that's all subtraction is.
### in a
First number.
### in b
Second number.
### in cin
Carry from the column before (usually 0).
### out sum
The sum.
### out carry
The carry out of the highest bit.

## compare
Says which of two numbers is larger.
### in a
First number.
### in b
Second number.
### out less
1 when a < b.
### out equal
1 when a = b.
### out more
1 when a > b.

## alu
The arithmetic and logic unit: works out everything at once and op selects
which result comes out.

op: 0 add, 1 subtract, 2 AND, 3 OR, 4 XOR, 5 shift left, 6 shift right,
7 pass b on. Carry works as in the 6502: when subtracting, 1 means "no
borrow", so put 1 into cin for a plain a − b.
### in a
First number.
### in b
Second number.
### in op
What to do, 0–7.
### in cin
Carry in. For a plain subtraction it must be 1.
### out y
The result.
### out carry
The carry (or the bit shifted out).
### out zero
1 when the result is 0. That's how a computer finds out whether two numbers are equal.
### out neg
The highest bit: 1 for negative numbers (two's complement).
### out over
Overflow: the result doesn't fit as a signed number.

## ram
A table of numbers you can read and write. Forgets everything when it is
switched off.
### in clk
A write (rw = 0) happens while this is 1, as on a 6502 bus. Not wired: whenever rw is 0.

## rom
A table of numbers that is only read: a program, a character set, or any
logic function at all (the inputs are the address).

Type the contents on the card: hex numbers ("A9 01 8D …"), or choose
"6502" and write assembler: labels, `.org`, `.byte`, `.word`, `name =
$8000`. The program starts at the label `start`.
### ui language
Hex numbers, or 6502 assembler that is translated for you.

## cpu6502
The MOS 6502 of 1975: 3,510 transistors, 25 dollars instead of 200, and so
the start of home computers. Every clock cycle here does exactly what the
real chip does on its bus.

It only ever does one thing: put out an address, read or write one byte.
The card shows its registers: A (accumulator), X and Y (index), SP (stack
pointer), PC (program counter) and the flags. It needs a reset pulse and
memory with a program at the end of its address space.
### in clk
The clock. Up to about 1 MHz here (as the original).
### in reset
1 resets. Then it reads its start address from $FFFC.
### in irq
Interrupt request: 1 interrupts the program (if it allows that).
### in nmi
Interrupt that can't be refused: when it goes to 1.
### in rdy
0 makes it wait. Not wired: it runs.
### out addr
The address bus: 16 bits, so 65,536 bytes.
### out rw
1 while it reads, 0 while it writes.
### out sync
1 while it fetches the first byte of an instruction.

## terminal
A text screen and a keyboard for a computer.

Address 0: write a character code to print it; reading gives the last key.
Address 1: bit 7 is 1 while a new key waits. Click it and type.
### in addr
0: characters; 1: is there a key?
### in clk
A write (rw = 0) happens when this falls, as on a 6502 bus.

## video
A colour screen with a memory of its own, as in the Apple II or the
Commodore 64: what the computer writes there is the picture.

One byte per pixel, row by row from the top left: address = y × pixels per
side + x. The low four bits are the colour: 0 black, 1 white, 2 red, 3
cyan, 4 purple, 5 green, 6 blue, 7 yellow, 8 orange, 9 brown, A light red,
B dark grey, C grey, D light green, E light blue, F light grey.

60 times a second it shows the finished picture. In slow motion or paused
you see each pixel the moment it is written. A program can read the memory
too, to find out what is at a place. Click the screen to play with the keys
of the game pad.
### in addr
Which pixel: 10 bits for 32 × 32, 12 for 64 × 64, 14 for 128 × 128.
### in clk
A write (rw = 0) happens while this is 1, as on a 6502 bus. Not wired: whenever rw is 0.
### out frame
Goes to 1 for 1.5 ms, 60 times a second, when a new picture begins. Wired to nmi of the 6502 it gives a game its beat.
### ui side
How many pixels across and down. More pixels need more memory and more time to fill.

## picture
The main memory of a home computer of 1977 with the circuit that shows it
on a television, as in the Apple II. Every program that writes into the
right place writes on the screen.

- Text: 40 x 24 characters from $0400 (second page: $0800), one byte each.
  Highest bit 1: normal; $00-$3F dark on light; $40-$7F flashing.
- Coarse graphics: the same bytes as two blocks each, 40 x 48 in 16 colours.
- Fine graphics: 280 x 192 dots from $2000 (second page: $4000), 7 dots per
  byte. Their colour comes from how a colour television misreads them: dots
  in even columns are violet or blue, in odd ones green or orange, two side
  by side white. A byte's highest bit chooses the pair.

The lines are not in order in memory: line n of the text begins at $400 +
$80 x (n and 7) + $28 x (n / 8). That saved a chip. Click it to type.
### in addr
The address: 16 bits.
### in clk
A write (rw = 0) happens while this is 1, as on a 6502 bus. Not wired: whenever rw is 0.
### in text
1: text; 0: graphics. Not wired: text.
### in mixed
1: with graphics, the last four lines are text all the same.
### in page2
1: shows the second page.
### in fine
1: fine graphics; 0: coarse.

## tv
A black and white television, with a green tube like many computer
screens. A beam of electrons runs over the screen from left to right, line
by line, 60 pictures a second. You only tell it when to be bright. Slow the
simulation down to watch it.

A line takes 63.5 millionths of a second, a picture 262 lines. Without the
pulses it runs too slowly and the picture tumbles, as they did.
### in picture
1: the beam is bright.
### in line
A pulse here starts a new line (horizontal sync).
### in field
A pulse here starts at the top again (vertical sync).

## keyboard
A keyboard with capitals only, like that of the first home computers. Click
it (or the computer's screen) and type, or paste a whole program.

Escape is 27, Return 13, the arrow to the left (or Backspace) 8, Control-C 3.
### in wait
While this is 1, pasted text waits: wire it to the flip-flop that says "a key is waiting". Keys typed by hand don't wait. Not wired: pasted keys follow each other slowly, 25 a second.
### out key
The character's code, 7 bits (ASCII).
### out new
A pulse of 20 µs for each key.

## junction
A solder dot: every wire that ends here is joined. Drop a wire from one
pin on another pin of the same side, and one appears by itself.

Draw wires from its dot; move it by the ring around it. As long as nothing
is wired to it, it is large and bright. Tidy up removes it then.
### in a
Joined with b.
### out b
Joined with a.

## label
A name for a wire. All labels with the same name, anywhere in the patch,
are joined without a drawn wire.

For things that go everywhere, like the clock and the supply.
### in a
The named wire.
### out b
The same wire, on the other side.

## split
Takes a bus apart. No electronics: just the single wires.
### in bus
The bus.
### out N
From bit N up.

## join
Bundles wires into a bus. It works both ways, as a splitter does: it is
only wires.
### in N
From bit N up.
### out bus
The bus.

## note
A card with text: double-click to write.


## app
The parts of Deeptronics around the canvas: the header, the patch
controls and the AI panel. (Not a node type; the UI looks these up
here.)

### ui more
The values you rarely change: a gate's delay, a resistor's power rating, how many inputs or bits it has.

### ui check
Look the circuit over: pins that nothing drives, two outputs on one wire, no ground, too much current. Click a finding to see its part.

### ui connectto
Wire this pin without dragging across the patch: type part of a part's or pin's name, pick it with the arrows and Enter (or click it).

The list holds every pin with the same number of bits, inside groups too.
Another way: click a pin's dot (without dragging), and the wire waits on
the pointer; pan and zoom as you like, then click the other pin (Esc or a
click elsewhere lets it go).

### ui delwires
Remove the wires at this port (the nodes stay).

### ui fixport
Fix this port's place: it becomes the last of the fixed ports (its dot turns round; loose ones are square, and always below the fixed ones). Fixed ports keep their order whatever the layout does; drag one to move it among them.

### ui unfixport
Let the layout place this port again (where its wires inside run best). It stays a port, named or not.

### ui nameport
Name the port, or rename it. Empty takes only the name away: the port stays, fixed or loose as it was (Remove port takes the port away).

### ui removeport
Remove this pin: its wires go straight to the parts inside again. The circuit stays the same.

### ui portoff
Cut this pin off, or join it again. Off, its dot glows red and its wires stay but carry nothing (drawn faint and dotted), as if a leg of the part were bent up.

The way to test "what if this weren't connected?" and to bring it back.
Saved with the patch.

### ui deadwire
A dead wire: it is in the patch but carries nothing, because a pin it names is gone (a chip was given fewer inputs) or because the two ends have different numbers of bits. Its red stub with ✕ sits at the end that is still there. Click it to see where it came from and to delete it. If the pin comes back, the wire works again.

### ui cardmenu
This card's menu (also on a right-click anywhere on the card): a note, rename, duplicate, delete.

### ui lookinside
Swap this part for what is in it: a group with the same pins, made of simpler parts. All wires stay, and the circuit goes on running.

It goes one level at a time: a counter opens into flip-flops and gates, a flip-flop into gates, a gate into transistors. Look inside again there, as deep as it goes. A large memory opens into two of half the size, until the cells are few enough to see.

The inside is built from this part's own settings: a different pitch of a quartz gives another coil, a ROM's contents another pattern of transistors. It is a copy: changing the parts inside doesn't change the closed part's settings.

Parts that remember start again from 0. Transistors take much more computing than a finished gate, so a circuit with many of them runs in slow motion: open what you are curious about, and leave the rest closed.

Close again (in the group's menu) puts the simple part back.

### ui cardnote
A note on this card: what it does, why, a to-do. Double-click it to edit; ⋯ → Note… to write one.

Plain text, line breaks as you type them; ⌘Enter or a click outside
keeps it, Esc cancels, an empty note is removed. The card only grows
by its note when it has one. Saved with the patch; the copilot reads
notes and writes them instead of long names.

### ui rename
Give the card a name of its own, shown instead of its type (double-clicking the title does the same). Empty: the type's name again.

### ui duplicate
Copy the card, 40 px down and right (⌘D copies all the selected ones). A group is copied with everything inside it, nested groups too.

Wires between the copies are kept; wires from outside are not (wire
the copies yourself). The copies are selected afterwards.

### ui delete
Remove the card and its wires (Delete or Backspace with it selected).

### ui patches
The files in the circuits folder, under their file names: the examples and
your own. A file you put there shows up by itself. Pick one and click Load.

### ui load
Load the patch chosen in the list. The current patch is replaced, but
it was autosaved: your last session always comes back on the next
start.

### ui browse
Look at the patch chosen in the list, read-only, in this window: the live patch plays on and stays as it is.

Open a second window (same address) and browse there, to borrow from
another patch while yours runs: pan, zoom, open and fold groups, read
the notes and tips, select and ⌘C, then ⌘V in the live window. Nothing
you do here is saved or sent: edits, sound and the AI are
off, scopes and meters stay empty. The address remembers the patch, so
a reload stays there.

### ui backlive
Leave the read-only view: this window shows the live patch again, which you can edit.

### ui save
Save the current patch under a name (in the circuits folder). Blanks and
umlauts are fine; the file gets exactly this name.

Afterwards it says where the file is. If it could not be saved, it says
so and why.

It asks before it replaces another circuit. Patches are plain JSON
files: you can copy them, share them, or keep them in git.

### ui new
Start with an empty patch.

### ui meters
How loud the loudspeakers in the patch are, in your real ones.

### ui clip
Lights when the sound went above full scale and was cut off. Turn a loudspeaker's volume down.

### ui muted
The audio devices changed, so Deeptronics went silent: press Unmute when you like to hear it again.

This happens when you unplug a headset or pick another device: macOS goes
on with the built-in speakers at their own volume.

### ui fit
Show the whole patch (⌘0 does the same).

The patch can't get lost: panning and zooming always leave part of it in the window, and zooming out stops a little past the point where all of it fits.

### ui engine
How large the circuit is and whether the sound reaches the sound card in time.

### ui callmode
Your microphone belongs to a Bluetooth headset, which goes into call mode (low quality both ways) while you hold Talk.

### ui ai
Open or close the AI tutor: ask how something works, or let it build, measure and find faults.

### ui provider
Which AI answers: OpenAI or Claude (Anthropic).

Only providers with an API key appear here: enter one with 🔑.

### ui keys
Enter, replace or forget the API keys for the tutor.

A key is checked with its company (that costs nothing) and works at once.
One that is refused or can't be checked isn't taken; the one before stays.
It is stored nowhere, neither on disk nor in the browser: it lives in the
memory of the program until you quit it, so you enter it again after the
next start. If you'd rather not, set OPENAI_API_KEY or ANTHROPIC_API_KEY
before starting. A key entered here goes first.

### ui model
Which model of that provider is used. Click for the list of all that your
key can use, or type a name.

Bigger models build better circuits but cost more and take longer per
request. Claude comes as Haiku (cheapest), Sonnet and Opus.

### ui newchat
Start a new conversation. The patch stays as it is; the AI just forgets
what was said.

Do this whenever you turn to something new: the AI reads the whole
conversation again with every step, so a long one costs more.

### ui usage
What this answer took. Tokens are pieces of words, about four letters
each; the company bills by them.

With every step the AI reads the whole conversation again. What it still
knows from the step before is "cached" and costs only a small part of the
normal price. What it writes, its thinking included, costs most per token.
When a conversation gets long, its older part is replaced by a summary.

### ui prompt
What you want, in your own words: "how does this work?", "build me a blinker with a 555", "why doesn't the LED light?", "give me an exercise about transistors".

Enter sends, Shift+Enter starts a new line. Select parts or a wire first and
"this" means them (the line above the box shows it). Each request costs a little from your API account.

### ui about
What the tutor will be told with your next question: what you have selected, and where you are.

Select a part or a wire and "this" means it. With nothing selected the
question is about the group you have zoomed into, or the whole circuit.
The tutor also learns what you changed since its last answer.

### ui point
Go to what the tutor pointed at; it lights up for a few seconds.

### ui offer
Open this circuit. You are asked first, since it takes the place of the one on the canvas.

### ui send
Send the request; while the AI works this becomes Stop. All it did for one request is undone with one ⌘Z.

### ui mic
Hold to speak a request; let go and the text appears in the box. The key left of 1 (` or §) works too.

The recording goes to OpenAI for transcription (with your OpenAI key,
whichever AI you use), at most 60 seconds, and only while you hold.

### ui autosend
On: what you said is sent to the copilot as soon as it is written out, without pressing Enter.

Faster, but a misheard word goes straight to the AI. Off (the default)
lets you read and correct the text first.

### ui undopatch
Undo the last change to the patch (⌘Z); the tip names it.

What one undo takes back: one edit, one drag of a value or a card, one
text typed, or everything the AI did for one request. The circuit runs on
meanwhile: capacitors keep their charge, counters their number.

Not undone: switches you flipped and buttons you pressed, and loading or
saving patches. It keeps 200 steps and starts again when you load a
patch. In a text field, ⌘Z undoes your typing there instead.

### ui redopatch
Redo the last change you undid (⇧⌘Z or ⌘Y); the tip names it. A new
change after an undo drops what there was to redo.

### ui tidy
Arrange the level you are at, then every level around it. The button and the Space key do the same.

The patch also arranges itself when its wiring changes, a wired part goes
or changes its size, or a group is opened: the wired parts glide to their
places. Parts without a wire stay where you put them. Only Tidy up, or
loading a circuit, places those too, and Tidy up removes junctions without
a wire. The node you acted on stays exactly where it
is on screen; the others make room around it. Parts are placed in
columns from left pins to right pins, with as few crossing
wires as possible, and wires are routed around nodes in straight runs.
Wires from one output run as a trunk that branches, with a dot at each
split; wires from different outputs never share a line.

Dragging a node is a hint: let go, and it stays where you dropped it
while the others arrange around it (its place says which column and
which order). A wire drawn straight and dimmed is waiting for its route.

Drag nodes onto a group (its card, folded or open, or into an open
group's box) and they move into it; drag them out of a group's box and
they move to wherever you let them go. The group they would go into is
outlined while you drag (the whole canvas, when they would go out to
the level you are at). Their wires stay as they are: a wire that now
crosses a group's edge shows as a dot on it.

Space arranges the level you are at: the innermost group you have
zoomed into (or the patch), keeping the node nearest the middle of the
screen in place, and then each level around it.

### ui group
Pack the selected nodes into a group (⌘G or Ctrl+G).

Select several nodes with Shift-click, or Shift-drag a box around them.
Wires stay as they are, so the circuit stays the same: a wire
that crosses the new group's edge shows as a dot on it. Zoom in to look inside,
or open it in place with ▸; Ungroup on the group unpacks it again.

### ui frame
Put the selected nodes into a frame (⌥⌘G): a tinted area with a title that keeps them together for the eye. The circuit doesn't change.

A frame is always open and you work inside it as on the canvas: drag
nodes in and out, wire straight to them (a frame has no ports),
double-click its empty area to add a node there. Name it by
double-clicking its title; ⋯ gives its colour, a note, Duplicate (with
everything in it), Make it a group, and Remove frame (the nodes stay).
Tidy up keeps a frame's nodes together.


### ui play
Let time run in the circuit, or stop it. Shortcut: P.

Stopped, everything stays as it is: voltages, charges, counters. You can
measure and rewire at leisure.

### ui step
While stopped: go on by one event (the next gate that switches, or the next small step of the analog solver). Shortcut: . (full stop)

### ui speed
How fast time runs in the circuit, from 100 times faster than real to 10 ns per second.

Electronics is fast. A gate takes ten billionths of a second; at 10 ns per
second you can watch the bits walk through it. Beside it, the share of that
speed really reached is shown when the computer can't keep up with what you asked for (many analog
parts at high frequencies are hard work).

### ui simtime
How much time has passed in the circuit.

### ui simslow
The circuit is too much work for this computer at the speed you chose: it
runs at this share of it. Pick a slower speed, or close groups opened with
"Look inside". If it says "no solution", press Check.

### ui vdd
The supply voltage of the digital parts: what a 1 is worth in volts. 5 V was usual in the days of the 6502; 3.3 V today; a watch has 1.5 V.

### ui restart
Switch the power off and on again: all capacitors empty, all memories cleared, time back to 0.

### ui flow
Show the current as moving dots. They move with the current's direction (plus to minus); more current, faster.

Plus to minus is how every schematic counts. It was agreed on before
anyone knew of electrons. Those are negative and move the other way, very
slowly: less than a millimetre a second in an ordinary wire.

### ui legend
What the wires' colours, dashes and dots mean, with the volts of this circuit. Click again to close it.

### ui disclaimer
Deeptronics is for learning with harmless, low-power electronics only. Read what it must not be used for.

### ui rings
Show the resistors with their colour rings, as on real ones, or as plain symbols. Point at a resistor to read its rings.

### ui wire
What this wire carries now: its voltage against ground and the current through it.

Colour: grey 0 V, warmer the higher the voltage, blue below ground. A
digital wire is grey at 0 and warm at 1. Full colour is the highest voltage
in the circuit now. Thick and turquoise: a bus. Dashed: nothing holds it at
any voltage (it floats). Red and flashing: two outputs fight over it. Faint
and dotted: one of its pins is cut off. The button **Wires** in the header
shows all of this as a legend.

## cluster
A circuit packed into one card with its own pins, like a chip.
Zoom in to see and edit what's inside.

Make one by selecting nodes (Shift-click, or Shift-drag a box around
them) and pressing **Group** (or ⌘G). Wires that crossed the selection
become the group's pins. Inside, each pin is a card of its own:
rename it to rename the pin, move it up or down to reorder them.

**Save** puts the group in your library (the parts folder); saved
groups appear in the add-node finder, so you can reuse them, and put
groups inside groups: transistors make a gate, gates make an adder,
adders make an ALU, and so on up to a computer.

### ui fold
Unfold: show what's inside at full size, in place (the nodes around make room). Fold: back to a card with a miniature.

The layout is redone for you and the view stays on the group: it zooms out if the unfolded group wouldn't fit. Folding right after brings back the view you had.

### ui implicit
A wire crossing the group's edge: it runs straight to a node inside, without a Group input or output. One dot per source (square: the layout places it).

Draw a wire from or to it like from any port. From outside, an output dot stands for the node inside it comes from, an input dot for the inputs it reaches inside; from a node inside, the other way round. Unfolded, the dots disappear and the wires simply cross the border. Hover to see where the wire comes from. Double-click a dot to name it (it becomes a port of the group), or right-click it and Fix here (its dot turns round: it is then the last of the fixed ports, and can be moved among them).

### ui edgegrip
Every fixed port, named or not, has this grip (shown while hovered): drag up or down to move the port to another place among the fixed ones (let go below the loose ones, it becomes the last fixed one). A name drags the same way. Its dot draws wires.

### ui edgeport
A port of this group, on its edge: wires from outside end at its dot, and inside they go on from where its name is.

Loose (a square dot), its place follows the layout (where its wires inside run best); right-click it and Fix here to fix its place in the order: its dot turns round, and it becomes the last of the fixed ports. A fixed port moves among the fixed ones when you drag its name (an unnamed one: the grip ⋮ just outside its dot, shown while you hover it; or the dot with ⌥) up or down along the edge. Fixed ports always come first, in the order you gave them, the loose ones below them (in the order with the fewest crossed wires); within that order the layout slides each one up or down to sit straight across from its wires where there's room, never closer than the usual spacing, and arranges the nodes inside to suit. Wires run straight from the edge into the box and bend inside it: a narrower card scales the contents down rather than letting wires bend outside. Let go below loose ones, it becomes the last fixed one, just above them; they stay loose. Loose ports don't move by dragging. Dragging from its dot always draws a wire, never moves it: to a node outside, or to one inside (a wire to or from its port node). Right-click it for Fix here / Let the layout place it, Name or Rename, Remove port, Connect to… and Delete its wires. Double-click a port to name or rename it; an unnamed dot gets a name that way and becomes a port of its own (what a group saved to the library has). Empty the name to take only the name away (the port stays, fixed or loose as it was); Remove port takes the port away: the wires become direct again. 

### ui opaque
Opaque: draw this group as a plain card, like any other node: its ports are rows at the top (wires running straight to a node inside get a row too, dim, named after the port they reach), no miniature, no unfolding. Choose it again in the menu (✓) to switch back at any time; nothing inside is lost or locked. A group saved to the library keeps this setting.

### ui oncard
Show this node's control on its group's card too: folded (or opaque), the group shows it below its miniature, under the node's name, and it works there just like here (switches, lamps, displays, meters, scopes). Not while the group is open: then the node itself is at hand. Choose it again (✓) to take it off the card.

### ui face
A control from inside this group, shown on its card (Show on card, in that node's ⋯ menu): it works just like the node itself.

### ui addport
Add a port to this group's edge, with no wire yet. It is blank (a grey dot): any wire fits it, and its first wire, from outside or inside, decides how many bits it has; when its last wire goes, it is blank again. It gets a name of its own (in 2, out 3 …: double-click it to rename) and is fixed as the last fixed port of its side. Remove port in its menu takes it away again.

### ui cmenu
The group's menu (also on a right-click anywhere on the group): a note, rename, duplicate (with everything inside), delete; save it to your library, ungroup it (⇧⌘G with the group selected), make it opaque. Below: how many nodes are inside.

### ui framearea
The frame's nodes. Work here as on the canvas: drag nodes in and out, wire straight to them, double-click the empty area to add one.

### ui tint
The frame's colour: its title bar and a light wash behind its nodes. Only for your eyes.

### ui togroup
Turn this frame into a group: it can fold, get ports and go into your library. Its nodes and wires stay as they are.

### ui unframe
Remove the frame and keep its nodes, where they are, at the level the frame was on (⇧⌘G).

### ui mini
What's inside, in miniature: the group's nodes and wires, scaled to fit.

Zoom in (or double-click the group) until the box shows the grid and a bright border: then you edit inside it right here. Drag nodes by their title, change values, wire them; double-click the empty grid to add a node inside. Drag a wire from a node inside out to empty space beyond the group and the group gets a new port, wired inside and open outside; drag one from outside into the empty grid for a port the other way. Drag the group itself by its title.

### ui resize
Drag to make the folded card bigger or smaller; double-click for the default size.

A bigger card shows what's inside bigger, so its meters and scopes come alive at a lower zoom. The size is saved with the patch.

### ui save
Save this group to your library, under its name.

A saved group can't keep wires to nodes outside it, so each wire that
crosses its edge first gets a port of its own, named after the input or
output it leads to (in the patch too; the sound doesn't change).
Saved groups appear in the add-node finder (double-click the canvas)
under "Saved groups". Saving under an existing name replaces that
library entry; groups already placed in patches don't change.

### ui closeagain
Put the simple part back in the place of this group: it was made by "Look inside". The wires at its pins stay. What you changed inside is gone (undo brings it back), and what it remembered starts from 0.

### ui ungroup
Unpack the group: its nodes move back out and wires become direct again. Shortcut: ⇧⌘G with the group selected.

A pin that joined several parts stays as a junction dot.


## cin
Inside a group: one of the pins on its left edge. Outside and inside are
the same wire.

Its label is the pin's name (double-click the title to rename). Left or
right is only a matter of drawing: current passes both ways. A note on
this card (⋯ → Note…) is shown when you hover the pin outside.
### in in
The outside of the pin (hidden inside).
### out out
The pin, seen from inside the group.
### ui kind
How many bits the pin has. "any (first wire)": blank until its first wire decides (and blank again when its last wire goes).

## cout
Inside a group: one of the pins on its right edge. Outside and inside are
the same wire.

Its label is the pin's name (double-click the title to rename). Left or
right is only a matter of drawing: current passes both ways. A note on
this card (⋯ → Note…) is shown when you hover the pin outside.
### in in
The pin, seen from inside the group.
### out out
The outside of the pin (hidden inside).
### ui kind
How many bits the pin has. "any (first wire)": blank until its first wire decides (and blank again when its last wire goes).
