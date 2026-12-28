package demos

func init() {
	add("default", firstLight)
	add("a1_first_light", firstLight)
	add("a2_capacitor", capacitor)
	add("a3_swing", swing)
	add("a4_rectifier", rectifier)
	add("a5_amplifier", amplifier)
	add("a6_blinker_555", blinker)
	add("a7_quartz_crystal", crystal)
	add("a8_radio", radio)
	add("a9_two_waves_one_picture", lissajous)
	add("c1_chaos", chua)
}

// All is every demo, in the order of their names.
var All []Demo

func add(name string, f func(*B)) { All = append(All, Demo{name, f}) }

func firstLight(b *B) {
	b.note(`FIRST LIGHT
Click the switch. The dots are the current: it leaves the battery at +, lights the LED and comes back at −. A circuit is a circle.

Point at a wire to see its voltage. The resistor takes the volts the LED leaves over: (9 V − 2 V) / 470 Ω ≈ 15 mA.

Try: drag "ohms" down until the LED complains. Double-click the canvas to add a part, ask the tutor (top right) anything.`)
	bat := b.part("battery", "", V{"volts": 9}, nil)
	sw := b.part("switch", "", nil, nil)
	r := b.r("", 470)
	led := b.part("led", "", nil, nil)
	am := b.part("ammeter", "", nil, nil)
	vm := b.part("voltmeter", "over the LED", nil, nil)
	b.net(bat+".+", sw+".a")
	b.net(sw+".b", r+".a")
	b.net(r+".b", led+".a", vm+".+")
	b.net(led+".k", am+".a", vm+".-")
	b.net(am+".b", bat+".-", b.gnd())
}

func capacitor(b *B) {
	b.note(`A CAPACITOR FILLS UP
Click the two-way switch: up fills the capacitor through the resistor, down empties it.

After R × C = 10 kΩ × 100 µF = 1 second it has come 63 % of the way, whatever the way is. In mechanics: a spring pushed through honey.

Try another value for the resistor and predict the curve.`)
	bat := b.part("battery", "", V{"volts": 5}, nil)
	sw := b.part("changeover", "fill / empty", V{"to": 1}, nil)
	r := b.r("", 10e3)
	c := b.c("", 100e-6)
	sc := b.scope("", 0.5, 2.5)
	b.try("scope", b.rt.SetParam(sc, "trigger", 1))
	b.net(bat+".+", sw+".up")
	b.net(sw+".com", r+".a")
	b.net(r+".b", c+".a", sc+".A")
	b.net(c+".b", bat+".-", sw+".down", b.gnd())
}

func swing(b *B) {
	b.note(`THE ELECTRIC PENDULUM
Press the button for a moment: the capacitor fills. Let go, and its charge rushes through the coil, which keeps the current going until the capacitor is full the other way round. And back.

The capacitor is the spring, the coil the mass, the resistor the friction. f = 1 / (2π √(L·C)) = 5 Hz here.

A quartz crystal does the same 32 768 times a second.`)
	bat := b.part("battery", "", V{"volts": 5}, nil)
	bt := b.part("button", "press me", nil, nil)
	r := b.r("friction", 2)
	l := b.part("inductor", "mass", V{"henries": 1, "ohms": 0.1}, nil)
	c := b.c("spring", 1e-3)
	sc := b.scope("", 0.2, 0.5)
	b.try("scope", b.rt.SetParam(sc, "trigger", 1))
	b.net(bat+".+", bt+".a")
	b.net(bt+".b", l+".a", c+".a", sc+".A")
	b.net(l+".b", r+".a")
	b.net(r+".b", c+".b", bat+".-", b.gnd())
}

func rectifier(b *B) {
	b.note(`FROM THE WALL TO A STEADY VOLTAGE
The transformer turns mains (230 V, 325 V at the peak) into a tenth of it. Four diodes send both halves of every wave the same way. The capacitor carries the load over the gaps.

Try: a smaller capacitor, or a smaller load resistor, and watch the ripple grow.`)
	g := b.part("generator", "mains", V{"hertz": 50, "volts": 325, "inner": 5}, nil)
	tr := b.part("transformer", "", V{"henries": 10, "ratio": 0.05}, nil)
	d := [4]string{}
	for i := range d {
		d[i] = b.part("diode", "", nil, nil)
	}
	c := b.c("", 470e-6)
	r := b.r("load", 330)
	sc := b.scope("", 5e-3, 5)
	b.net(g+".+", tr+".p1")
	b.net(g+".-", tr+".p2")
	b.net(tr+".s1", d[0]+".a", d[1]+".k")
	b.net(tr+".s2", d[2]+".a", d[3]+".k")
	b.net(d[0]+".k", d[2]+".k", c+".a", r+".a", sc+".A")
	b.ground(d[1]+".a", d[3]+".a", c+".b", r+".b")
}

func amplifier(b *B) {
	b.note(`ONE TRANSISTOR MAKES IT LOUDER
A small wave at the base steers a large current through the collector. The two resistors at the base set its resting point; the amplification is Rc / Re = 4.7, upside down (A: in, B: out).

Try: raise "volts" of the generator until the top of the wave is cut off: that is distortion.`)
	v := b.part("supply", "+12 V", V{"volts": 12}, nil)
	r1, r2 := b.r("R1", 47e3), b.r("R2", 10e3)
	rc, re := b.r("Rc", 4700), b.r("Re", 1000)
	q := b.part("npn", "", nil, nil)
	g := b.part("generator", "small wave", V{"hertz": 440, "volts": 0.3}, nil)
	ci := b.c("", 10e-6)
	co := b.c("", 1e-6)
	rl := b.r("next stage", 100e3)
	sc := b.scope("A in, B out", 1e-3, 0)
	b.net(v+".+", r1+".a", rc+".a")
	b.net(g+".+", ci+".a", sc+".A")
	b.net(ci+".b", r1+".b", r2+".a", q+".b")
	b.net(rc+".b", q+".c", co+".a")
	b.net(co+".b", rl+".a", sc+".B")
	b.net(q+".e", re+".a")
	b.ground(re+".b", r2+".b", rl+".b", g+".-")
}

func blinker(b *B) {
	b.note(`THE BLINKER
The 555 fills its capacitor through both resistors until it reaches ⅔ of the supply, then empties it through one of them down to ⅓. Over and over.

f = 1.44 / ((R1 + 2·R2) · C) ≈ 1.4 Hz.

Try C = 100n: now it is a tone. Wire a loudspeaker with 100 Ω in front of it from "out" to ground and listen.`)
	v := b.part("supply", "+9 V", V{"volts": 9}, nil)
	u := b.part("timer555", "", nil, nil)
	r1, r2 := b.r("R1", 10e3), b.r("R2", 47e3)
	c := b.c("C", 10e-6)
	rl := b.r("", 470)
	led := b.part("led", "", nil, nil)
	sc := b.scope("A capacitor, B out", 0.2, 4.5)
	b.net(v+".+", u+".vcc", u+".reset", r1+".a")
	b.net(r1+".b", r2+".a", u+".disch")
	b.net(r2+".b", c+".a", u+".trig", u+".thres", sc+".A")
	b.net(u+".out", rl+".a", sc+".B")
	b.net(rl+".b", led+".a")
	b.ground(led+".k", c+".b", u+".gnd")
}

// pierce is a quartz oscillator as in a watch: a CMOS inverter that hears
// itself through the crystal, fed from the pin power. Returns its output and its input. hertz is
// the crystal's own pitch; the capacitors pull it up a little.
func pierce(b *B, power string, hertz float32) (out, gate string) {
	p := b.part("pmos", "", V{"threshold": 0.8, "gain": 1e-5, "gate": 1e-13}, nil)
	n := b.part("nmos", "", V{"threshold": 0.8, "gain": 1e-5, "gate": 1e-13}, nil)
	rf, rd := b.r("wakes it up", 10e6), b.r("gently", 330e3)
	x := b.part("crystal", "quartz", V{"hertz": hertz}, nil)
	c1, c2 := b.c("", 12e-12), b.c("", 12e-12)
	if power == "" { // (inside a group: from outside)
		b.in("power", p+".s")
	} else {
		b.net(power, p+".s")
	}
	b.net(p+".d", n+".d", rf+".a", rd+".a")
	b.net(rd+".b", x+".a", c1+".a")
	b.net(x+".b", rf+".b", c2+".a", p+".g", n+".g")
	b.ground(n+".s", c1+".b", c2+".b")
	return p + ".d", p + ".g"
}

func crystal(b *B) {
	b.sim(1e-4, 5)
	b.note(`THE HEART OF THE WATCH, 10 000 TIMES SLOWED DOWN
A tiny tuning fork cut from quartz. Quartz bends when a voltage pulls at it, and makes a voltage when it bends. Two transistors push it at every swing, as you push a child on a swing: just enough, at the right moment.

It has to start by itself: the first swings are far too small to see. Set the speed to "real time" for a few seconds, then back to "100 µs per second" to watch it.

It always finds 32 768 = 2^15 swings a second. Halve that 15 times and you have one second: see d2_quartz_watch.`)
	out, in := pierce(b, b.part("supply", "battery", V{"volts": 3}, nil)+".+", 32768)
	sc := b.scope("A out, B at the quartz", 1e-5, 1.5)
	b.net(out, sc+".A")
	b.net(in, sc+".B")
}

func radio(b *B) {
	b.sim(0.01, 5)
	b.note(`A CRYSTAL RADIO
No battery! The whole power comes from the transmitter: 600 kHz whose strength follows a 1 kHz tone.

Coil and capacitor swing along with one station only (turn C: the others pass by). The diode lets half of it through, the small capacitor forgets the fast swings and keeps the tone (scope B). An op-amp makes it loud enough for the loudspeaker.

Real radio waves are fast: 600 000 swings a second are a lot to work out, so time runs slower here. The sound comes out low and slow for the same reason.`)
	st := b.group("transmitter", "Stands for the aerial: a 600 kHz wave whose strength follows a 1 kHz tone. The tone opens and closes a transistor more or less.", func() {
		hf := b.part("generator", "600 kHz", V{"hertz": 600e3, "volts": 1.5, "inner": 100}, nil)
		tone := b.part("generator", "the tone", V{"hertz": 1000, "volts": 0.6, "offset": 2.4, "inner": 1000}, nil)
		m := b.part("nmos", "valve", V{"threshold": 1.5, "gain": 2e-3, "gate": 1e-12}, nil)
		r := b.r("", 1000)
		b.net(hf+".+", m+".d")
		b.net(tone+".+", m+".g")
		b.net(m+".s", r+".a")
		b.ground(r+".b", hf+".-", tone+".-")
		b.out("aerial", m+".s")
	})
	ca := b.c("loose coupling", 22e-12)
	l := b.part("inductor", "coil", V{"henries": 220e-6, "ohms": 4}, nil)
	c := b.c("tuning", 298e-12)
	d := b.part("diode", "detector", nil, nil)
	cf := b.c("", 1e-9)
	rf := b.r("", 100e3)
	cc := b.c("", 10e-9)
	rb := b.r("", 100e3)
	op := b.part("opamp", "", nil, nil)
	r1, r2 := b.r("", 1000), b.r("louder", 20e3)
	sp := b.part("speaker", "", V{"ohms": 600, "volume": 0.3}, nil)
	sc := b.scope("A tuned, B sound", 200e-6, 0.05)
	b.net(st+".aerial", ca+".a")
	b.net(ca+".b", l+".a", c+".a", d+".a", sc+".A")
	b.net(d+".k", cf+".a", rf+".a", cc+".a", sc+".B")
	b.net(cc+".b", rb+".a", op+".+")
	b.net(op+".out", r2+".a", sp+".a", sc+".C")
	b.net(r2+".b", r1+".a", op+".-")
	b.ground(l+".b", c+".b", cf+".b", rf+".b", rb+".b", r1+".b", sp+".b")
}

func lissajous(b *B) {
	b.note(`TWO WAVES, ONE PICTURE
One wave moves the light point sideways, the other up and down. Two swings against three make this figure (Jules Lissajous drew them with tuning forks and mirrors in 1857).

It turns slowly because 3.02 is not quite 3. Before digital counters, this was how two frequencies were compared: when the picture stands still, they fit exactly.

Try "hertz" of the second wave: 2.02 is a line that opens into a circle and closes again, 4.02 an eight, 6.02 …?`)
	x := b.part("generator", "sideways", V{"hertz": 2, "volts": 1}, nil)
	y := b.part("generator", "up and down", V{"hertz": 3.02, "volts": 1}, nil)
	sc := b.xy("", 1)
	b.net(x+".+", sc+".X")
	b.net(y+".+", sc+".Y")
	b.ground(x+".-", y+".-")
}

func chua(b *B) {
	b.note(`CHAOS
Leon Chua's circuit (1983), the simplest that is chaotic: it never repeats, though nothing in it is random. The coil and the capacitors swing; the two op-amps are a resistor turned round, which gives energy instead of taking it.

The picture is one capacitor's voltage against the other's. The point circles one of two centres and changes sides when nobody expects it: the "double scroll".

Turn "the knob" (R) and restart: at 2.1 kΩ it comes to rest, at 1.95 kΩ it goes round in one loop, at 1.9 kΩ in loops within loops on one side, and from 1.85 kΩ down it wanders between both. Shown 100 times slower than real.`)
	l := b.part("inductor", "", V{"henries": 18e-3, "ohms": 1}, nil)
	c2, c1 := b.c("C2", 100e-9), b.c("C1", 10e-9)
	r := b.r("the knob", 1750)
	b.try("start", b.rt.SetParam(c1, "start", 0.1))
	neg := b.group("negative resistor", "Push current in and the voltage falls instead of rising. Each op-amp makes one; they reach the end of their supply at different voltages, which bends the line, and without that bend there is no chaos.", func() {
		var in []string
		for _, v := range [2][3]float32{{220, 220, 2200}, {22e3, 22e3, 3300}} {
			o := b.part("opamp", "", nil, nil)
			a, m, g := b.r("", v[0]), b.r("", v[1]), b.r("", v[2])
			b.net(o+".out", a+".b", m+".b")
			b.net(m+".a", g+".a", o+".-")
			b.ground(g + ".b")
			in = append(in, o+".+", a+".a")
		}
		b.in("in", in...)
	})
	sc := b.xy("double scroll", 0.05)
	b.net(l+".a", c2+".a", r+".a", sc+".Y")
	b.net(r+".b", c1+".a", neg+".in", sc+".X")
	b.ground(l+".b", c2+".b", c1+".b")
	b.sim(0.01, 5)
}
