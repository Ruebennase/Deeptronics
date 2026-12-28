package circuit

import "math"

const vTherm = 0.02585 // kT/q at room temperature (V)

// limExp is e^x, continued as a straight line for large x (the guesses of
// Newton's method can be wild).
func limExp(x float64) (y, dy float64) {
	if x > 80 {
		e := math.Exp(80)
		return e * (1 + x - 80), e
	}
	e := math.Exp(x)
	return e, e
}

// junction is a pn junction: i = Is·(e^(v/nVt) − 1). lim holds back the
// guess from jumping up the exponential (SPICE's pnjlim).
type junction struct {
	is, nvt, crit float64
	v             float64 // the voltage used last round
}

func newJunction(is, n float64) junction {
	nvt := n * vTherm
	return junction{is: is, nvt: nvt, crit: nvt * math.Log(nvt/(math.Sqrt2*is))}
}

func (j *junction) lim(a *Island, v float64) float64 {
	old := j.v
	if v > j.crit && math.Abs(v-old) > 2*j.nvt {
		w := v
		if old > 0 {
			if x := 1 + (v-old)/j.nvt; x > 0 {
				w = old + j.nvt*math.Log(x)
			} else {
				w = j.crit
			}
		} else {
			w = j.nvt * math.Log(v/j.nvt)
		}
		if math.Abs(w-v) > 1e-9 {
			a.Again()
		}
		v = w
	}
	j.v = v
	return v
}

func (j *junction) at(v float64) (i, g float64) {
	e, d := limExp(v / j.nvt)
	return j.is * (e - 1), j.is*d/j.nvt + 1e-12
}

// ---------------------------------------------------------------- diode

// Diode lets current through one way, once about 0.6 V push it. With a
// breakdown voltage (Zener) it also lets it through backwards there.
type Diode struct {
	two
	j, z  junction
	vz    float64
	zener bool
	avg   float64 // the current lately (A), for the light
	peak  float64
	light bool
	rs    float64
	last  float64
}

// NewDiode makes a diode with saturation current is and emission n.
func NewDiode() *Diode {
	return &Diode{two: twoPins("a", "k"), j: newJunction(2.5e-9, 1.75)}
}

// NewZener: conducts backwards at its breakdown voltage.
func NewZener() *Diode {
	d := NewDiode()
	d.zener = true
	d.z = newJunction(1e-9, 1)
	return d
}

// NewLED: like a diode, but needs more voltage (by colour) and shines.
func NewLED() *Diode {
	d := NewDiode()
	d.light = true
	return d
}

// LEDVolts: the forward voltage at 10 mA of red, yellow, green, blue,
// white LEDs, in the order of the colour menu.
var LEDVolts = []float64{1.8, 2.0, 2.1, 3.0, 3.1}

func (e *Diode) Curved() bool { return true }
func (e *Diode) Set(v []float64) {
	switch {
	case e.zener:
		e.vz = max(v[0], 1)
	case e.light:
		// The curve that gives 10 mA at the colour's voltage.
		u := LEDVolts[min(max(int(v[0]+0.5), 0), len(LEDVolts)-1)]
		n := u / 1.8 * 2
		e.j = newJunction(0.01/math.Exp(u/(n*vTherm)), n)
	}
}
func (e *Diode) Load(a *Island) {
	v := e.j.lim(a, e.v(a))
	i, g := e.j.at(v)
	if e.zener {
		w := e.z.lim(a, -e.v(a)-e.vz+0.35)
		zi, zg := e.z.at(w)
		// the junction seen from the other side, shifted by its breakdown
		i0 := zi + zg*(-w) // at w = 0
		e.load(a, zg, -(i0 + zg*(-e.vz+0.35)))
		e.load(a, g, i-g*v)
		return
	}
	e.load(a, g, i-g*v)
}
func (e *Diode) Accept(a *Island) {
	e.i, _ = e.j.at(e.v(a))
	if e.zener {
		zi, _ := e.z.at(-e.v(a) - e.vz + 0.35)
		e.i -= zi
	}
	if !e.light {
		return
	}
	// The eye sees the average over some 30 ms.
	dt := a.T.Seconds() - e.last
	e.last = a.T.Seconds()
	if !a.dynamic {
		e.avg = e.i
		return
	}
	e.avg += (e.i - e.avg) * (1 - math.Exp(-dt/0.02))
}
func (e *Diode) View(now Time) any {
	if !e.light {
		return nil
	}
	return map[string]any{"ma": e.avg * 1e3}
}

// ------------------------------------------------------------ transistor

// BJT is a bipolar transistor (Ebers–Moll with Early effect): a small
// base current lets a β times larger one flow from collector to emitter.
type BJT struct {
	pins     []Pin
	n        []int // b, c, e
	s        [9]int32
	sg       float64 // +1 npn, −1 pnp
	bf, br   float64
	va       float64
	be, bc   junction
	cbe, cbc slope
	pbe, pbc Pair
	c        float64
	ib, ic   float64
}

func NewBJT(pnp bool) *BJT {
	e := &BJT{sg: 1, br: 4, va: 80, c: 8e-12,
		pins: []Pin{{Name: "b", Class: Analog}, {Name: "c", Right: true, Class: Analog}, {Name: "e", Right: true, Class: Analog}}}
	if pnp {
		e.sg = -1
	}
	e.be, e.bc = newJunction(1e-14, 1), newJunction(1e-14, 1)
	return e
}
func (e *BJT) Pins() []Pin     { return e.pins }
func (e *BJT) Curved() bool    { return true }
func (e *BJT) Set(v []float64) { e.bf = max(v[0], 1) }
func (e *BJT) Setup(b *Builder, n []int) {
	e.n = n
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			e.s[3*r+c] = b.Slot(n[r], n[c])
		}
	}
	e.pbe, e.pbc = b.Pair(n[0], n[2]), b.Pair(n[0], n[1])
}

// at gives the base and collector currents (npn sense) and their slopes
// by the two junction voltages.
func (e *BJT) at(vbe, vbc float64) (ib, ic, gbe, gbc, gfe, gfc float64) {
	f, gf := e.be.at(vbe)
	r, gr := e.bc.at(vbc)
	early := max(1-vbc/e.va, 0.1)
	ib = f/e.bf + r/e.br
	ic = (f-r)*early - r/e.br
	gbe, gbc = gf/e.bf, gr/e.br
	gfe = gf * early
	gfc = -gr*early - gr/e.br
	if early > 0.1 {
		gfc -= (f - r) / e.va
	}
	return
}
func (e *BJT) Load(a *Island) {
	vb, vc, ve := a.V(e.n[0]), a.V(e.n[1]), a.V(e.n[2])
	vbe, vbc := e.be.lim(a, e.sg*(vb-ve)), e.bc.lim(a, e.sg*(vb-vc))
	ib, ic, gbe, gbc, gfe, gfc := e.at(vbe, vbc)
	// ib = Ib0 + gbe·vbe + gbc·vbc ; ic likewise, into the pins.
	ib0, ic0 := ib-gbe*vbe-gbc*vbc, ic-gfe*vbe-gfc*vbc
	a.Add(e.s[0], gbe+gbc)
	a.Add(e.s[1], -gbc)
	a.Add(e.s[2], -gbe)
	a.Add(e.s[3], gfe+gfc)
	a.Add(e.s[4], -gfc)
	a.Add(e.s[5], -gfe)
	a.Add(e.s[6], -(gbe + gbc + gfe + gfc))
	a.Add(e.s[7], gbc+gfc)
	a.Add(e.s[8], gbe+gfe)
	a.Inject(e.n[0], -e.sg*ib0)
	a.Inject(e.n[1], -e.sg*ic0)
	a.Inject(e.n[2], e.sg*(ib0+ic0))
	loadCap(a, e.pbe, e.n[0], e.n[2], e.c, &e.cbe)
	loadCap(a, e.pbc, e.n[0], e.n[1], e.c/2, &e.cbc)
}
func (e *BJT) Accept(a *Island) {
	vb, vc, ve := a.V(e.n[0]), a.V(e.n[1]), a.V(e.n[2])
	ib, ic, _, _, _, _ := e.at(e.sg*(vb-ve), e.sg*(vb-vc))
	i1 := acceptCap(a, vb-ve, e.c, &e.cbe)
	i2 := acceptCap(a, vb-vc, e.c/2, &e.cbc)
	e.ib, e.ic = e.sg*ib+i1+i2, e.sg*ic-i2
}
func (e *BJT) Limit(a *Island) float64 {
	vb, vc, ve := a.V(e.n[0]), a.V(e.n[1]), a.V(e.n[2])
	return min(e.cbe.limit(a, vb-ve, 1e-3, 2e-3), e.cbc.limit(a, vb-vc, 1e-3, 2e-3))
}
func (e *BJT) Currents(_ *Island, i []float64) { i[0], i[1], i[2] = e.ib, e.ic, -(e.ib + e.ic) }

// loadCap and acceptCap: a capacitor inside another part.
func loadCap(a *Island, p Pair, n, m int, c float64, s *slope) {
	g, x := s.next(a)
	k := c / g
	a.Cond(p, k)
	a.Inject(n, k*x)
	a.Inject(m, -k*x)
}
func acceptCap(a *Island, v, c float64, s *slope) float64 {
	g, x := s.next(a)
	d := (v - x) / g
	s.accept(a, v, d)
	return c * d
}

// MOSFET (level 1): the gate's voltage, not its current, opens a channel
// between drain and source. No steady gate current at all: that is why a
// watch chip runs for years on a button cell.
type MOSFET struct {
	pins     []Pin
	n        []int // g, d, s
	st       [9]int32
	sg       float64 // +1 n-channel, −1 p-channel
	vt, k, c float64
	pgs, pgd Pair
	cgs, cgd slope
	vgs      float64
	ig, id   float64
	igd      float64
}

func NewMOSFET(p bool) *MOSFET {
	e := &MOSFET{sg: 1, pins: []Pin{{Name: "g", Class: Analog}, {Name: "d", Right: true, Class: Analog}, {Name: "s", Right: true, Class: Analog}}}
	if p {
		e.sg = -1
	}
	return e
}
func (e *MOSFET) Pins() []Pin     { return e.pins }
func (e *MOSFET) Curved() bool    { return true }
func (e *MOSFET) Set(v []float64) { e.vt, e.k, e.c = v[0], max(v[1], 1e-9), max(v[2], 1e-17) }
func (e *MOSFET) Setup(b *Builder, n []int) {
	e.n = n
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			e.st[3*r+c] = b.Slot(n[r], n[c])
		}
	}
	e.pgs, e.pgd = b.Pair(n[0], n[2]), b.Pair(n[0], n[1])
}

// channel: the current from drain to source (n-channel sense) and its
// slopes, for vds ≥ 0.
func (e *MOSFET) channel(vgs, vds float64) (i, gm, gds float64) {
	ov := vgs - e.vt
	const lam = 0.01
	if ov <= 0 {
		return 1e-12 * vds, 0, 1e-12
	}
	m := 1 + lam*vds
	if vds < ov { // a voltage-controlled resistor
		i = e.k * (ov*vds - vds*vds/2) * m
		return i, e.k * vds * m, e.k*(ov-vds)*m + e.k*(ov*vds-vds*vds/2)*lam + 1e-12
	}
	i = e.k / 2 * ov * ov * m // saturated: a current source
	return i, e.k * ov * m, e.k/2*ov*ov*lam + 1e-12
}
func (e *MOSFET) Load(a *Island) {
	vg, vd, vs := e.sg*a.V(e.n[0]), e.sg*a.V(e.n[1]), e.sg*a.V(e.n[2])
	d, s := 1, 2
	if vd < vs { // the channel has no direction of its own: swap the ends
		d, s, vd, vs = 2, 1, vs, vd
	}
	vgs, vds := vg-vs, vd-vs
	// Hold back big moves of the gate.
	if a.Iter > 0 {
		if dv := vgs - e.vgs; math.Abs(dv) > 1 {
			vgs = e.vgs + math.Copysign(1, dv)
			a.Again()
		}
	}
	e.vgs = vgs
	i, gm, gds := e.channel(vgs, vds)
	i0 := e.sg * (i - gm*vgs - gds*vds)
	at := func(r, c int) int32 { return e.st[3*r+c] }
	a.Add(at(d, 0), gm)
	a.Add(at(d, d), gds)
	a.Add(at(d, s), -gm-gds)
	a.Add(at(s, 0), -gm)
	a.Add(at(s, d), -gds)
	a.Add(at(s, s), gm+gds)
	a.Inject(e.n[d], -i0)
	a.Inject(e.n[s], i0)
	loadCap(a, e.pgs, e.n[0], e.n[2], e.c/2, &e.cgs)
	loadCap(a, e.pgd, e.n[0], e.n[1], e.c/2, &e.cgd)
}
func (e *MOSFET) Accept(a *Island) {
	vg, vd, vs := a.V(e.n[0]), a.V(e.n[1]), a.V(e.n[2])
	g, d, s := e.sg*vg, e.sg*vd, e.sg*vs
	sw := 1.0
	if d < s {
		d, s, sw = s, d, -1
	}
	i, _, _ := e.channel(g-s, d-s)
	i1 := acceptCap(a, vg-vs, e.c/2, &e.cgs)
	i2 := acceptCap(a, vg-vd, e.c/2, &e.cgd)
	e.ig, e.id = i1+i2, e.sg*sw*i-i2
}
func (e *MOSFET) Limit(a *Island) float64 {
	vg, vd, vs := a.V(e.n[0]), a.V(e.n[1]), a.V(e.n[2])
	return min(e.cgs.limit(a, vg-vs, 1e-3, 2e-3), e.cgd.limit(a, vg-vd, 1e-3, 2e-3))
}
func (e *MOSFET) Currents(_ *Island, i []float64) { i[0], i[1], i[2] = e.ig, e.id, -(e.ig + e.id) }
