package circuit

import (
	"math"
)

// Island is a group of analog nets joined by parts, solved together.
//
// The method is modified nodal analysis: one unknown per net (its
// voltage) and one per part whose current must be known too (a voltage
// source, a coil), one equation each: the currents into every net add up
// to zero (Kirchhoff). Curved parts (diodes, transistors) are replaced by
// their tangent at the present guess and the system is solved again until
// nothing moves any more (Newton's method). Coils and capacitors become,
// for one time step, a resistor and a source that remember the last step
// (trapezoidal rule, or backward Euler just after a jump).
type Island struct {
	sim   *Sim
	nets  []int32 // the net behind unknown i+1 (the first len(nets) unknowns)
	n     int     // unknowns, ground not counted
	mat   lu
	pos   []slotPos
	a     []float64 // matrix entries (slot 0: ground's, thrown away)
	b     []float64 // right-hand sides ([0]: ground's)
	x     []float64 // the present solution ([0]: ground = 0)
	x0    []float64 // the last accepted one
	xn    []float64
	diag  []int32
	parts []*part
	curvy bool // has parts that need several rounds
	drv   []*driver
	dins  []*dinput

	dynamic bool
	dyns    []Dynamic
	sws     []Switcher
	jmps    []Jumper
	samples []sampleRef

	t0    Time // solved up to here
	next  Time // the step being planned ends here (never: nothing to do)
	hWant float64
	since int  // steps since the last jump
	redo  bool // solve again now (a value changed)
	calm  bool // the next step is a backward Euler one (stops ringing)

	// For parts, during a step:
	T     Time    // the end of the step
	H     float64 // its length in seconds
	H1    float64 // the step before's length
	Trap  bool    // trapezoidal (else backward Euler)
	First bool    // the first step after a jump: slopes from before don't count
	Iter  int     // round of Newton's method
	again bool    // a part limited its move: not finished yet
	jump  bool    // a part jumped in Accept

	gmin float64
	ties []int32 // one net of each group of parts that has no path to ground
	fail bool    // no solution found lately
}

type sampleRef struct {
	s    Sampler
	pin  int
	node int32
}

// driver is a digital output on an analog net: a voltage behind a
// resistance.
type driver struct {
	node int
	slot int32
	g, v float64
	bit  *drvBit
}

// dinput watches an analog net for the digital inputs on it.
type dinput struct {
	node int
	net  int32
}

// Builder is what parts use to ask for places in the equations.
type Builder struct{ is *Island }

// Unknown adds an unknown (and its equation), for example a current.
func (b *Builder) Unknown() int { b.is.n++; return b.is.n }

// Slot returns the place of row r, column c in the matrix.
func (b *Builder) Slot(r, c int) int32 {
	if r <= 0 || c <= 0 {
		return 0
	}
	b.is.pos = append(b.is.pos, slotPos{int32(r - 1), int32(c - 1)})
	return int32(len(b.is.pos) - 1)
}

// Pair is a conductance between two nets.
type Pair struct{ aa, bb, ab, ba int32 }

// Pair asks for the four places of a conductance between a and b.
func (b *Builder) Pair(n, m int) Pair {
	return Pair{b.Slot(n, n), b.Slot(m, m), b.Slot(n, m), b.Slot(m, n)}
}

// V is the present voltage of unknown n (or a current, for extra ones).
func (a *Island) V(n int) float64 { return a.x[n] }

// V0 is its value at the end of the last accepted step.
func (a *Island) V0(n int) float64 { return a.x0[n] }

// Add adds v to a matrix entry.
func (a *Island) Add(slot int32, v float64) { a.a[slot] += v }

// Cond adds a conductance.
func (a *Island) Cond(p Pair, g float64) {
	a.a[p.aa] += g
	a.a[p.bb] += g
	a.a[p.ab] -= g
	a.a[p.ba] -= g
}

// Inject pushes current i into net n (or adds i to equation n's right side).
func (a *Island) Inject(n int, i float64) { a.b[n] += i }

// Again says the part limited its move: another round is needed.
func (a *Island) Again() { a.again = true }

// Jumped says the part changed suddenly (in Accept): the next step
// starts afresh.
func (a *Island) Jumped() { a.jump = true }

// Now is the time solved up to.
func (a *Island) Now() Time { return a.t0 }

// Sim's logic supply, for parts that mix.
func (a *Island) Vdd() float64 { return a.sim.vdd }

const (
	relTol  = 1e-4
	voltTol = 1e-6
	hMin    = 2e-12
	maxIter = 60
)

// newton solves the equations for the step; false if it didn't settle.
func (a *Island) newton() bool {
	for a.Iter = 0; a.Iter < maxIter; a.Iter++ {
		clear(a.a)
		clear(a.b)
		a.again = false
		for _, p := range a.parts {
			p.solver.Load(a)
		}
		for _, d := range a.drv {
			a.a[d.slot] += d.g
			a.b[d.node] += d.g * d.v
		}
		for _, s := range a.diag {
			a.a[s] += a.gmin
		}
		for _, s := range a.ties {
			a.a[s] += 1e-3
		}
		if !a.mat.ok || !a.mat.factor(a.a) {
			if !a.mat.analyse(a.n, a.pos, a.a) {
				return false
			}
		}
		a.mat.solve(a.b[1:], a.xn[1:])
		done := !a.again
		for i := 1; i <= a.n; i++ {
			v := a.xn[i]
			if v != v || v > 1e12 || v < -1e12 {
				a.mat.ok = false
				return false
			}
			if done {
				tol := relTol*max(math.Abs(v), math.Abs(a.x[i])) + voltTol
				if i > len(a.nets) {
					tol = relTol*max(math.Abs(v), math.Abs(a.x[i])) + 1e-9
				}
				if math.Abs(v-a.x[i]) > tol {
					done = false
				}
			}
		}
		a.x, a.xn = a.xn, a.x
		if !a.curvy || done && a.Iter > 0 {
			return true
		}
	}
	return false
}

// solve finds the state at the end of a step of length h from t0,
// helping when Newton's method gets stuck.
func (a *Island) solve(to Time) bool {
	a.T, a.H = to, max(float64(to-a.t0)*1e-12, 1e-12)
	a.gmin = 1e-12
	copy(a.x, a.x0)
	return a.newton()
}

// hard solves a stubborn point by adding a leak to every net and taking
// it away little by little.
func (a *Island) hard(to Time) bool {
	a.T, a.H = to, max(float64(to-a.t0)*1e-12, 1e-12)
	copy(a.x, a.x0)
	ok := false
	for g := 1e-1; ; g /= 10 {
		a.gmin = max(g, 1e-12)
		ok = a.newton()
		if !ok && g < 1e-4 {
			break
		}
		if g <= 1e-12 {
			break
		}
	}
	a.gmin = 1e-12
	return ok
}

// step advances the island towards a.next (never past it).
func (a *Island) step() {
	to := a.next
	fails := 0
	for {
		a.First = a.since == 0
		a.Trap = a.since >= 2 && !a.calm
		h := float64(to-a.t0) * 1e-12
		ok := a.solve(to)
		if !ok {
			fails++
			if h > hMin*8 && fails < 14 {
				to = a.t0 + max(2, Time(float64(to-a.t0)/8))
				continue
			}
			ok = a.hard(to)
			a.fail = !ok
			if !ok {
				copy(a.x, a.x0) // keep the last good state and go on
			}
		} else {
			a.fail = false
		}
		if ok && h > 100e-12 {
			f := 1.0
			for _, s := range a.sws {
				f = min(f, s.Cross(a))
			}
			for _, d := range a.dins {
				f = min(f, a.sim.crossing(a, d))
			}
			if f < 0.999 {
				nt := a.t0 + max(1, Time(float64(to-a.t0)*f))
				if nt < to {
					to = nt
					continue
				}
			}
		}
		hn := a.sim.maxStep
		if ok {
			for _, d := range a.dyns {
				hn = min(hn, d.Limit(a))
			}
			if hn < 0.4*h && h > hMin {
				nt := a.t0 + max(2, Time(hn*1e12))
				if nt < to {
					to = nt
					continue
				}
			}
		}
		// Accepted.
		a.accept(to, h, hn)
		return
	}
}

func (a *Island) accept(to Time, h, hn float64) {
	a.jump = false
	a.calm = false
	for _, p := range a.parts {
		p.solver.Accept(a)
	}
	a.t0 = to
	a.H1 = max(h, 1e-12)
	copy(a.x0, a.x)
	a.since++
	a.hWant = max(min(hn, 2.5*a.H1), hMin)
	if a.jump {
		a.restart()
	}
	a.plan()
	for _, r := range a.samples {
		r.s.Sample(r.pin, to, a.x[r.node], false)
	}
	for _, d := range a.dins {
		a.sim.senseAnalog(a, d)
	}
}

// restart: something jumped; begin again with a short step.
func (a *Island) restart() {
	a.since = 0
	a.hWant = min(max(a.H1/1000, 10e-12), 100e-9)
}

// plan sets when the next step ends.
func (a *Island) plan() {
	if !a.dynamic {
		a.next = never
		if a.since == 0 {
			a.next = a.t0 + 1
		}
		return
	}
	h := min(a.hWant, a.sim.maxStep)
	a.next = a.t0 + max(1, Time(h*1e12))
	for _, j := range a.jmps {
		if n := j.Next(a.t0); n > a.t0 && n < a.next {
			a.next = n
		}
	}
}

// poke: a value or a digital output changed at the present time.
func (a *Island) poke(now Time) {
	if a.t0 < now && !a.dynamic {
		a.t0 = now // (nothing moved meanwhile)
	}
	a.restart()
	a.plan()
}

// slope follows one quantity that is integrated (a capacitor's voltage, a
// coil's current): its last value and its last two rates of change.
type slope struct {
	x0, d0, d1 float64
	pk         float64 // roughly how big it gets, for the tolerance
	flips      int
}

// next gives x's equation for the step: x = g·d + c, with d the rate of
// change at the step's end.
func (s *slope) next(a *Island) (g, c float64) {
	if a.Trap {
		return a.H / 2, s.x0 + a.H/2*s.d0
	}
	return a.H, s.x0
}

// limit compares x with what the last slopes promised and says how long
// the next step may be: the trapezoidal rule's error per step.
func (s *slope) limit(a *Island, x, rel, abs float64) float64 {
	h := a.H
	if a.First {
		return 2 * h
	}
	tol := rel*max(math.Abs(x), math.Abs(s.x0), s.pk) + abs
	if !a.Trap {
		err := math.Abs(x-s.x0-h*s.d0) / 2
		return min(2.5*h, 0.9*h*math.Sqrt(tol/(err+1e-30)))
	}
	r := h / a.H1
	p := s.x0 + h/2*((2+r)*s.d0-r*s.d1)
	err := math.Abs(x-p) / (3 * (1 + 1/r))
	return min(2.5*h, 0.9*h*math.Cbrt(tol/(err+1e-30)))
}

func (s *slope) accept(a *Island, x, d float64) {
	// The trapezoidal rule can ring on circuits much faster than the
	// step: the slope flips sign every time. One Euler step ends it.
	if a.Trap && (d-s.d0)*(s.d0-s.d1) < 0 {
		if s.flips++; s.flips >= 4 {
			a.calm = true
			s.flips = 0
		}
	} else {
		s.flips = 0
	}
	s.pk = max(s.pk*0.9995, math.Abs(x))
	s.x0, s.d1, s.d0 = x, s.d0, d
}

// crossFrac: v went from v0 to v1 in the step; where it passed th, as a
// part of the step (just past it), or 1 if it didn't or ended close to it.
func crossFrac(v0, v1, th, tol float64) float64 {
	if (v0 < th) == (v1 < th) || math.Abs(v1-th) <= tol {
		return 1
	}
	return min(1, (th-v0)/(v1-v0)+0.3*tol/math.Abs(v1-v0))
}
