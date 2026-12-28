package circuit

import "math"

// Multiplier gives X × Y / unit (the AD633, with unit 10 V: +10 V stands
// for 1, so 1 × 1 is 1 again). A little late (its bandwidth), and it can't
// go beyond its limit.
type Multiplier struct {
	pins         []Pin
	n            []int
	k            int
	s            [5]int32
	unit, lim, w float64
	x            slope
	i            float64
}

func NewMultiplier() *Multiplier {
	return &Multiplier{pins: []Pin{{Name: "X", Class: Analog}, {Name: "Y", Class: Analog}, {Name: "out", Right: true, Class: Analog}}}
}
func (e *Multiplier) Pins() []Pin  { return e.pins }
func (e *Multiplier) Curved() bool { return true }
func (e *Multiplier) Set(v []float64) { // unit, limit (V), bandwidth (Hz)
	e.unit, e.lim, e.w = max(v[0], 1e-3), max(v[1], 1e-3), 2*math.Pi*max(v[2], 1)
}
func (e *Multiplier) Setup(b *Builder, n []int) {
	e.n = n
	e.k = b.Unknown() // the product, before the output resistance
	e.s = [5]int32{b.Slot(e.k, e.k), b.Slot(e.k, n[0]), b.Slot(e.k, n[1]), b.Slot(n[2], n[2]), b.Slot(n[2], e.k)}
}
func (e *Multiplier) Load(a *Island) {
	x, y := a.V(e.n[0]), a.V(e.n[1])
	t, tx, ty := x*y/e.unit, y/e.unit, x/e.unit
	if math.Abs(t) > e.lim {
		t, tx, ty = math.Copysign(e.lim, t), 0, 0
	}
	g, c := e.x.next(a)
	g *= e.w
	// p = g·(t(x, y) − p) + c, linearised
	a.Add(e.s[0], 1+g)
	a.Add(e.s[1], -g*tx)
	a.Add(e.s[2], -g*ty)
	a.Inject(e.k, c+g*(t-tx*x-ty*y))
	a.Add(e.s[3], 1.0/opOhms)
	a.Add(e.s[4], -1.0/opOhms)
}
func (e *Multiplier) Accept(a *Island) {
	g, c := e.x.next(a)
	x := a.V(e.k)
	e.x.accept(a, x, (x-c)/g)
	e.i = (a.V(e.n[2]) - x) / opOhms
}
func (e *Multiplier) Limit(a *Island) float64         { return e.x.limit(a, a.V(e.k), 2e-4, 1e-4) }
func (e *Multiplier) Currents(_ *Island, i []float64) { i[2] = e.i }
func (e *Multiplier) Groups() [][]int                 { return [][]int{{0}, {1}, {2}} }
func (e *Multiplier) Refers() []int                   { return []int{2} }

// AnalogSwitch joins a and b while its control voltage says so (a DG212):
// a switch pressed by a circuit instead of a finger.
type AnalogSwitch struct {
	pins   []Pin
	n      []int
	p      Pair
	th, g  float64
	invert bool
	high   bool
	i      float64
}

func NewAnalogSwitch() *AnalogSwitch {
	return &AnalogSwitch{pins: []Pin{{Name: "a", Class: Analog}, {Name: "on", Class: Analog}, {Name: "b", Right: true, Class: Analog}}}
}
func (e *AnalogSwitch) Pins() []Pin { return e.pins }
func (e *AnalogSwitch) Set(v []float64) { // ohms, threshold (V), closed when 1 or 0
	e.g, e.th, e.invert = 1/max(v[0], 0.01), v[1], v[2] >= 0.5
}
func (e *AnalogSwitch) Setup(b *Builder, n []int) { e.n = n; e.p = b.Pair(n[0], n[2]) }
func (e *AnalogSwitch) now() float64 {
	if e.high != e.invert {
		return e.g
	}
	return 1e-12
}
func (e *AnalogSwitch) Load(a *Island) { a.Cond(e.p, e.now()) }
func (e *AnalogSwitch) level() float64 { // (a tenth of a volt between on and off)
	if e.high {
		return e.th - 0.05
	}
	return e.th + 0.05
}
func (e *AnalogSwitch) Cross(a *Island) float64 {
	return crossFrac(a.V0(e.n[1]), a.V(e.n[1]), e.level(), 0.01)
}
func (e *AnalogSwitch) Accept(a *Island) {
	e.i = e.now() * (a.V(e.n[0]) - a.V(e.n[2]))
	if h := a.V(e.n[1]) > e.level(); h != e.high {
		e.high = h
		a.Jumped()
	}
}
func (e *AnalogSwitch) Currents(_ *Island, i []float64) { i[0], i[2] = e.i, -e.i }
func (e *AnalogSwitch) Groups() [][]int                 { return [][]int{{0, 2}, {1}} }
func (e *AnalogSwitch) Refers() []int                   { return nil }
func (e *AnalogSwitch) View(Time) any                   { return map[string]any{"on": e.high != e.invert} }
