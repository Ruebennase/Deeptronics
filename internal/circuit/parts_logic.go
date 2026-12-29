package circuit

import (
	"hash/fnv"
	"math/bits"
)

// chip is the common shape of digital parts: pins, a delay from input to
// output, and the clock level seen last.
type chip struct {
	pins  []Pin
	delay Time
	slop  float64
	clk   bool
}

// Two parts are never quite equally fast; that is what decides which way
// a latch made of two gates falls when it is switched on. The difference
// comes from the part's name in the circuit, so that the same circuit
// starts the same way every time.
func newChip(pins ...Pin) chip { return chip{pins: pins, slop: 1} }

func (c *chip) named(id string) {
	h := fnv.New32a()
	h.Write([]byte(id))
	c.slop = 0.97 + 0.06*float64(h.Sum32()*2654435761>>8%1000)/1000
}
func (c *chip) Pins() []Pin { return c.pins }
func (c *chip) Set(v []float64) {
	if len(v) > 0 {
		c.delay = max(1, FromSeconds(v[0]*c.slop))
	}
}

// edge reports a rising edge on the clock pin.
func (c *chip) edge(l *Logic, pin int) bool {
	now := l.Bit(pin)
	up := now && !c.clk && !l.Start()
	c.clk = now
	return up
}

// yes reads an input that counts as 1 when nothing is wired to it.
func yes(l *Logic, pin int) bool { return l.Bit(pin) || l.Open(pin) }

func din(name string, bits int) Pin  { return Pin{Name: name, Class: In, Bits: bits} }
func dout(name string, bits int) Pin { return Pin{Name: name, Class: Out, Bits: bits, Right: true} }

func mask(n int) uint32 {
	if n >= 32 {
		return ^uint32(0)
	}
	return 1<<n - 1
}
func b2u(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

var letters = []string{"a", "b", "c", "d", "e", "f", "g", "h"}

// LogicGate is AND, OR, XOR or their opposites, for n inputs of some bits.
type LogicGate struct {
	chip
	op  string
	n   int
	inv bool
}

// NewGate makes a gate; op is and, nand, or, nor, xor, xnor, not, buf.
func NewGate(op string, inputs, bits int) *LogicGate {
	g := &LogicGate{op: op}
	switch op {
	case "nand", "nor", "xnor", "not":
		g.inv = true
	}
	if op == "not" || op == "buf" {
		inputs = 1
	}
	g.n = min(max(inputs, 1), len(letters))
	var ps []Pin
	for i := 0; i < g.n; i++ {
		ps = append(ps, din(letters[i], bits))
	}
	g.chip = newChip(append(ps, dout("y", bits))...)
	return g
}
func (g *LogicGate) Eval(l *Logic) {
	v := l.In(0)
	for i := 1; i < g.n; i++ {
		x := l.In(i)
		switch g.op {
		case "and", "nand":
			v &= x
		case "or", "nor":
			v |= x
		default:
			v ^= x
		}
	}
	if g.inv {
		v = ^v
	}
	l.Out(g.n, v, g.delay)
}

// TriState lets its input through while enabled, else lets go of the wire.
type TriState struct{ chip }

func NewTriState(bits int) *TriState {
	return &TriState{newChip(din("a", bits), din("en", 1), dout("y", bits))}
}
func (g *TriState) Eval(l *Logic) {
	oe := uint32(0)
	if l.Bit(1) {
		oe = ^uint32(0)
	}
	l.OutZ(2, l.In(0), oe, g.delay)
}

// ClockGen is a perfect square-wave clock.
type ClockGen struct {
	chip
	f, duty float64
	run     bool
	next    Time
	on      bool
	turns   uint64
	part    [2]Time // how long it stays 0, and 1
}

func NewClockGen() *ClockGen { return &ClockGen{chip: newChip(dout("clk", 1))} }
func (c *ClockGen) Set(v []float64) { // hertz, duty, run
	c.delay = 1
	if v[0] != c.f || v[1] != c.duty {
		c.next = 0
	}
	c.f, c.duty, c.run = v[0], min(max(v[1], 0.01), 0.99), v[2] >= 0.5
	if c.f > 0 {
		c.part = [2]Time{max(FromSeconds((1-c.duty)/c.f), 2), max(FromSeconds(c.duty/c.f), 2)}
	}
}
func (c *ClockGen) Eval(l *Logic) {
	if !c.run || c.f <= 0 {
		c.next = 0
		return
	}
	part := func() Time { return c.part[b2u(c.on)] }
	now := l.Now()
	if c.next == 0 {
		c.next = now + part()
	}
	for c.next <= now {
		c.on = !c.on
		c.next += part()
	}
	l.Out(0, b2u(c.on), 1)
	l.Wake(c.next)
}

// LogicIn puts a number on its output: a switch, a push button, a
// constant.
type LogicIn struct {
	chip
	v uint32
}

func NewLogicIn(bits int) *LogicIn { return &LogicIn{chip: newChip(dout("y", bits))} }
func (e *LogicIn) Set(v []float64) { e.v = uint32(max(v[0], 0) + 0.5) }
func (e *LogicIn) Eval(l *Logic)   { l.Out(0, e.v, 1) }

// PullUp holds a wire at 1 (or 0) unless something else drives it.
type PullUp struct {
	chip
	up bool
}

func NewPullUp(up bool, bits int) *PullUp {
	return &PullUp{chip: newChip(Pin{Name: "y", Class: Weak, Bits: bits}), up: up}
}
func (e *PullUp) Set([]float64) {}
func (e *PullUp) Eval(l *Logic) {
	v := uint32(0)
	if e.up {
		v = ^v
	}
	l.Out(0, v, 1)
}

// Display shows the number on its input.
type Display struct {
	chip
	v    uint32
	open bool
	bits int
}

func NewDisplay(bits int) *Display { return &Display{chip: newChip(din("a", bits)), bits: bits} }
func (e *Display) Set([]float64)   {}
func (e *Display) Eval(l *Logic)   { e.v = l.In(0); e.open = l.Open(0) }
func (e *Display) View(Time) any   { return map[string]any{"v": e.v, "bits": e.bits, "open": e.open} }

// Seven is a seven-segment digit: one input per bar.
type Seven struct {
	chip
	v uint32
}

func NewSeven() *Seven {
	var ps []Pin
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		ps = append(ps, din(n, 1))
	}
	return &Seven{chip: newChip(ps...)}
}
func (e *Seven) Set([]float64) {}
func (e *Seven) Eval(l *Logic) {
	e.v = 0
	for i := range e.pins {
		e.v |= b2u(l.Bit(i)) << i
	}
}
func (e *Seven) View(Time) any { return map[string]any{"v": e.v} }

// segs: which bars (bit 0 = a … bit 6 = g) show each hexadecimal digit.
// Segments: the bars of digit k (bit 0 = a … bit 6 = g).
func Segments(k int) uint32 { return segs[k&15] }

var segs = [16]uint32{0x3f, 0x06, 0x5b, 0x4f, 0x66, 0x6d, 0x7d, 0x07, 0x7f, 0x6f, 0x77, 0x7c, 0x39, 0x5e, 0x79, 0x71}

// SevenDecoder turns a 4-bit number into the bars of a digit (like the
// 7447/7448 chips, but also A to F).
type SevenDecoder struct{ chip }

func NewSevenDecoder() *SevenDecoder {
	ps := []Pin{din("n", 4)}
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		ps = append(ps, dout(n, 1))
	}
	return &SevenDecoder{newChip(ps...)}
}
func (e *SevenDecoder) Eval(l *Logic) {
	v := segs[l.In(0)&15]
	for i := 0; i < 7; i++ {
		l.Out(1+i, v>>i&1, e.delay)
	}
}

// ---------------------------------------------------------- flip-flops

// Flip is a one-bit memory. kind: "sr" and "d" latch, "dff", "tff", "jk".
type Flip struct {
	chip
	kind string
	q    bool
}

func NewFlip(kind string) *Flip {
	f := &Flip{kind: kind}
	var ps []Pin
	switch kind {
	case "sr":
		ps = []Pin{din("s", 1), din("r", 1)}
	case "dlatch":
		ps = []Pin{din("d", 1), din("en", 1)}
	case "dff":
		ps = []Pin{din("d", 1), din("clk", 1), din("set", 1), din("clr", 1)}
	case "tff":
		ps = []Pin{din("t", 1), din("clk", 1), din("set", 1), din("clr", 1)}
	case "jk":
		ps = []Pin{din("j", 1), din("k", 1), din("clk", 1), din("clr", 1)}
	}
	f.chip = newChip(append(ps, dout("q", 1), dout("nq", 1))...)
	return f
}
func (f *Flip) Eval(l *Logic) {
	switch f.kind {
	case "sr":
		if l.Bit(0) {
			f.q = true
		}
		if l.Bit(1) {
			f.q = false
		}
	case "dlatch":
		if l.Bit(1) {
			f.q = l.Bit(0)
		}
	case "dff":
		if f.edge(l, 1) {
			f.q = l.Bit(0)
		}
		f.force(l)
	case "tff":
		if f.edge(l, 1) && yes(l, 0) {
			f.q = !f.q
		}
		f.force(l)
	case "jk":
		if f.edge(l, 2) {
			switch j, k := l.Bit(0), l.Bit(1); {
			case j && k:
				f.q = !f.q
			case j:
				f.q = true
			case k:
				f.q = false
			}
		}
		if l.Bit(3) {
			f.q = false
		}
	}
	n := len(f.pins)
	l.Out(n-2, b2u(f.q), f.delay)
	l.Out(n-1, b2u(!f.q), f.delay)
}
func (f *Flip) force(l *Logic) {
	if l.Bit(2) {
		f.q = true
	}
	if l.Bit(3) {
		f.q = false
	}
}

// Register keeps a number: on the clock's rising edge it takes d if load.
type Register struct {
	chip
	bits int
	v    uint32
}

func NewRegister(bits int) *Register {
	return &Register{bits: bits, chip: newChip(din("d", bits), din("clk", 1), din("load", 1), din("clr", 1), din("oe", 1), dout("q", bits))}
}
func (r *Register) Eval(l *Logic) {
	if r.edge(l, 1) && yes(l, 2) {
		r.v = l.In(0)
	}
	if l.Bit(3) {
		r.v = 0
	}
	oe := uint32(0)
	if yes(l, 4) {
		oe = ^oe
	}
	l.OutZ(5, r.v, oe, r.delay)
}
func (r *Register) View(Time) any { return map[string]any{"v": r.v, "bits": r.bits} }

// Counter counts the clock's rising edges, up or down, to its bits' limit
// or modulo a number.
type Counter struct {
	chip
	bits int
	mod  uint32
	v    uint32
}

func NewCounter(bits int) *Counter {
	return &Counter{bits: bits, chip: newChip(din("clk", 1), din("en", 1), din("clr", 1), din("down", 1), din("load", 1), din("d", bits), dout("q", bits), dout("carry", 1))}
}
func (c *Counter) Set(v []float64) {
	c.chip.Set(v)
	c.mod = uint32(min(max(v[1], 0), 4294967295.0) + 0.5)
}
func (c *Counter) Eval(l *Logic) {
	top := mask(c.bits)
	if c.mod > 0 {
		top = min(top, c.mod-1)
	}
	en, down := yes(l, 1), l.Bit(3)
	if c.edge(l, 0) {
		switch {
		case l.Bit(4):
			c.v = l.In(5)
		case !en:
		case down && c.v == 0:
			c.v = top
		case down:
			c.v--
		case c.v >= top:
			c.v = 0
		default:
			c.v++
		}
	}
	if l.Bit(2) {
		c.v = 0
	}
	l.Out(6, c.v, c.delay)
	// carry: the next edge will wrap round (feeds the next stage's en)
	l.Out(7, b2u(en && (down && c.v == 0 || !down && c.v >= top)), c.delay)
}
func (c *Counter) View(Time) any { return map[string]any{"v": c.v, "bits": c.bits} }

// ShiftRegister moves its bits up by one on each clock edge, taking a new
// lowest bit; load takes all at once.
type ShiftRegister struct {
	chip
	bits int
	v    uint32
}

func NewShiftRegister(bits int) *ShiftRegister {
	return &ShiftRegister{bits: bits, chip: newChip(din("ser", 1), din("clk", 1), din("en", 1), din("clr", 1), din("load", 1), din("d", bits), dout("q", bits), dout("out", 1))}
}
func (r *ShiftRegister) Eval(l *Logic) {
	if r.edge(l, 1) {
		if l.Bit(4) {
			r.v = l.In(5)
		} else if yes(l, 2) {
			r.v = (r.v<<1 | b2u(l.Bit(0))) & mask(r.bits)
		}
	}
	if l.Bit(3) {
		r.v = 0
	}
	l.Out(6, r.v, r.delay)
	l.Out(7, r.v>>(r.bits-1), r.delay)
}
func (r *ShiftRegister) View(Time) any { return map[string]any{"v": r.v, "bits": r.bits} }

// --------------------------------------------------------- choosing

// Mux passes the input chosen by sel.
type Mux struct {
	chip
	n int
}

func NewMux(inputs, width int) *Mux {
	n := 1 << bits.Len(uint(max(inputs, 2)-1))
	m := &Mux{n: n}
	var ps []Pin
	for i := 0; i < n; i++ {
		ps = append(ps, din(itoa(i), width))
	}
	ps = append(ps, din("sel", bits.Len(uint(n-1))), dout("y", width))
	m.chip = newChip(ps...)
	return m
}
func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return itoa(i/10) + string(rune('0'+i%10))
}
func (m *Mux) Eval(l *Logic) { l.Out(m.n+1, l.In(int(l.In(m.n))), m.delay) }

// Decoder sets the one output whose number is at its input.
type Decoder struct {
	chip
	n int
}

func NewDecoder(width int) *Decoder {
	d := &Decoder{n: 1 << width}
	ps := []Pin{din("a", width), din("en", 1)}
	for i := 0; i < d.n; i++ {
		ps = append(ps, dout("y"+itoa(i), 1))
	}
	d.chip = newChip(ps...)
	return d
}
func (d *Decoder) Eval(l *Logic) {
	on, en := int(l.In(0)), yes(l, 1)
	for i := 0; i < d.n; i++ {
		l.Out(2+i, b2u(en && i == on), d.delay)
	}
}

// ------------------------------------------------------- arithmetic

// Adder adds two numbers and a carry.
type Adder struct {
	chip
	bits int
}

func NewAdder(bits int) *Adder {
	return &Adder{bits: bits, chip: newChip(din("a", bits), din("b", bits), din("cin", 1), dout("sum", bits), dout("carry", 1))}
}
func (a *Adder) Eval(l *Logic) {
	s := uint64(l.In(0)) + uint64(l.In(1)) + uint64(b2u(l.Bit(2)))
	l.Out(3, uint32(s), a.delay)
	l.Out(4, uint32(s>>a.bits), a.delay)
}

// Compare says which of two numbers is larger.
type Compare struct{ chip }

func NewCompare(bits int) *Compare {
	return &Compare{newChip(din("a", bits), din("b", bits), dout("less", 1), dout("equal", 1), dout("more", 1))}
}
func (c *Compare) Eval(l *Logic) {
	a, b := l.In(0), l.In(1)
	l.Out(2, b2u(a < b), c.delay)
	l.Out(3, b2u(a == b), c.delay)
	l.Out(4, b2u(a > b), c.delay)
}

// ALUOps names the ALU's operations by their number.
var ALUOps = []string{"a + b", "a − b", "a AND b", "a OR b", "a XOR b", "a << 1", "a >> 1", "b"}

// ALU computes: the heart of a processor. The carry of a subtraction is 1
// when nothing had to be borrowed (as in the 6502).
type ALU struct {
	chip
	bits int
	op   uint32
}

func NewALU(bits int) *ALU {
	return &ALU{bits: bits, chip: newChip(din("a", bits), din("b", bits), din("op", 3), din("cin", 1), dout("y", bits), dout("carry", 1), dout("zero", 1), dout("neg", 1), dout("over", 1))}
}
func (u *ALU) Eval(l *Logic) {
	a, b, ci := uint64(l.In(0)), uint64(l.In(1)), uint64(b2u(l.Bit(3)))
	m := uint64(mask(u.bits))
	top := uint(u.bits - 1)
	var y uint64
	var v bool
	u.op = l.In(2)
	switch u.op {
	case 0:
		y = a + b + ci
		v = (a^y)&(b^y)>>top&1 != 0
	case 1:
		nb := ^b & m
		y = a + nb + ci
		v = (a^y)&(nb^y)>>top&1 != 0
	case 2:
		y = a & b
	case 3:
		y = a | b
	case 4:
		y = a ^ b
	case 5:
		y = a<<1 | ci
	case 6:
		y = (a>>1|ci<<top)&m | (a&1)<<u.bits
	case 7:
		y = b
	}
	l.Out(4, uint32(y&m), u.delay)
	l.Out(5, uint32(y>>u.bits&1), u.delay)
	l.Out(6, b2u(y&m == 0), u.delay)
	l.Out(7, uint32(y>>top&1), u.delay)
	l.Out(8, b2u(v), u.delay)
}
func (u *ALU) View(Time) any { return map[string]any{"text": ALUOps[u.op&7]} }

// ------------------------------------------------------------- wiring

// Splitter joins a bus to its single wires (each a group of some bits).
// It is only wiring: signals pass both ways.
type Splitter struct {
	pins  []Pin
	links [][2]PinBit
}

// NewSplitter: a bus of width bits, taken apart into groups of each bits.
// joiner puts the bus on the right.
func NewSplitter(width, each int, joiner bool) *Splitter {
	each = min(max(each, 1), width)
	s := &Splitter{pins: []Pin{{Name: "bus", Class: Link, Bits: width, Right: joiner}}}
	for at := 0; at < width; at += each {
		n := min(each, width-at)
		name := itoa(at)
		if n > 1 {
			name = itoa(at+n-1) + ".." + itoa(at)
		}
		s.pins = append(s.pins, Pin{Name: name, Class: Link, Bits: n, Right: !joiner})
		for i := 0; i < n; i++ {
			s.links = append(s.links, [2]PinBit{{0, at + i}, {len(s.pins) - 1, i}})
		}
	}
	return s
}
func (s *Splitter) Pins() []Pin        { return s.pins }
func (s *Splitter) Set([]float64)      {}
func (s *Splitter) Links() [][2]PinBit { return s.links }

// Junction joins everything wired to either side.
type Junction struct{ Splitter }

func NewJunction(bits int) *Junction {
	j := &Junction{Splitter{pins: []Pin{{Name: "a", Class: Link, Bits: bits}, {Name: "b", Class: Link, Bits: bits, Right: true}}}}
	for i := 0; i < max(bits, 1); i++ {
		j.links = append(j.links, [2]PinBit{{0, i}, {1, i}})
	}
	return j
}

// Label joins all wires with the same label, without drawing the wire.
type Label struct {
	Junction
	name string
}

func NewLabel(name string, bits int) *Label { return &Label{*NewJunction(bits), name} }
func (e *Label) NetName() string            { return e.name }

// GroundPart is the 0 V reference.
type GroundPart struct{ Splitter }

func NewGround() *GroundPart {
	return &GroundPart{Splitter{pins: []Pin{{Name: "0V", Class: Link}}}}
}
func (*GroundPart) Ground() {}
