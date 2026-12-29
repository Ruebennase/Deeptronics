# How Deeptronics simulates

This page is for those who want to know what is behind the picture: which physics is in it, how the equations are solved, how exact the result is, and what is left out. You can then judge for yourself what to trust.

If you only want to use Deeptronics, [the guide](guide.md) is the better place.

1. [In short](#in-short)
2. [The analog side](#the-analog-side)
3. [Time steps](#time-steps)
4. [The parts and their equations](#the-parts-and-their-equations)
5. [The digital side](#the-digital-side)
6. [Where the two meet](#where-the-two-meet)
7. [Real time](#real-time)
8. [How exact is it?](#how-exact-is-it)
9. [What is left out](#what-is-left-out)
10. [What you can conclude, and what not](#what-you-can-conclude-and-what-not)
11. [Where to look in the code](#where-to-look-in-the-code)
12. [Sources](#sources)

---

## In short

- **Analog circuits** are solved the way SPICE does it: Kirchhoff's current law at every net (modified nodal analysis), Newton's method for the curved parts, and the trapezoidal rule through time, with steps that adapt to the error. The voltages and currents you see come out of these equations. Nothing is animated for show.
- **Digital circuits** are simulated by events: a gate's output changes a moment after its input. That is far cheaper than solving equations, and it is what makes a whole computer possible.
- **Both run on one clock** and influence each other in both directions.
- The equations of the parts are the **simple textbook models**. They get the behaviour right, and the numbers about right. They are not the detailed models a manufacturer gives for one particular type.

The simulator was written for Deeptronics, in Go. It uses SPICE's methods but none of its code.

---

## The analog side

### Nets and Kirchhoff

A *net* is everything joined by wire: one voltage. The unknowns are the voltage of every net against ground, and in addition the current through some parts (coils, for instance).

There is one equation for each net: the currents that flow out of it add up to zero. For a net $`n`$ with resistors to its neighbours $`m`$:

```math
\sum_m \frac{v_n - v_m}{R_{nm}} = i_n
```

where $`i_n`$ is what sources push in. A coil adds an equation of its own, $`v_a - v_b = R\,i + L\,\frac{di}{dt}`$. All together this is a linear system

```math
A\,x = b
```

with one row and one column for each unknown.

**Solving it.** By LU factorisation in 64-bit floating point. The matrices are mostly zeros, so the order of elimination is planned once: pivots within a factor of 100 of the largest in their column are allowed, and among them the one that creates the fewest new entries is taken (Markowitz). The plan is replayed at every step with new numbers, and made anew when a pivot gets too small.

**Islands.** Nets joined by analog parts form an island. Ground and digital wires don't join islands. Each island has its own matrix and its own time steps, so a slow part of a circuit isn't held up by a fast one elsewhere.

**Without a ground**, voltages are only relative and the matrix would be singular. One net of each floating group is then tied to 0 V by a conductance of 1 mS. As no current can return any other way, this changes no voltage difference.

**A tiny leak** of 1 pS (a resistor of 10¹² Ω) goes from every net to ground. (SPICE does the same across every junction.) It keeps nets with nowhere to go solvable. The net between a coil and a capacitor in series is spared, because even this would be felt by a quartz crystal.

### Curved parts: Newton's method

A diode's current isn't proportional to its voltage. So it is replaced by its tangent at the present guess $`v_k`$, which is a resistor and a current source:

```math
i(v) \approx i(v_k) + i'(v_k)\,(v - v_k)
```

The linear system is solved, the answer is the next guess, and so on until nothing moves any more: no voltage by more than 10⁻⁴ of its value + 1 µV, no current by more than 10⁻⁴ + 1 nA. As Newton's method converges quadratically, the last guess is usually far more exact than that.

An exponential can throw this method far off. Two things help:
- Junction voltages are held back from leaping up the curve, by SPICE's logarithmic rule. The gate of a MOSFET moves by 1 V a round at the most.
- If it hasn't settled after 60 rounds, the time step is made eight times shorter and tried again. If that doesn't help either, every net gets a large leak (0.1 S), which is taken away by factors of ten down to 1 pS.

If all fails, the last good state is kept and the header says **no solution**. It doesn't pretend.

### Coils and capacitors: from rates to steps

A capacitor obeys $`i = C\,\frac{dv}{dt}`$. For a step of length $`h`$, the trapezoidal rule takes the average of the slopes at its two ends:

```math
v_1 = v_0 + \frac{h}{2}\left(\dot v_0 + \dot v_1\right)
\quad\Longrightarrow\quad
i_1 = \frac{2C}{h}\,(v_1 - v_0) - i_0
```

So for the length of one step, a capacitor *is* a resistor of $`h/2C`$ with a current source beside it that remembers the past. A coil works the same way with the roles of voltage and current swapped. The whole circuit is again a linear system.

The trapezoidal rule was chosen because it loses no energy: an ideal pendulum of coil and capacitor swings for ever, as it should. (Backward Euler would brake it, forward Euler would make it explode.)

It has two known weaknesses, and both are dealt with:

- **False ringing.** After a sudden jump it can swing to and fro from step to step where nature wouldn't. So the first two steps after every jump use backward Euler, $`v_1 = v_0 + h\,\dot v_1`$. And if a slope changes sign at four steps in a row, one such step is put in between.
- **It runs slow.** It makes a swing of angular frequency $`\omega`$ too slow by about $`(\omega h)^2/12`$. For a quartz watch that would be a disaster. So where a coil and a capacitor lie in series with nothing else between them, and in the quartz crystal, the half step is stretched to

```math
\frac{h}{2} \;\to\; \frac{1}{\omega}\tan\frac{\omega h}{2}, \qquad \omega = \frac{1}{\sqrt{LC}}
```

which makes the pitch exact, whatever the step. (Engineers of digital filters know this as frequency prewarping.)

### Where it starts

There is no search for a resting point beforehand, as `.op` does in SPICE. A circuit starts as if you had just switched it on: capacitors at their "start" voltage (0 V if you don't say otherwise), coils without current. You see the switching-on for real. While you rewire a running circuit, capacitors keep their charge.

---

## Time steps

Time is a whole number of picoseconds, so nothing drifts, however long it runs.

Each island chooses its own steps. After a step of length $`h`$, the result $`x`$ is compared with a prediction $`x_p`$ from the last two slopes (second-order Adams–Bashforth). The difference tells the error the trapezoidal rule made in this step:

```math
\varepsilon \approx \frac{|x - x_p|}{3\,(1 + h_0/h)}, \qquad
h_{\text{next}} = 0.9\,h\,\sqrt[3]{\frac{\text{tol}}{\varepsilon}}
```

with $`h_0`$ the step before. (For backward Euler it is half the difference to a straight line, and a square root.) The next step is at most 2.5 times as long. If it should have been less than 0.4 times as long, the step just made is thrown away and done again shorter.

The error allowed per step, relative to the present or recent size of the quantity:

| | relative | plus |
|---|---|---|
| Capacitor | 10⁻⁴ | 20 µV |
| Coil | 10⁻⁴ | 10 nA |
| Transformer | 3 · 10⁻⁴ | 0.1 µA |
| Op-amp, multiplier (inside) | 2 · 10⁻⁴ | 0.1 mV |
| Capacitances inside transistors | 10⁻³ | 2 mV |

Further limits: at least 40 steps for each period of a sine generator and 32 for each swing of a quartz crystal; never longer than 20 ms; never planned shorter than 2 ps.

**Jumps are hit exactly.** The corners of a square wave are known beforehand, so a step ends right there. When a comparator, a 555, an electronic switch or a digital input passes its threshold *within* a step, the moment is worked out by interpolation and the step is repeated to end at that moment.

---

## The parts and their equations

The temperature is always 27 °C, so $`V_T = kT/q = 25.85`$ mV.

### Simple parts

| Part | Model |
|---|---|
| Resistor | $`i = v/R`$, exact, whatever its colour rings say about tolerance |
| Capacitor | $`i = C\,dv/dt`$, no leak, no series resistance |
| Coil | $`v = Ri + L\,di/dt`$, no core that saturates |
| Transformer | Two coils with $`M = k\sqrt{L_1L_2}`$, 1 mΩ in each winding, no saturation |
| Battery | A voltage behind its inner resistance (0.5 Ω unless you change it) |
| Supply | A voltage behind 10 mΩ |
| Switch | 10 mΩ closed, 10¹² Ω open, no bouncing |
| Meters | The voltmeter and the scopes take no current; the ammeter has 10 mΩ |
| Relay | Coil of 50 mH; pulls in at the current you set and lets go at half of it |
| Light bulb | Cold, it has a tenth of its hot resistance: $`R = R_{hot}(0.1 + 0.9\sqrt{p})`$; the heat $`p`$ follows the power with a time constant of 50 ms |
| Loudspeaker | A resistor. What you hear is the voltage across it |

### Diodes

Shockley's equation:

```math
i = I_S\left(e^{v/(nV_T)} - 1\right)
```

| | $`I_S`$ | $`n`$ |
|---|---|---|
| Diode (about a 1N4148) | 2.5 nA | 1.75 |
| Red LED | set so that 10 mA flow at 1.8 V | 2 |
| Other LEDs | the same at 2.0 V (yellow), 2.1 V (green), 3.0 V (blue), 3.1 V (white) | 2 · volts / 1.8 |

The Zener diode has a second such curve backwards, shifted by its breakdown voltage. None of them has a series resistance, a capacitance or a recovery time. An ordinary diode never breaks through.

An LED's light is its current, averaged over 20 ms or so, as the eye does it.

### Bipolar transistors

Ebers and Moll's model in its transport form, with the Early effect. With $`f`$ and $`r`$ the diode currents of the base–emitter and the base–collector junction ($`I_S = 10^{-14}`$ A, $`n = 1`$):

```math
i_B = \frac{f}{\beta_F} + \frac{r}{\beta_R}, \qquad
i_C = (f - r)\left(1 - \frac{v_{BC}}{V_A}\right) - \frac{r}{\beta_R}
```

$`\beta_F`$ is the "beta" on the card (200), $`\beta_R = 4`$, $`V_A = 80`$ V. Fixed capacitances of 8 pF (base–emitter) and 4 pF (base–collector) limit the speed. PNP is the mirror image.

Not included: the drop of beta at very small and very large currents, the resistance of base and collector, the charge stored in saturation (so real transistors switch off more slowly), breakdown.

### MOSFETs

Shichman and Hodges' model, SPICE's "level 1". With $`v_o = v_{GS} - V_{th}`$:

```math
i_D = \begin{cases}
0 & v_o \le 0 \\
K\left(v_o v_{DS} - \tfrac12 v_{DS}^2\right)(1 + \lambda v_{DS}) & v_{DS} < v_o \\
\tfrac{K}{2} v_o^2\,(1 + \lambda v_{DS}) & v_{DS} \ge v_o
\end{cases}
```

$`V_{th}`$, $`K`$ and the gate's capacitance are on the card; half of the capacitance goes to the source, half to the drain. $`\lambda = 0.01`$ /V. Drain and source are interchangeable, as the channel is.

Not included: the small current below the threshold, the effect of the body, short channels, and the body diode that a discrete power MOSFET always has.

### Op-amp, comparator, multiplier, 555

These are described by what they do, not by their transistors. (With **Look inside** you can replace each by a circuit that does it.)

**Op-amp.** An inner voltage $`x`$ moves as fast as the inputs' difference demands, up to the slew rate $`S`$:

```math
\dot x = S\tanh\!\left(\frac{2\pi f_T\,(v_+ - v_-)}{S}\right) - 10\,x
```

For small signals this is a gain that falls with frequency, 1 at the bandwidth $`f_T`$ (3 MHz unless you change it). At DC the gain is about two million. The output stops at the supply voltages and has 50 Ω. The inputs take no current. There is no offset, no noise, no limit to the output current, and it reaches both supply voltages fully, which few real ones do.

**Multiplier.** $`xy/10\,\text{V}`$, late by one time constant (1 MHz), stopped at its limit. Its product is exact, where real ones are off by 0.1 to 2 %.

**Comparator.** Switches at once, with a dead band of 10 mV; 50 Ω at the output.

**555.** The real divider of 5 kΩ and 10 kΩ, two comparators, a flip-flop; 30 Ω up, 15 Ω down and for discharging. It switches without delay.

### Quartz crystal

The usual equivalent circuit (Butterworth and Van Dyke): $`L`$, $`C`$ and $`R`$ in series for the swinging fork, and the capacitance of the electrodes beside them. From the pitch $`f`$, the quality $`Q`$ and the motional capacitance $`C`$ on the card:

```math
L = \frac{1}{(2\pi f)^2\,C}, \qquad R = \frac{2\pi f L}{Q}
```

For 32,768 Hz and 3 fF this is a coil of almost 8,000 henries. That is the fork's mass.

A real crystal starts from thermal noise. As there is no noise here, it gets a nudge of 20 mV at the start.

### Watch motor

A coil of 0.2 mH per ohm. When a pulse of at least 0.8 V across its resistance has lasted 3 ms, *and* its direction is the opposite of the last one, the hands go on by one step. This is a rule, not a calculation of magnet and field.

---

## The digital side

A net with only digital parts on it isn't solved. It is 0 or 1, and something happens only when it changes.

- **Events.** A queue holds every change that is on its way, in order of time. When one arrives, the parts that read this net are asked for their new outputs, which arrive after the part's delay (10 ns for a gate, unless you change it).
- **Short pulses vanish.** A new change replaces one still under way. So a pulse shorter than the delay is swallowed, as in a real gate (inertial delay).
- **No two parts are equally fast.** Each delay is off by up to 3 %, fixed by the part's identity. It decides, for example, which way a latch falls when it is switched on, and it is the same at every start.
- **Outputs can let go** (three-state). If two outputs fight, the wire turns red and the low one wins. Pull-ups and pull-downs yield to everything else.
- **An input that nothing drives reads 0**, except where leaving it open has a meaning, like an "enable".

There is no "unknown" value as in Verilog or VHDL: memories and flip-flops start at 0. The delay doesn't depend on how many inputs hang on an output. Setup and hold times aren't checked, and flip-flops never become metastable.

**The 6502** is a program, not gates. It does on its bus, clock cycle by clock cycle, what the chip does. It passes Klaus Dormann's functional test of all documented instructions.

**Opened parts are checked.** When you look inside a digital part, a circuit takes its place. Tests run each of these circuits beside its part with hundreds of random inputs and compare every output, for some of them down to the last transistor. The insides of the analog parts have measurements of their own.

---

## Where the two meet

As soon as one analog part touches a net, the net is solved as analog.

- **A digital output** becomes a voltage (0 V or the "logic" supply) behind 25 Ω, a pull-up one behind 10 kΩ. When it lets go, it is gone.
- **A digital input** reads 1 when the voltage rises above 55 % of the supply, and 0 when it falls below 45 %. It draws no current.
- **The order in time is strict.** What comes first is worked out first, be it an analog step or a digital event. Before a digital output changes on an analog net, that net is solved up to exactly this moment with the old level. When an analog voltage passes a digital input's threshold, the step ends there, and the gate reacts from then on.

---

## Real time

125 times a second the simulation is told how much time has passed, multiplied by the speed you chose, and works it off. It takes 12 ms at most, then the screen gets its turn. If the work isn't done by then, the circuit's time falls behind the clock on the wall, and the header shows the share reached. **Steps are never made coarser to keep up.** A slow computer gives the same result later.

Sound is the loudspeaker's voltage, averaged over each sample of the sound card.

---

## How exact is it?

These numbers are measured, not estimated. Each circuit runs as it would in the program, and is compared with the exact formula. [`accuracy_test.go`](../internal/circuit/accuracy_test.go) repeats the measurement with every test run; you can too:

```
go test -v -run TestAccuracy ./internal/circuit
```

| Circuit | Compared | Off by |
|---|---|---|
| Capacitor charged through a resistor | Every step against $`1 - e^{-t/RC}`$, worst case | 0.03 % of the full voltage, in 54 steps |
| Coil, capacitor and resistor, dying away | Every step over 10 swings against the exact solution, worst case | 0.1 % of the first swing |
| Coil and capacitor alone, 1000 swings | Pitch | 0.000002 % |
| | Height at the end | −0.04 % |
| The same with a third part at the net, 1000 swings | Pitch | −0.08 % |
| | Height at the end | −0.07 % |
| Diode with a resistor | Voltage | less than 10⁻⁹ % |
| Two capacitors sharing a charge | Total charge | 0.000005 % |
| RC filter at its corner frequency | Height of the wave | −0.2 % |
| Op-amp × 10 at its corner frequency | Height of the wave | −0.3 % |
| 555 | Pitch against $`1/(\ln 2\,(R_1 + 2R_2)\,C)`$ | −0.12 % |
| Quartz oscillator with two transistors | Pitch against the usual formula | 0.0035 % |

Three remarks:

- **The 0.08 %** in the middle is the trapezoidal rule's slowness. Theory says $`(\omega h)^2/12`$; with the 63 steps per swing taken here that is 0.083 %, which is what comes out. The line above it shows what the stretched step does about it.
- **For the quartz**, 0.0035 % would be 3 seconds a day. But the formula is itself an approximation: it knows only the capacitors, and nothing of the phase shift in the rest of the oscillator. Which of the two is nearer to the truth, this test can't say.
- **These are errors of the calculation only.** They say how well the equations are solved, not how well the equations describe a part from the shop. The second error is much larger: a resistor is off by up to 5 %, a transistor's beta by a factor of two.

---

## What is left out

**In the whole circuit**
- Wires are perfect: no resistance, no inductance, no capacitance between them, no travel time. This matters from some megahertz on, and with large currents.
- Nothing warms up. A transistor doesn't get hotter and conduct more, a resistor doesn't drift. **Check** compares power and current with limits, but nothing changes and nothing breaks.
- No noise: neither thermal nor from outside.
- No tolerances: two equal parts are equal.
- No radio waves or fields. The radio's transmitter is wired to its receiver.

**In digital parts**
- They take no current from the supply, so you can't measure what a chip consumes. (Built from transistors, you can.)
- All share one supply voltage. Their delay doesn't depend on it.

**In analysis**
- Only the course of time is simulated. There is no sweep over frequency (`.ac`), no noise analysis, no statistics over tolerances (Monte Carlo). A signal generator and an oscilloscope do the first by hand, as on the bench.
- Models from manufacturers (`.model`, `.subckt`) can't be loaded.

---

## What you can conclude, and what not

**You can rely on it for:**
- How and why a circuit works, and which part does what.
- Voltages, currents, time constants, pitches and gains, about as well as by careful calculation by hand.
- Logic: whether a digital circuit does what it should, including glitches from delays in principle.

**Be careful with:**
- **Chaos** (circuits c and f). Two runs that differ in the last digit soon go separate ways, in nature as here. The shape of the attractor means something, the exact course doesn't. As the lengths of the steps also depend a little on when your computer had time, two live runs need not be equal.
- Transistor circuits that lean on exact values: beta, threshold, the last millivolts before the supply.
- Oscillators that start by themselves. Here there is no noise to start from. A perfectly symmetrical circuit can stay at rest where a real one would start.
- Anything beyond some megahertz.

**Don't use it for:**
- Anything dangerous, or anything to do with safety: see the [disclaimer](../DISCLAIMER.md). Heat and breakdown aren't even simulated.
- Choosing between two real types of transistor or op-amp.
- Final timing of a fast digital design.

For those there are [ngspice](https://ngspice.sourceforge.io), LTspice and the models of the manufacturers. Deeptronics wants to be the place where you understand the circuit first.

---

## Where to look in the code

Everything is in [`internal/circuit`](../internal/circuit), and depends on nothing else in the project.

| File | |
|---|---|
| [`analog.go`](../internal/circuit/analog.go) | Newton's method, time steps, error control |
| [`matrix.go`](../internal/circuit/matrix.go) | The sparse LU factorisation |
| [`logic.go`](../internal/circuit/logic.go) | Events and digital nets |
| [`sim.go`](../internal/circuit/sim.go) | Islands, and the common clock |
| [`parts_basic.go`](../internal/circuit/parts_basic.go) | Resistor to quartz crystal |
| [`parts_semi.go`](../internal/circuit/parts_semi.go) | Diodes and transistors |
| [`parts_ic.go`](../internal/circuit/parts_ic.go), [`parts_compute.go`](../internal/circuit/parts_compute.go) | Op-amp, 555, relay, motor; multiplier |
| [`cpu6502.go`](../internal/circuit/cpu6502.go) | The processor |
| [`circuit_test.go`](../internal/circuit/circuit_test.go), [`accuracy_test.go`](../internal/circuit/accuracy_test.go) | Comparisons with the formulas |

If you find a mistake in the physics or the maths, please tell us in the [issues](https://github.com/Ruebennase/Deeptronics/issues). A small circuit and the result you expect are the best report.

---

## Sources

- C.-W. Ho, A. Ruehli, P. Brennan: *The Modified Nodal Approach to Network Analysis*. IEEE Transactions on Circuits and Systems, 1975.
- L. W. Nagel: *SPICE2: A Computer Program to Simulate Semiconductor Circuits*. University of California, Berkeley, 1975. (Newton's method with limited junction voltages, companion models, error control.)
- H. M. Markowitz: *The Elimination Form of the Inverse and its Application to Linear Programming*. Management Science, 1957.
- J. J. Ebers, J. L. Moll: *Large-Signal Behavior of Junction Transistors*. Proceedings of the IRE, 1954.
- J. M. Early: *Effects of Space-Charge Layer Widening in Junction Transistors*. Proceedings of the IRE, 1952.
- H. Shichman, D. A. Hodges: *Modeling and Simulation of Insulated-Gate Field-Effect Transistor Switching Circuits*. IEEE Journal of Solid-State Circuits, 1968.
