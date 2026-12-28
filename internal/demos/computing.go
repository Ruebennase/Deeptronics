package demos

import (
	"fmt"

	"github.com/Ruebennase/Deeptronics/internal/graph"
)

// The usual computing elements of an analog computer, made of op-amps. Their
// circuits and values follow the open schematics of THE ANALOG THING by
// anabrid (github.com/anabrid/the-analog-thing, V1.2; see CREDITS.md). 10 V
// stand for 1. As there, integrators and summers change the sign, and one line sets all
// integrators to their starting values at once: here the net label "IC".
var analogParts = map[string]func(b *B, label string) string{
	"Analog integrator": integrator, "Analog summer": summer, "Analog inverter": negate,
	"Analog coefficient": func(b *B, l string) string { return coefficient(b, l, 0.5) },
	"Analog comparator":  compare, "Analog control": func(b *B, l string) string { return control(b, l, 60) },
	"Sample and hold": sampleHold, // (after Bernd Ulmann, see below)
}

func init() {
	for _, n := range []string{"Analog integrator", "Analog summer", "Analog inverter", "Analog coefficient", "Analog comparator", "Analog control", "Sample and hold"} {
		Library = append(Library, struct{ Name, from, label string }{Name: n})
	}
	add("f1_analog_computer_spring", analogSpring)
	add("f2_analog_computer_lorenz", analogLorenz)
	add("f3_hourglass_attractor", hourglass)
}

// amp is one of its op-amps (TL074).
func (b *B) amp() string {
	return b.part("opamp", "", V{"supply +": 12, "supply -": -12}, nil)
}

// weights makes the inputs of a summer or integrator: 1 MΩ counts once,
// 100 kΩ ten times. It returns the pins that meet at the summing point.
func (b *B) weights(ones, tens int) (sj []string) {
	for i := 0; i < ones+tens; i++ {
		name, ohms, k := "1", float32(1e6), i
		if i >= ones {
			name, ohms, k = "10", 100e3, i-ones
		}
		r := b.r("", ohms)
		b.in(name+string(rune('a'+k)), r+".a")
		sj = append(sj, r+".b")
	}
	return sj
}

func integrator(b *B, label string) string {
	return b.group(label, "Adds up over time, with the sign turned: out = −∫ (1a + 1b + 1c + 10·(10a + 10b)) dt. While IC is on, out goes to −(the IC pin) and waits there.\n\nSlow: 1 is reached from 1 in 0.1 s. Open the switch for 1 ms.", func() {
		sj := b.weights(3, 2)
		op := b.part("analogswitch", "compute", V{"closed": 1}, nil)
		ic := b.part("analogswitch", "set the start", nil, nil)
		a := b.amp()
		fast, slow := b.c("", 1e-9), b.c("", 100e-9)
		sw := b.part("switch", "slow", V{"closed": 1}, nil)
		b.try("face", b.rt.SetOnCard(sw, true))
		r1, r2, rs := b.r("", 10e3), b.r("", 10e3), b.r("", 5100)
		mode := b.part("label", "", nil, S{"name": "IC"})
		b.net(append(sj, op+".a")...)
		b.in("IC", r1+".a")
		b.net(r1+".b", r2+".a", ic+".a")
		b.net(op+".b", ic+".b", fast+".a", slow+".a", rs+".a")
		b.net(rs+".b", a+".-")
		b.net(slow+".b", sw+".a")
		b.net(a+".out", fast+".b", sw+".b", r2+".b")
		b.net(mode+"."+b.anyPin(mode), op+".on", ic+".on")
		b.ground(a + ".+")
		b.out("out", a+".out")
	})
}

func summer(b *B, label string) string {
	return b.group(label, "Adds, with the sign turned: out = −(1a + 1b + 1c + 1d + 10·(10a + 10b + 10c)).", func() {
		sj := b.weights(4, 3)
		b.invert(sj)
	})
}

func negate(b *B, label string) string {
	return b.group(label, "Turns the sign: out = −in.", func() {
		r := b.r("", 1e6)
		b.in("in", r+".a")
		b.invert([]string{r + ".b"})
	})
}

// invert: an op-amp that takes the current arriving at the summing point
// away through 1 MΩ.
func (b *B) invert(sj []string) {
	fb, rs, a := b.r("", 1e6), b.r("", 5100), b.amp()
	b.net(append(sj, fb+".a", rs+".a")...)
	b.net(rs+".b", a+".-")
	b.net(a+".out", fb+".b")
	b.ground(a + ".+")
	b.out("out", a+".out")
}

func coefficient(b *B, label string, k float32) string {
	return b.group(label, "Times a number between 0 and 1: turn the knob.", func() {
		p := b.part("pot", "×", V{"ohms": 100e3, "position": k}, nil)
		b.try("face", b.rt.SetOnCard(p, true))
		a := b.amp()
		b.in("in", p+".b") // (position 1 is the end b: the whole voltage)
		b.net(p+".tap", a+".+")
		b.net(a+".out", a+".-")
		b.ground(p + ".a")
		b.out("out", a+".out")
	})
}

func compare(b *B, label string) string {
	return b.group(label, "Chooses: if a + b is above 0, out is what is at \">0\", otherwise what is at \"<0\".", func() {
		r1, r2 := b.r("", 100e3), b.r("", 100e3)
		c := b.part("comparator", "", V{"dead band": 0.02}, nil)
		hi := b.part("analogswitch", "", nil, nil)
		lo := b.part("analogswitch", "", V{"closed": 1}, nil)
		r, a := b.r("", 100e3), b.amp()
		b.in("a", r1+".a")
		b.in("b", r2+".a")
		b.in(">0", hi+".a")
		b.in("<0", lo+".a")
		b.net(r1+".b", r2+".b", c+".+")
		b.net(c+".out", hi+".on", lo+".on")
		b.net(hi+".b", lo+".b", r+".a", a+".+")
		b.net(a+".out", a+".-")
		b.ground(r+".b", c+".-")
		b.out("out", a+".out")
	})
}

// control: one switch for all integrators: first to their
// starting values, then computing, and again every so many seconds.
func control(b *B, label string, every float32) string {
	return b.group(label, "Starts all integrators (net label IC): one hundredth of the time they are set to their starting values, then they compute. The button starts again at once.", func() {
		clk := b.part("clock", "again", V{"hertz": 1 / every, "duty": 0.99}, nil)
		n, or := b.gate("not", 1), b.gate("or", 2)
		k := b.part("key", "restart", nil, nil)
		b.try("face", b.rt.SetOnCard(k, true))
		l := b.part("label", "", nil, S{"name": "IC"})
		b.net(clk+".clk", n+".a")
		b.net(n+".y", or+".a")
		b.net(k+".y", or+".b")
		b.net(or+".y", l+"."+b.anyPin(l))
	})
}

// anyPin is the name of a part's first pin.
func (b *B) anyPin(id string) string {
	for _, n := range b.rt.State().Nodes {
		if n.ID == id {
			for _, p := range append(append([]graph.PortState{}, n.Inputs...), n.Outputs...) {
				if p.Kind == graph.Pin {
					return p.Name
				}
			}
		}
	}
	b.try("pin", fmt.Errorf("%s has none", id))
	return ""
}

func analogSpring(b *B) {
	b.note(`COMPUTING WITHOUT NUMBERS
A weight on a spring: the spring pulls back (stiffness × position), the friction brakes (friction × speed). That gives the acceleration; added up over time it is the speed, added up once more the position.

Exactly this is wired here: two integrators in a circle. Nothing is counted, the voltages simply move as the weight would. 10 V stand for 1.

Turn the knobs: more stiffness swings faster, no friction never stops. Each element is made of op-amps, resistors and capacitors: zoom in.

Their circuits follow the open schematics of THE ANALOG THING, a real analog computer by anabrid. This simulation is not connected with anabrid.`)
	control(b, "start", 30)
	k := coefficient(b, "stiffness", 0.4)
	d := coefficient(b, "friction", 0.05)
	speed := integrator(b, "speed (−)")
	pos := integrator(b, "position")
	inv := negate(b, "turn the sign")
	start := coefficient(b, "pulled out to", 0.8)
	ref := b.part("supply", "−1", V{"volts": -10}, nil)
	xy := b.xy("position →, speed ↑", 3)
	sc := b.scope("position over time", 1, 0)
	b.try("scope", b.rt.SetParam(sc, "trigger", 1))
	b.net(ref+".+", start+".in")
	b.net(start+".out", pos+".IC")
	b.net(speed+".out", pos+".1a", d+".in", xy+".Y")
	b.net(pos+".out", inv+".in", xy+".X", sc+".A")
	b.net(inv+".out", k+".in")
	b.net(k+".out", speed+".1a")
	b.net(d+".out", speed+".1b")
	b.part("ground", "", nil, nil)
}

// Lorenz' equations x' = 10(y − x), y' = x(28 − z) − y, z' = xy − 8/3 z,
// scaled so that nothing leaves ±1 (x = 25a, y = 30b, z = 50c) and ten
// times slower: a' = 1.2b − a, b' = 2.333a − 4.167ac − 0.1b,
// c' = 1.5ab − 0.2667c.
func analogLorenz(b *B) {
	b.note(`THE BUTTERFLY
In 1963 the weather researcher Edward Lorenz found three short equations for rising warm air whose future can't be foretold: the smallest change at the start ends up somewhere quite different.

x' = 10·(y − x)
y' = x·(28 − z) − y
z' = x·y − 8/3·z

Each integrator holds one of the three, the knobs hold the numbers (scaled so that everything stays within ±10 V), the multipliers make the products.

Press "restart", or turn a knob a little.`)
	control(b, "start", 600)
	x, y, z := integrator(b, "x"), integrator(b, "−y"), integrator(b, "z")
	xy, xz := b.part("multiplier", "x × −y", nil, nil), b.part("multiplier", "x × z", nil, nil)
	inv := negate(b, "turn the sign")
	kx := coefficient(b, "0.12", 0.12)
	kr := coefficient(b, "0.2333", 0.23333)
	kz := coefficient(b, "0.4167", 0.41667)
	ky := coefficient(b, "0.1", 0.1)
	kp := coefficient(b, "0.15", 0.15)
	kb := coefficient(b, "0.2667", 0.26667)
	ref := b.part("supply", "a small push", V{"volts": 1}, nil)
	sc := b.xy("the butterfly: x →, z ↑", 60)
	b.net(ref+".+", y+".IC")
	b.net(x+".out", x+".1a", kr+".in", xy+".X", xz+".X", sc+".X")
	b.net(y+".out", kx+".in", ky+".in", xy+".Y")
	b.net(z+".out", kb+".in", xz+".Y", sc+".Y")
	b.net(kx+".out", x+".10a")
	b.net(kr+".out", y+".10a")
	b.net(xz+".out", inv+".in")
	b.net(inv+".out", kz+".in")
	b.net(kz+".out", y+".10b")
	b.net(ky+".out", y+".1a")
	b.net(xy+".out", kp+".in")
	b.net(kp+".out", z+".10a")
	b.net(kb+".out", z+".1a")
	b.part("ground", "", nil, nil)
	b.sim(10, 5)
}

// sampleHold is the circuit of fig. 3 in Bernd Ulmann's application note
// #56 (ulmann-labs.org), without the parts that only protect the clock
// input and steady the supply.
func sampleHold(b *B, label string) string {
	return b.group(label, "Remembers a voltage: each time the clock rises, out takes the value in has at that moment, and keeps it until the clock rises again.\n\nTwo memories in a row, like a lock on a canal: one gate is always shut, so nothing runs straight through.", func() {
		first, second := b.hold("first: follows while the clock is 0"), b.hold("second: follows while it is 1")
		n1, n2 := b.gate("not", 1), b.gate("not", 1)
		r := b.r("", 100e3)
		b.in("in", first+".in", r+".a")
		b.ground(r + ".b")
		b.in("clock", n1+".a")
		b.net(n1+".y", first+".follow", n2+".a")
		b.net(n2+".y", second+".follow")
		b.net(first+".out", second+".in")
		b.out("out", second+".out")
	})
}

// hold is what an LF398 does, with its capacitor.
func (b *B) hold(label string) string {
	return b.group(label, "One memory (the chip LF398 with its capacitor): while \"follow\" is 1 the capacitor is charged to the input, then the switch opens and the charge stays. The op-amps see to it that nobody drains it.", func() {
		in, out := b.amp(), b.amp()
		sw := b.part("analogswitch", "", V{"ohms": 200}, nil)
		c := b.c("", 4.7e-9)
		b.in("in", in+".+")
		b.in("follow", sw+".on")
		b.net(in+".out", in+".-", sw+".a")
		b.net(sw+".b", c+".a", out+".+")
		b.ground(c + ".b")
		b.net(out+".out", out+".-")
		b.out("out", out+".out")
	})
}

// The program of fig. 1 in Bernd Ulmann's note "The hourglass attractor"
// (25.12.2026, ulmann-labs.org, alpaca_72.pdf), element by element.
func hourglass(b *B) {
	b.note(`THE HOURGLASS
A chain of numbers, each made from the two before it:

next = x · (1.85 − before²)

Easy to work out, impossible to foretell. Draw each number against the one before it, and the dots fall into an hourglass.

Here the numbers are voltages (halved, so that they stay within ±10 V). Two sample and holds are the memory: at each tick x moves on to "before", and the new value becomes x. In between, multipliers and summers work out the next one.

From exactly 0 nothing would ever start. So a tiny voltage is added, the two knobs "tiny".

Try: turn the knob 0.925 down. At 0.8 the cloud has become a ring, below 0.75 a single dot: rest. Or raise the clock: above about 100 kHz the voltages have too little time to settle, and the picture falls apart.

After Bernd Ulmann, "The hourglass attractor", 25 December 2026, ulmann-labs.org.`)
	clk := b.part("clock", "tick", V{"hertz": 33e3}, nil)
	x, before := sampleHold(b, "x"), sampleHold(b, "before")
	sq, prod := b.part("multiplier", "before²", nil, nil), b.part("multiplier", "x × s", nil, nil)
	k1, ka := coefficient(b, "0.2", 0.2), coefficient(b, "0.925", 0.925)
	k2, e1, e2 := coefficient(b, "0.2", 0.2), coefficient(b, "tiny", 0.03), coefficient(b, "tiny too", 0.03)
	s, next := summer(b, "s = 0.925 − 2·before²"), summer(b, "−2·x·s")
	inv := negate(b, "next x")
	ref := b.part("supply", "−1", V{"volts": -10}, nil)
	sc := b.xy("the hourglass: x →, before ↑", 0.2)
	b.try("dots", b.rt.SetParam(sc, "draw", 1))
	b.net(clk+".clk", x+".clock", before+".clock", sc+".Z")
	b.net(x+".out", before+".in", prod+".X", sc+".X")
	b.net(before+".out", sq+".X", sq+".Y", sc+".Y")
	b.net(sq+".out", k1+".in")
	b.net(k1+".out", s+".10a")
	b.net(ref+".+", ka+".in", e1+".in")
	b.net(ka+".out", s+".1a")
	b.net(s+".out", prod+".Y")
	b.net(prod+".out", k2+".in")
	b.net(k2+".out", next+".10a")
	b.net(e1+".out", e2+".in")
	b.net(e2+".out", next+".1a")
	b.net(next+".out", inv+".in")
	b.net(inv+".out", x+".in")
	b.part("ground", "", nil, nil)
	b.sim(0.02, 5) // (about what a computer manages: some 700 ticks a second)
}
