package circuit

import "math"

// two is the usual shape of a part with two ends, a and b: a conductance
// and a current source side by side.
type two struct {
	pins []Pin
	n, m int
	p    Pair
	i    float64 // the current from a to b in the last solution
}

func twoPins(a, b string) two {
	return two{pins: []Pin{{Name: a, Class: Analog}, {Name: b, Right: true, Class: Analog}}}
}
func (e *two) Pins() []Pin                     { return e.pins }
func (e *two) Setup(b *Builder, n []int)       { e.n, e.m = n[0], n[1]; e.p = b.Pair(e.n, e.m) }
func (e *two) v(a *Island) float64             { return a.V(e.n) - a.V(e.m) }
func (e *two) v0(a *Island) float64            { return a.V0(e.n) - a.V0(e.m) }
func (e *two) Currents(_ *Island, i []float64) { i[0], i[1] = e.i, -e.i }

// load adds i = g·v + c, flowing from a to b.
func (e *two) load(a *Island, g, c float64) {
	a.Cond(e.p, g)
	a.Inject(e.n, -c)
	a.Inject(e.m, c)
}

// ------------------------------------------------------------ resistor

// Resistor: Ohm's law, i = v / R.
type Resistor struct {
	two
	g, watts float64
}

func NewResistor() *Resistor { return &Resistor{two: twoPins("a", "b")} }
func (e *Resistor) Set(v []float64) { // ohms, the power it stands
	e.g, e.watts = 1/max(v[0], 1e-6), 0.25
	if len(v) > 1 {
		e.watts = v[1]
	}
}
func (e *Resistor) Load(a *Island)   { a.Cond(e.p, e.g) }
func (e *Resistor) Accept(a *Island) { e.i = e.g * e.v(a) }

// Pot is a resistor with a sliding tap: two resistors that share R.
type Pot struct {
	pins   []Pin
	n      []int
	p1, p2 Pair
	g1, g2 float64
	i1, i2 float64
}

func NewPot() *Pot {
	return &Pot{pins: []Pin{{Name: "a", Class: Analog}, {Name: "tap", Right: true, Class: Analog}, {Name: "b", Right: true, Class: Analog}}}
}
func (e *Pot) Pins() []Pin { return e.pins }
func (e *Pot) Set(v []float64) { // ohms, position 0..1 (0: the tap at a)
	x := min(max(v[1], 0), 1)
	e.g1, e.g2 = 1/max(v[0]*x, 0.1), 1/max(v[0]*(1-x), 0.1)
}
func (e *Pot) Setup(b *Builder, n []int) {
	e.n = n
	e.p1, e.p2 = b.Pair(n[0], n[1]), b.Pair(n[1], n[2])
}
func (e *Pot) Load(a *Island) { a.Cond(e.p1, e.g1); a.Cond(e.p2, e.g2) }
func (e *Pot) Accept(a *Island) {
	e.i1, e.i2 = e.g1*(a.V(e.n[0])-a.V(e.n[1])), e.g2*(a.V(e.n[1])-a.V(e.n[2]))
}
func (e *Pot) Currents(_ *Island, i []float64) { i[0], i[1], i[2] = e.i1, e.i2-e.i1, -e.i2 }

// ----------------------------------------------------------- capacitor

// Capacitor stores charge: i = C · dv/dt.
type Capacitor struct {
	two
	c, v00 float64
	s      slope
	begun  bool
	mate   *Inductor // a coil in a row with it, see inTune
}

func NewCapacitor() *Capacitor { return &Capacitor{two: twoPins("a", "b")} }
func (e *Capacitor) Set(v []float64) { // farads, starting volts
	e.c = max(v[0], 1e-18)
	if len(v) > 1 {
		if !e.begun || v[1] != e.v00 {
			e.s = slope{x0: v[1]}
		}
		e.v00 = v[1]
	}
	e.begun = true
}
func (e *Capacitor) Load(a *Island) {
	g, c := e.next(a) // v = g·dv + c → i = C/g · (v − c)
	k := e.c / g
	e.load(a, k, -k*c)
}
func (e *Capacitor) next(a *Island) (g, c float64) {
	if e.mate != nil {
		return inTune(a, &e.s, e.mate.l, e.c)
	}
	return e.s.next(a)
}
func (e *Capacitor) Accept(a *Island) {
	g, c := e.next(a)
	v := e.v(a)
	d := (v - c) / g
	e.i = e.c * d
	e.s.accept(a, v, d)
}
func (e *Capacitor) Limit(a *Island) float64 { return e.s.limit(a, e.v(a), 1e-4, 2e-5) }

// ---------------------------------------------------------------- coil

// Inductor resists changes of its current: v = L · di/dt (and R · i for
// the wire it is made of).
type Inductor struct {
	two
	l, r           float64
	k              int
	nk, mk, kn, km int32
	kk             int32
	s              slope
	mate           *Capacitor // a capacitor in a row with it, see inTune
}

// inTune: a coil and a capacitor in a row, with nothing else at the wire
// between them, swing at one pitch, 1/(2π√(LC)). The trapezoidal rule
// runs slightly slow (more so the longer the step). Stretching the step in
// both of them by the same bit makes the pitch exact, as Crystal does.
//
// The steps in between that calm false ringing (see slope.accept) would
// brake a crystal, so it doesn't take part in them.
func inTune(a *Island, s *slope, l, c float64) (g, k float64) {
	x := a.H / 2 / math.Sqrt(l*c)
	if !a.Trap && !quartz(l, c) || x > 1 {
		return s.next(a)
	}
	g = a.H / 2
	if x > 1e-3 {
		g *= math.Tan(x) / x
	}
	return g, s.x0 + g*s.d0
}

// quartz: √(L/C) above a megohm. No real coil has that, but a crystal
// drawn as a circuit.
func quartz(l, c float64) bool { return l > 1e12*c }

func (e *Inductor) next(a *Island) (g, c float64) {
	if e.mate != nil {
		return inTune(a, &e.s, e.l, e.mate.c)
	}
	return e.s.next(a)
}

func NewInductor() *Inductor        { return &Inductor{two: twoPins("a", "b")} }
func (e *Inductor) Set(v []float64) { e.l, e.r = max(v[0], 1e-15), max(v[1], 0) }
func (e *Inductor) Setup(b *Builder, n []int) {
	e.n, e.m = n[0], n[1]
	e.k = b.Unknown()
	e.nk, e.mk, e.kn, e.km, e.kk = b.Slot(e.n, e.k), b.Slot(e.m, e.k), b.Slot(e.k, e.n), b.Slot(e.k, e.m), b.Slot(e.k, e.k)
}
func (e *Inductor) Load(a *Island) {
	g, c := e.next(a) // i = g·di + c, v = R·i + L·di → v − (R + L/g)·i = −L/g·c
	a.Add(e.nk, 1)
	a.Add(e.mk, -1)
	a.Add(e.kn, 1)
	a.Add(e.km, -1)
	a.Add(e.kk, -(e.r + e.l/g))
	a.Inject(e.k, -e.l/g*c)
}
func (e *Inductor) Accept(a *Island) {
	g, c := e.next(a)
	e.i = a.V(e.k)
	e.s.accept(a, e.i, (e.i-c)/g)
}
func (e *Inductor) Limit(a *Island) float64 {
	h := e.s.limit(a, a.V(e.k), 1e-4, 1e-8)
	// A crystal's first swings are picoamperes, far below what counts
	// otherwise.
	if m := e.mate; m != nil && quartz(e.l, m.c) {
		if w := 1 / math.Sqrt(e.l*m.c); e.s.pk > 0.01*w*m.c {
			return min(h, 2*math.Pi/w/32)
		}
	}
	return h
}

// Transformer: two coils sharing their field. Coil 2 has ratio² times
// coil 1's inductance; coupling says how much of the field is shared.
type Transformer struct {
	pins      []Pin
	n         []int
	k         [2]int
	l1, l2, m float64
	s         [2]slope
	nk, kn    [4]int32
	kk        [4]int32
	i1, i2    float64
}

func NewTransformer() *Transformer {
	return &Transformer{pins: []Pin{{Name: "p1", Class: Analog}, {Name: "p2", Class: Analog}, {Name: "s1", Right: true, Class: Analog}, {Name: "s2", Right: true, Class: Analog}}}
}
func (e *Transformer) Pins() []Pin { return e.pins }
func (e *Transformer) Set(v []float64) { // henries (primary), ratio (secondary/primary turns), coupling
	e.l1 = max(v[0], 1e-12)
	e.l2 = e.l1 * v[1] * v[1]
	e.m = min(v[2], 0.99999) * math.Sqrt(e.l1*e.l2)
}
func (e *Transformer) Setup(b *Builder, n []int) {
	e.n = n
	e.k = [2]int{b.Unknown(), b.Unknown()}
	for i := 0; i < 4; i++ {
		e.nk[i], e.kn[i] = b.Slot(n[i], e.k[i/2]), b.Slot(e.k[i/2], n[i])
	}
	e.kk = [4]int32{b.Slot(e.k[0], e.k[0]), b.Slot(e.k[0], e.k[1]), b.Slot(e.k[1], e.k[0]), b.Slot(e.k[1], e.k[1])}
}
func (e *Transformer) Load(a *Island) {
	for i := 0; i < 4; i++ {
		s := 1 - 2*float64(i&1)
		a.Add(e.nk[i], s)
		a.Add(e.kn[i], s)
	}
	g, c1 := e.s[0].next(a)
	_, c2 := e.s[1].next(a)
	const r = 1e-3
	a.Add(e.kk[0], -(e.l1/g + r))
	a.Add(e.kk[1], -e.m/g)
	a.Add(e.kk[2], -e.m/g)
	a.Add(e.kk[3], -(e.l2/g + r))
	a.Inject(e.k[0], -(e.l1*c1+e.m*c2)/g)
	a.Inject(e.k[1], -(e.m*c1+e.l2*c2)/g)
}
func (e *Transformer) Accept(a *Island) {
	for i := range e.s {
		g, c := e.s[i].next(a)
		x := a.V(e.k[i])
		e.s[i].accept(a, x, (x-c)/g)
	}
	e.i1, e.i2 = a.V(e.k[0]), a.V(e.k[1])
}
func (e *Transformer) Limit(a *Island) float64 {
	return min(e.s[0].limit(a, a.V(e.k[0]), 3e-4, 1e-7), e.s[1].limit(a, a.V(e.k[1]), 3e-4, 1e-7))
}
func (e *Transformer) Currents(_ *Island, i []float64) {
	i[0], i[1], i[2], i[3] = e.i1, -e.i1, e.i2, -e.i2
}

// ------------------------------------------------------------- crystal

// Crystal is a quartz crystal by its electrical double: a tiny tuning
// fork that bends when a voltage is put on it and makes a voltage when it
// bends. Its mass acts as a coil (thousands of henries!), its springiness
// as a capacitor (femtofarads), its friction as a resistor, all in
// series; C0 is the plain capacitance of the electrodes.
type Crystal struct {
	two
	w, l, c, r, c0 float64
	k              int
	nk, mk, kn, km int32
	kk             int32
	i0, vl0, uc0   float64 // the fork's speed, the force on its mass, its bend
	s0             slope   // C0's voltage
	amp            float64
	begun          bool
}

func NewCrystal() *Crystal { return &Crystal{two: twoPins("a", "b")} }
func (e *Crystal) Set(v []float64) { // hertz, Q, motional farads, C0
	f, q, c := max(v[0], 1), max(v[1], 1), max(v[2], 1e-20)
	e.w = 2 * math.Pi * f
	e.c = c
	e.l = 1 / (e.w * e.w * c)
	e.r = e.w * e.l / q
	e.c0 = max(v[3], 1e-15)
	if !e.begun {
		e.begun = true
		e.uc0 = 0.02 // a nudge: a real one starts from thermal noise, which takes longer
	}
}
func (e *Crystal) Setup(b *Builder, n []int) {
	e.two.Setup(b, n)
	e.k = b.Unknown()
	e.nk, e.mk, e.kn, e.km, e.kk = b.Slot(e.n, e.k), b.Slot(e.m, e.k), b.Slot(e.k, e.n), b.Slot(e.k, e.m), b.Slot(e.k, e.k)
}

// half is half the step, stretched so that the trapezoidal rule, which
// runs slightly slow, hits the crystal's frequency exactly.
func (e *Crystal) half(a *Island) float64 { return math.Tan(min(e.w*a.H/2, 1.2)) / e.w }

func (e *Crystal) Load(a *Island) {
	h := e.half(a)
	// v = R·i + L·di/dt + u, C·du/dt = i, both by the trapezoidal rule.
	z := e.r + e.l/h + h/e.c
	c := -e.l/h*e.i0 - e.vl0 + e.uc0 + h/e.c*e.i0
	a.Add(e.nk, 1)
	a.Add(e.mk, -1)
	a.Add(e.kn, 1)
	a.Add(e.km, -1)
	a.Add(e.kk, -z)
	a.Inject(e.k, c)
	g, x := e.s0.next(a)
	k := e.c0 / g
	e.load(a, k, -k*x)
}
func (e *Crystal) Accept(a *Island) {
	h, i := e.half(a), a.V(e.k)
	e.vl0 = e.l/h*(i-e.i0) - e.vl0
	e.uc0 += h / e.c * (i + e.i0)
	e.i0 = i
	e.amp = max(e.amp*(1-a.H*e.w/60), math.Abs(e.uc0))
	g, c := e.s0.next(a)
	v := e.v(a)
	d := (v - c) / g
	e.i = i + e.c0*d
	e.s0.accept(a, v, d)
}
func (e *Crystal) Limit(a *Island) float64 {
	h := e.s0.limit(a, e.v(a), 1e-3, 1e-3)
	if e.amp < 0.01 && math.Abs(e.s0.d0)*a.H < 1e-3 {
		return h // (at rest, and nobody pushes: no need to look 32 times per swing)
	}
	return min(h, 2*math.Pi/e.w/32)
}

// View: the bend of the fork (−1..1 of its largest lately) and its size.
func (e *Crystal) View(now Time) any {
	return map[string]any{"bend": e.uc0 / max(e.amp, 1e-9), "amp": e.amp, "l": e.l, "r": e.r}
}

// ------------------------------------------------------------- sources

// source is a voltage source with an inner resistance.
type source struct {
	two
	r     float64
	volts func(t float64) float64
	now   float64
}

func (e *source) Load(a *Island) {
	g := 1 / max(e.r, 1e-3)
	e.now = e.volts(a.T.Seconds())
	e.load(a, g, -g*e.now)
}
func (e *source) Accept(a *Island) { e.i = (e.v(a) - e.now) / max(e.r, 1e-3) }

// Battery: a steady voltage; + is on the right, where current comes out.
type Battery struct{ source }

func NewBattery() *Battery {
	e := &Battery{source{two: twoPins("-", "+")}}
	return e
}
func (e *Battery) Set(v []float64) {
	u := v[0]
	e.r = v[1]
	e.volts = func(float64) float64 { return -u }
}

// Supply is a voltage against ground with one pin.
type Supply struct {
	pins []Pin
	n    int
	s    int32
	v, i float64
}

const supplyOhms = 0.01

func NewSupply() *Supply {
	return &Supply{pins: []Pin{{Name: "+", Right: true, Class: Analog}}}
}
func (e *Supply) Pins() []Pin                     { return e.pins }
func (e *Supply) Set(v []float64)                 { e.v = v[0] }
func (e *Supply) Setup(b *Builder, n []int)       { e.n = n[0]; e.s = b.Slot(e.n, e.n) }
func (e *Supply) Load(a *Island)                  { a.Add(e.s, 1/supplyOhms); a.Inject(e.n, e.v/supplyOhms) }
func (e *Supply) Accept(a *Island)                { e.i = (a.V(e.n) - e.v) / supplyOhms }
func (e *Supply) Currents(_ *Island, i []float64) { i[0] = e.i }

// Generator makes a wave: sine, square, triangle, saw, pulse.
type Generator struct {
	source
	shape           int
	amp, f, off, dc float64
	ph, t0, last    float64 // the phase at t0 (so changing f doesn't jump); the present time
}

func NewGenerator() *Generator {
	e := &Generator{source: source{two: twoPins("-", "+")}}
	e.volts = func(t float64) float64 { return -e.wave(e.phase(t)) }
	return e
}
func (e *Generator) Set(v []float64) { // shape, hertz, volts (peak), offset, duty, inner ohms
	if f := max(v[1], 0); f != e.f {
		// keep the phase where it is
		e.ph = e.phase(e.last)
		e.t0 = e.last
		e.f = f
	}
	e.shape, e.amp, e.off, e.dc, e.r = int(v[0]+0.5), v[2], v[3], min(max(v[4], 0.01), 0.99), v[5]
}
func (e *Generator) phase(t float64) float64 {
	x := e.ph + (t-e.t0)*e.f
	return x - math.Floor(x)
}
func (e *Generator) wave(p float64) float64 {
	switch e.shape {
	case 1: // square
		if p < e.dc-1e-9 {
			return e.off + e.amp
		}
		return e.off - e.amp
	case 2: // triangle
		return e.off + e.amp*(1-4*math.Abs(math.Mod(p+0.25, 1)-0.5))
	case 3: // saw
		return e.off + e.amp*(2*p-1)
	case 4: // pulse: 0 to amp
		if p < e.dc-1e-9 {
			return e.off + e.amp
		}
		return e.off
	}
	return e.off + e.amp*math.Sin(2*math.Pi*p)
}

func (e *Generator) Accept(a *Island) { e.source.Accept(a); e.last = a.T.Seconds() }

// Limit: enough points to draw a sine well.
func (e *Generator) Limit(a *Island) float64 {
	if e.shape == 0 && e.f > 0 {
		return 1 / e.f / 40
	}
	return math.Inf(1)
}

// Next is the wave's next corner or jump. A step ends just before a jump
// and another begins just after it.
func (e *Generator) Next(t Time) Time {
	if e.f <= 0 || e.shape == 0 {
		return never
	}
	var at []float64
	switch e.shape {
	case 1, 4:
		at = []float64{0, e.dc}
	case 2:
		at = []float64{0.25, 0.75}
	case 3:
		at = []float64{0}
	}
	now := t.Seconds()
	x := e.ph + (now-e.t0)*e.f
	best := math.Inf(1)
	for _, p := range at {
		k := math.Floor(x-p) + 1
		tt := e.t0 + (k+p-e.ph)/e.f
		if (tt-now)*e.f < 1e-9 {
			tt += 1 / e.f
		}
		best = min(best, tt)
	}
	n := FromSeconds(best)
	if n-2 > t {
		return n - 1
	}
	return n + 1
}

// CurrentSource pushes a steady current out of its + end whatever the
// voltage.
type CurrentSource struct {
	two
	a float64
}

func NewCurrentSource() *CurrentSource    { return &CurrentSource{two: twoPins("-", "+")} }
func (e *CurrentSource) Set(v []float64)  { e.a = v[0] }
func (e *CurrentSource) Load(a *Island)   { e.load(a, 1e-9, e.a) }
func (e *CurrentSource) Accept(a *Island) { e.i = e.a }

// Switch joins its ends (closed) or doesn't.
type Switch struct {
	two
	g float64
}

func NewSwitch() *Switch { return &Switch{two: twoPins("a", "b")} }
func (e *Switch) Set(v []float64) {
	e.g = 1e-12
	if v[0] >= 0.5 {
		e.g = 100
	}
}
func (e *Switch) Load(a *Island)   { a.Cond(e.p, e.g) }
func (e *Switch) Accept(a *Island) { e.i = e.g * e.v(a) }

// Changeover connects its common pin to one of two others.
type Changeover struct {
	pins   []Pin
	n      []int
	p1, p2 Pair
	g1, g2 float64
	i1, i2 float64
}

func NewChangeover() *Changeover {
	return &Changeover{pins: []Pin{{Name: "com", Class: Analog}, {Name: "up", Right: true, Class: Analog}, {Name: "down", Right: true, Class: Analog}}}
}
func (e *Changeover) Pins() []Pin { return e.pins }
func (e *Changeover) Set(v []float64) {
	e.g1, e.g2 = 1e-12, 100
	if v[0] >= 0.5 {
		e.g1, e.g2 = 100, 1e-12
	}
}
func (e *Changeover) Setup(b *Builder, n []int) {
	e.n = n
	e.p1, e.p2 = b.Pair(n[0], n[1]), b.Pair(n[0], n[2])
}
func (e *Changeover) Load(a *Island) { a.Cond(e.p1, e.g1); a.Cond(e.p2, e.g2) }
func (e *Changeover) Accept(a *Island) {
	e.i1, e.i2 = e.g1*(a.V(e.n[0])-a.V(e.n[1])), e.g2*(a.V(e.n[0])-a.V(e.n[2]))
}
func (e *Changeover) Currents(_ *Island, i []float64) { i[0], i[1], i[2] = e.i1+e.i2, -e.i1, -e.i2 }

// Lamp is a filament: its resistance rises about tenfold as it heats, and
// it glows by its heat.
type Lamp struct {
	two
	rated, watts float64
	heat         float64 // 0 cold … 1 at its rated power
}

func NewLamp() *Lamp            { return &Lamp{two: twoPins("a", "b")} }
func (e *Lamp) Set(v []float64) { e.rated, e.watts = max(v[0], 0.1), max(v[1], 1e-3) }
func (e *Lamp) g() float64 {
	hot := e.rated * e.rated / e.watts
	return 1 / (hot * (0.1 + 0.9*math.Sqrt(min(max(e.heat, 0), 4))))
}
func (e *Lamp) Load(a *Island) { a.Cond(e.p, e.g()) }
func (e *Lamp) Accept(a *Island) {
	v := e.v(a)
	e.i = e.g() * v
	e.heat += (v*e.i/e.watts - e.heat) * (1 - math.Exp(-a.H/0.05))
}
func (e *Lamp) Limit(a *Island) float64 { return 5e-3 }
func (e *Lamp) View(now Time) any       { return map[string]any{"lit": e.heat} }
