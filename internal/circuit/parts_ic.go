package circuit

import "math"

// OpAmp amplifies the difference between its inputs enormously; with
// feedback it settles where they are equal. Modelled by what matters:
// gain falling with frequency (gain × bandwidth is constant), a limited
// slew rate, and an output that can't leave the supply.
type OpAmp struct {
	pins    []Pin
	n       []int
	k       int
	s       [5]int32
	kp, km  int32
	gbw, sr float64
	lo, hi  float64
	x       slope
	i       float64
}

func NewOpAmp() *OpAmp {
	return &OpAmp{pins: []Pin{{Name: "+", Class: Analog}, {Name: "-", Class: Analog}, {Name: "out", Right: true, Class: Analog}}}
}
func (e *OpAmp) Pins() []Pin  { return e.pins }
func (e *OpAmp) Curved() bool { return true }
func (e *OpAmp) Set(v []float64) { // supply +, supply −, gain·bandwidth (Hz), slew rate (V/µs)
	e.hi, e.lo = max(v[0], v[1]+0.1), v[1]
	e.gbw, e.sr = max(v[2], 1), max(v[3], 1e-6)*1e6
}

const opOhms = 50

func (e *OpAmp) Setup(b *Builder, n []int) {
	e.n = n
	e.k = b.Unknown() // the inner voltage, before the output resistance
	e.s[0] = b.Slot(e.k, e.k)
	e.kp, e.km = b.Slot(e.k, n[0]), b.Slot(e.k, n[1])
	e.s[1], e.s[2] = b.Slot(n[2], n[2]), b.Slot(n[2], e.k)
}

// rate: how fast the inner voltage moves for an input difference d.
func (e *OpAmp) rate(d float64) (r, dr float64) {
	w := 2 * math.Pi * e.gbw
	t := math.Tanh(w * d / e.sr)
	return e.sr * t, w*(1-t*t) + w*1e-6
}

// wall pushes the inner voltage back when it leaves the supply.
func (e *OpAmp) wall(x float64) (r, dr float64) {
	k := 2 * e.sr / 1e-3 // 1 mV outside balances any slewing
	if x > e.hi {
		return -k * (x - e.hi), -k
	}
	if x < e.lo {
		return -k * (x - e.lo), -k
	}
	return 0, 0
}
func (e *OpAmp) Load(a *Island) {
	x, d := a.V(e.k), a.V(e.n[0])-a.V(e.n[1])
	r, dr := e.rate(d)
	q, dq := e.wall(x)
	g, c := e.x.next(a)
	const leak = 10 // (rad/s) the finite gain at DC
	// x = g·(r(d) + wall(x) − leak·x) + c, linearised
	a.Add(e.s[0], 1-g*(dq-leak))
	a.Add(e.kp, -g*dr)
	a.Add(e.km, g*dr)
	a.Inject(e.k, c+g*(r-dr*d+q-dq*x))
	a.Add(e.s[1], 1.0/opOhms)
	a.Add(e.s[2], -1.0/opOhms)
}
func (e *OpAmp) Accept(a *Island) {
	g, c := e.x.next(a)
	x := a.V(e.k)
	e.x.accept(a, x, (x-c)/g)
	e.i = (a.V(e.n[2]) - x) / opOhms
}
func (e *OpAmp) Limit(a *Island) float64         { return e.x.limit(a, a.V(e.k), 2e-4, 1e-4) }
func (e *OpAmp) Currents(_ *Island, i []float64) { i[2] = e.i }

// Comparator says which input is higher: its output goes to the supply or
// to 0 V.
type Comparator struct {
	pins   []Pin
	n      []int
	s      int32
	hy, v  float64
	high   bool
	i, now float64
}

func NewComparator() *Comparator {
	return &Comparator{pins: []Pin{{Name: "+", Class: Analog}, {Name: "-", Class: Analog}, {Name: "out", Right: true, Class: Analog}}}
}
func (e *Comparator) Pins() []Pin               { return e.pins }
func (e *Comparator) Set(v []float64)           { e.v, e.hy = v[0], max(v[1], 1e-4) }
func (e *Comparator) Setup(b *Builder, n []int) { e.n = n; e.s = b.Slot(n[2], n[2]) }
func (e *Comparator) Load(a *Island) {
	e.now = 0
	if e.high {
		e.now = e.v
	}
	a.Add(e.s, 1.0/opOhms)
	a.Inject(e.n[2], e.now/opOhms)
}
func (e *Comparator) th() float64 {
	if e.high {
		return -e.hy / 2
	}
	return e.hy / 2
}
func (e *Comparator) Cross(a *Island) float64 {
	return crossFrac(a.V0(e.n[0])-a.V0(e.n[1]), a.V(e.n[0])-a.V(e.n[1]), e.th(), min(e.hy/20, 2e-3))
}
func (e *Comparator) Accept(a *Island) {
	e.i = (a.V(e.n[2]) - e.now) / opOhms
	if h := a.V(e.n[0])-a.V(e.n[1]) > e.th(); h != e.high {
		e.high = h
		a.Jumped()
	}
}
func (e *Comparator) Currents(_ *Island, i []float64) { i[2] = e.i }

// Timer555: two comparators watch a capacitor at ⅓ and ⅔ of the supply
// and set and reset a flip-flop, which drives the output and empties the
// capacitor. The most made chip ever.
type Timer555 struct {
	pins       []Pin
	n          []int // gnd trig out reset | vcc disch thres ctrl
	r1, r2, r3 Pair
	po, pd     Pair
	on         bool
	io, id     float64
	ia, ib, ic float64
}

func NewTimer555() *Timer555 {
	return &Timer555{pins: []Pin{
		{Name: "vcc", Class: Analog}, {Name: "thres", Class: Analog}, {Name: "trig", Class: Analog}, {Name: "reset", Class: Analog}, {Name: "gnd", Class: Analog},
		{Name: "out", Right: true, Class: Analog}, {Name: "disch", Right: true, Class: Analog}, {Name: "ctrl", Right: true, Class: Analog}}}
}

const (
	tVcc = iota
	tThres
	tTrig
	tReset
	tGnd
	tOut
	tDisch
	tCtrl
)

func (e *Timer555) Pins() []Pin   { return e.pins }
func (e *Timer555) Set([]float64) {}
func (e *Timer555) Setup(b *Builder, n []int) {
	e.n = n
	e.r1, e.r2 = b.Pair(n[tVcc], n[tCtrl]), b.Pair(n[tCtrl], n[tGnd])
	e.po, e.pd = b.Pair(n[tOut], n[tVcc]), b.Pair(n[tDisch], n[tGnd])
	e.r3 = b.Pair(n[tOut], n[tGnd])
}
func (e *Timer555) g() (up, down, dis float64) {
	if e.on {
		return 1.0 / 30, 1e-9, 1e-9
	}
	return 1e-9, 1.0 / 15, 1.0 / 15
}
func (e *Timer555) Load(a *Island) {
	a.Cond(e.r1, 1.0/5000)
	a.Cond(e.r2, 1.0/10000)
	up, down, dis := e.g()
	a.Cond(e.po, up)
	a.Cond(e.r3, down)
	a.Cond(e.pd, dis)
}

// levels returns threshold and trigger relative to their switching points.
func (e *Timer555) levels(v func(int) float64) (th, tr float64) {
	g := v(e.n[tGnd])
	c := v(e.n[tCtrl]) - g
	return v(e.n[tThres]) - g - c, v(e.n[tTrig]) - g - c/2
}
func (e *Timer555) Cross(a *Island) float64 {
	th0, tr0 := e.levels(a.V0)
	th1, tr1 := e.levels(a.V)
	tol := 1e-4 * math.Abs(a.V(e.n[tVcc])-a.V(e.n[tGnd]))
	if e.on {
		return crossFrac(th0, th1, 0, tol+1e-6)
	}
	return crossFrac(tr0, tr1, 0, tol+1e-6)
}
func (e *Timer555) Accept(a *Island) {
	up, down, dis := e.g()
	v := func(k int) float64 { return a.V(e.n[k]) }
	e.ia, e.ib = (v(tVcc)-v(tCtrl))/5000, (v(tCtrl)-v(tGnd))/10000
	i1, i2 := up*(v(tVcc)-v(tOut)), down*(v(tOut)-v(tGnd))
	e.io, e.id, e.ic = i2-i1, dis*(v(tDisch)-v(tGnd)), i1
	th, tr := e.levels(a.V)
	tol := 1e-4*math.Abs(v(tVcc)-v(tGnd)) + 2e-6
	on := e.on
	if th > -tol {
		on = false
	}
	if tr < tol { // the trigger wins
		on = true
	}
	if e.n[tReset] >= 0 && v(tReset)-v(tGnd) < 0.7 {
		on = false
	}
	if v(tVcc)-v(tGnd) < 1 {
		on = false
	}
	if on != e.on {
		e.on = on
		a.Jumped()
	}
}
func (e *Timer555) Currents(_ *Island, i []float64) {
	i[tVcc], i[tCtrl], i[tOut], i[tDisch] = e.ia+e.ic, e.ib-e.ia, e.io, e.id
	i[tGnd] = -(i[tVcc] + i[tCtrl] + i[tOut] + i[tDisch])
}
func (e *Timer555) View(now Time) any { return map[string]any{"on": e.on} }

// Relay: a coil pulls a contact over when enough current flows.
type Relay struct {
	pins []Pin
	coil Inductor
	sw   Changeover
	on   bool
	pull float64
}

func NewRelay() *Relay {
	return &Relay{pins: []Pin{{Name: "c1", Class: Analog}, {Name: "c2", Class: Analog}, {Name: "com", Class: Analog}, {Name: "on", Right: true, Class: Analog}, {Name: "off", Right: true, Class: Analog}}}
}
func (e *Relay) Pins() []Pin { return e.pins }
func (e *Relay) Set(v []float64) { // coil ohms, pull-in amps
	e.coil.Set([]float64{0.05, max(v[0], 0.1)})
	e.pull = max(v[1], 1e-6)
	e.sw.Set([]float64{b2f(e.on)})
}
func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
func (e *Relay) Setup(b *Builder, n []int) { e.coil.Setup(b, n[:2]); e.sw.Setup(b, n[2:5]) }
func (e *Relay) Load(a *Island)            { e.coil.Load(a); e.sw.Load(a) }
func (e *Relay) Accept(a *Island) {
	e.coil.Accept(a)
	e.sw.Accept(a)
	i := math.Abs(e.coil.i)
	if on := i > e.pull || e.on && i > e.pull/2; on != e.on {
		e.on = on
		e.sw.Set([]float64{b2f(on)})
		a.Jumped()
	}
}
func (e *Relay) Limit(a *Island) float64 { return e.coil.Limit(a) }
func (e *Relay) Currents(a *Island, i []float64) {
	e.coil.Currents(a, i[:2])
	e.sw.Currents(a, i[2:5])
}
func (e *Relay) View(now Time) any { return map[string]any{"on": e.on} }

// WatchMotor is the Lavet stepping motor of a quartz watch: a coil round
// an iron horseshoe with a tiny magnet between its ends. Each pulse turns
// the magnet by half a turn, if it has the opposite direction to the one
// before; through the gears that is one second on the dial.
type WatchMotor struct {
	Inductor
	last  int     // the direction of the last step
	push  float64 // how long the present pulse has pushed (s)
	secs  float64
	turn  float64 // the magnet's angle in half turns, moving
	start float64
}

func NewWatchMotor() *WatchMotor {
	m := &WatchMotor{Inductor: *NewInductor(), last: -1}
	return m
}
func (e *WatchMotor) Set(v []float64) { // coil ohms, starting time (hours)
	e.Inductor.Set([]float64{max(v[0], 1) * 2e-4, max(v[0], 1)})
	if v[1] != e.start {
		e.start, e.secs = v[1], 0
	}
}

const motorPulse = 3e-3 // a pulse must last this long to turn it

func (e *WatchMotor) Accept(a *Island) {
	e.Inductor.Accept(a)
	dir := 0
	if i := e.i * e.r; i > 0.8 {
		dir = 1
	} else if i < -0.8 {
		dir = -1
	}
	if dir != 0 && dir != e.last {
		if e.push += a.H; e.push >= motorPulse {
			e.last, e.push = dir, 0
			e.secs++
		}
	} else {
		e.push = 0
	}
}
func (e *WatchMotor) Limit(a *Island) float64 { return min(e.Inductor.Limit(a), 2e-3) }
func (e *WatchMotor) View(now Time) any {
	return map[string]any{"secs": math.Mod(e.start*3600+e.secs, 43200), "dir": e.last, "steps": e.secs, "push": min(e.push/motorPulse, 1)}
}
