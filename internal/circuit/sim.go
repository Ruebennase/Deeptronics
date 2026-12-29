package circuit

import (
	"encoding/binary"
	"errors"
	"sync"
	"time"
)

// Sim runs a circuit. Its methods lock; parts are only called with the
// lock held.
type Sim struct {
	mu    sync.Mutex
	parts []*part
	byID  map[string]*part
	nets  []net
	isl   []*Island
	log   Logic
	now   Time
	vdd   float64 // the supply of all digital parts
	// maxStep: the longest analog step (s), so that things that move are
	// drawn smoothly however slowly they do.
	maxStep float64
	gen     int     // counts Loads
	id      uint64  // of the netlist running
	audioDt float64 // simulated ps per sound sample
	events  uint64  // digital events so far (statistics)
	steps   uint64  // analog steps
}

// part is a part at work.
type part struct {
	id     string
	num    int32 // its place in Sim.parts
	el     Element
	pins   []Pin
	nets   [][]int32
	values []Value
	in     []*uint32 // the number on each pin that is read, kept up to date
	set    []float64
	solver Solver
	gate   Gate
	isl    *Island
	node   []int // the unknown of each pin (analog pins; -1 none)
	// Digital outputs: what each pin drives now, and what it will.
	out     []outPin
	dirty   bool
	listens bool // to its lazy pins
	first   bool // Eval not called yet since the netlist was made
	amps    []float64
	wake    Time
	wakeTok uint32
}

// outPin is a digital output pin.
type outPin struct {
	val, oe   uint32 // on the net now
	nval, noe uint32 // on their way
	tok       uint32 // the pending event's number; an older one is void
	pending   bool
	bits      []drvBit
	mask      uint32 // the bits it has
	bus       *bus   // set if its nets can be worked out together
}

// drvBit is one bit of an output on its net.
type drvBit struct {
	net  int32
	val  bool
	on   bool
	weak bool
	drv  *driver // on an analog net
}

type net struct {
	analog bool
	ground bool
	isl    *Island
	node   int32
	high   bool // the digital value
	float  bool // nothing drives it
	fight  bool // two outputs disagree
	drv    []*drvBit
	fan    []*part // the digital parts that read it
	lazy   []*part // those that want to know only sometimes (Pin.Lazy)
	words  []wordBit
	probes []sampleRef
}

// wordBit is a net's place in the number of a bus. A bus is read far more
// often than one of its wires changes, so its number is kept, once for all
// the parts on the same wires.
type wordBit struct {
	w   *uint32
	bit uint32
}

// setHigh gives a net its digital level.
func (nt *net) setHigh(high bool) {
	nt.high = high
	for _, w := range nt.words {
		if high {
			*w.w |= w.bit
		} else {
			*w.w &^= w.bit
		}
	}
}

// NewSim returns an empty simulation.
func NewSim() *Sim {
	s := &Sim{vdd: 5, maxStep: 1e-3}
	s.log.s = s
	return s
}

// Load replaces the circuit. Parts that were there before (the same
// Element) keep their state: a charged capacitor stays charged, and a
// digital output keeps its level, while you rewire around it.
func (s *Sim) Load(nl Netlist) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gen++
	s.id = nl.ID
	old := s.byID
	oldV := map[Element][]float64{}
	for _, p := range s.parts {
		if p.solver == nil || p.isl == nil {
			continue
		}
		v := make([]float64, len(p.node))
		for i, n := range p.node {
			if n >= 0 {
				v[i] = p.isl.x0[n]
			}
		}
		oldV[p.el] = v
	}
	s.parts = nil
	s.byID = map[string]*part{}
	s.isl = nil
	s.nets = make([]net, nl.Nets)
	s.log.heap = s.log.heap[:0]
	s.log.dirty = s.log.dirty[:0]
	for _, g := range nl.Ground {
		s.nets[g].ground = true
		s.nets[g].analog = true
	}
	for i := range nl.Parts {
		np := &nl.Parts[i]
		p := &part{id: np.ID, el: np.El, pins: np.El.Pins(), nets: np.Nets, values: np.Values, first: true, wake: never, num: int32(i)}
		if x, ok := p.el.(interface{ named(id string) }); ok {
			x.named(p.id)
		}
		p.set = make([]float64, len(p.values))
		for k, v := range p.values {
			p.set[k] = float64(v.Load())
		}
		p.el.Set(p.set)
		p.solver, _ = p.el.(Solver)
		p.gate, _ = p.el.(Gate)
		p.out = make([]outPin, len(p.pins))
		p.amps = make([]float64, len(p.pins))
		if o := old[np.ID]; o != nil && o.el == p.el && len(o.out) == len(p.out) {
			for k := range p.out {
				p.out[k].val, p.out[k].oe = o.out[k].val, o.out[k].oe
			}
		}
		for k, pin := range p.pins {
			if pin.Class == Analog {
				s.nets[p.nets[k][0]].analog = true
			}
		}
		s.parts = append(s.parts, p)
		s.byID[p.id] = p
	}
	s.buildIslands()
	s.buildLogic()
	// Every net starts at the voltage it had: the solver converges faster,
	// and the picture doesn't blink.
	for _, p := range s.parts {
		v := oldV[p.el]
		if p.isl == nil || len(v) != len(p.node) {
			continue
		}
		for i, n := range p.node {
			if n > 0 && v[i] != 0 && p.isl.x0[n] == 0 {
				p.isl.x0[n], p.isl.x[n] = v[i], v[i]
			}
		}
	}
}

// Settle works out the voltages after a change while time stands still
// (it moves on by a picosecond).
func (s *Sim) Settle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readValues()
	need := len(s.log.dirty) > 0
	for _, is := range s.isl {
		need = need || is.since == 0
	}
	if need {
		s.advance(s.now+1, time.Now().Add(50*time.Millisecond))
	}
}

func (s *Sim) buildIslands() {
	// Union the analog nets that share a part.
	parent := make([]int32, len(s.nets))
	for i := range parent {
		parent[i] = int32(i)
	}
	var find func(int32) int32
	find = func(i int32) int32 {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	analogNets := func(p *part) []int32 {
		var out []int32
		for k, pin := range p.pins {
			if pin.Class == Analog && !s.nets[p.nets[k][0]].ground {
				out = append(out, p.nets[k][0])
			}
		}
		return out
	}
	for _, p := range s.parts {
		if p.solver == nil {
			continue
		}
		ns := analogNets(p)
		for i := 1; i < len(ns); i++ {
			parent[find(ns[i])] = find(ns[0])
		}
	}
	at := map[int32]*Island{}
	island := func(n int32) *Island {
		r := find(n)
		is := at[r]
		if is == nil {
			is = &Island{sim: s, t0: s.now, pos: []slotPos{{}}, H1: 1e-9}
			at[r] = is
			s.isl = append(s.isl, is)
		}
		return is
	}
	for i := range s.nets {
		nt := &s.nets[i]
		if !nt.analog || nt.ground {
			continue
		}
		is := island(int32(i))
		is.nets = append(is.nets, int32(i))
		nt.isl, nt.node = is, int32(len(is.nets))
	}
	for _, is := range s.isl {
		is.n = len(is.nets)
	}
	for _, p := range s.parts {
		if p.solver == nil {
			continue
		}
		ns := analogNets(p)
		if len(ns) == 0 { // every pin on ground: nothing to solve
			p.solver = nil
			continue
		}
		p.isl = s.nets[ns[0]].isl
		p.isl.parts = append(p.isl.parts, p)
	}
	ties := s.floating()
	for _, is := range s.isl {
		b := &Builder{is: is}
		for _, n := range ties {
			if s.nets[n].isl == is {
				is.ties = append(is.ties, b.Slot(int(s.nets[n].node), int(s.nets[n].node)))
			}
		}
		for _, p := range is.parts {
			p.node = make([]int, len(p.pins))
			for k, pin := range p.pins {
				p.node[k] = -1
				if pin.Class == Analog {
					p.node[k] = int(s.nets[p.nets[k][0]].node) // (0 on ground)
				}
			}
			p.solver.Setup(b, p.node)
			if d, ok := p.el.(Dynamic); ok {
				is.dyns = append(is.dyns, d)
				is.dynamic = true
			}
			if d, ok := p.el.(Switcher); ok {
				is.sws = append(is.sws, d)
			}
			if d, ok := p.el.(Jumper); ok {
				is.jmps = append(is.jmps, d)
				is.dynamic = true
			}
			if c, ok := p.el.(interface{ Curved() bool }); ok && c.Curved() {
				is.curvy = true
			}
		}
		between := is.pairUp()
		for i := range is.nets {
			if between[i+1] {
				continue // (the tiny leak every other net has would drain a crystal)
			}
			is.diag = append(is.diag, b.Slot(i+1, i+1))
		}
	}
}

// pairUp finds each coil and capacitor in a row (see inTune), and says
// which nets are between two.
func (a *Island) pairUp() map[int]bool {
	between := map[int]bool{}
	at := make([][]Element, a.n+1) // what is at each net
	for _, p := range a.parts {
		switch e := p.el.(type) {
		case *Inductor:
			e.mate = nil
		case *Capacitor:
			e.mate = nil
		}
		if _, ok := p.el.(Sampler); ok {
			continue // (a meter only looks)
		}
		for _, n := range p.node {
			if n > 0 && n <= a.n {
				at[n] = append(at[n], p.el)
			}
		}
	}
	for n, x := range at {
		if len(x) != 2 {
			continue
		}
		for _, o := range [2][2]Element{{x[0], x[1]}, {x[1], x[0]}} {
			l, ok1 := o[0].(*Inductor)
			c, ok2 := o[1].(*Capacitor)
			if ok1 && ok2 && l.mate == nil && c.mate == nil {
				l.mate, c.mate = c, l
				between[n] = true
			}
		}
	}
	return between
}

func (s *Sim) buildLogic() {
	words := map[string]*uint32{}
	var key []byte
	for _, p := range s.parts {
		p.in = make([]*uint32, len(p.pins))
		for k, pin := range p.pins {
			if pin.Class == In || pin.Class == Bidir {
				key = key[:0]
				for _, n := range p.nets[k] {
					key = binary.LittleEndian.AppendUint32(key, uint32(n))
				}
				w := words[string(key)]
				if w == nil {
					w = new(uint32)
					words[string(key)] = w
					for b, n := range p.nets[k] {
						s.nets[n].words = append(s.nets[n].words, wordBit{w, 1 << b})
					}
				}
				p.in[k] = w
			}
			switch pin.Class {
			case Out, Weak, Bidir:
				o := &p.out[k]
				o.bits = make([]drvBit, len(p.nets[k]))
				o.mask = ^uint32(0) >> (32 - len(p.nets[k]))
				for b, n := range p.nets[k] {
					d := &o.bits[b]
					*d = drvBit{net: n, val: o.val>>b&1 != 0, on: o.oe>>b&1 != 0, weak: pin.Class == Weak}
					nt := &s.nets[n]
					nt.drv = append(nt.drv, d)
					if nt.analog && !nt.ground {
						is := nt.isl
						bd := &Builder{is: is}
						d.drv = &driver{node: int(nt.node), slot: bd.Slot(int(nt.node), int(nt.node)), bit: d}
						is.drv = append(is.drv, d.drv)
						s.setDriver(d)
					}
				}
			}
			if (pin.Class == In || pin.Class == Bidir) && p.gate != nil {
				for _, n := range p.nets[k] {
					nt := &s.nets[n]
					fan := &nt.fan
					if pin.Lazy && !nt.analog {
						fan = &nt.lazy
					}
					if len(*fan) == 0 || (*fan)[len(*fan)-1] != p {
						*fan = append(*fan, p)
					}
				}
			}
		}
		if smp, ok := p.el.(Sampler); ok {
			for k, pin := range p.pins {
				if pin.Class == Probe {
					n := p.nets[k][0]
					nt := &s.nets[n]
					r := sampleRef{smp, k, nt.node}
					if nt.analog && !nt.ground {
						nt.isl.samples = append(nt.isl.samples, r)
					} else {
						nt.probes = append(nt.probes, r)
					}
				}
			}
		}
	}
	for i := range s.nets {
		nt := &s.nets[i]
		if nt.analog {
			if !nt.ground && len(nt.fan) > 0 {
				nt.isl.dins = append(nt.isl.dins, &dinput{node: int(nt.node), net: int32(i)})
			}
			continue
		}
		s.resolve(int32(i), false)
	}
	s.buildBuses()
	for _, is := range s.isl {
		is.finish()
	}
	for i := range s.nets {
		for _, r := range s.nets[i].probes {
			r.s.Sample(r.pin, s.now, s.netVolts(int32(i)), true)
		}
	}
	for _, p := range s.parts {
		if p.gate != nil {
			s.log.mark(p)
		}
	}
}

// buildBuses finds the outputs whose nets go together.
func (s *Sim) buildBuses() {
	type at struct {
		o *outPin
		b int
	}
	drivers := make([][]at, len(s.nets))
	for _, p := range s.parts {
		for k := range p.out {
			for b, d := range p.out[k].bits {
				drivers[d.net] = append(drivers[d.net], at{&p.out[k], b})
			}
		}
	}
	for _, p := range s.parts {
	next:
		for k := range p.out {
			o := &p.out[k]
			if len(o.bits) < 2 || o.bus != nil {
				continue
			}
			first := drivers[o.bits[0].net]
			b := &bus{}
			for i, d := range o.bits {
				nt, ds := &s.nets[d.net], drivers[d.net]
				if nt.analog || len(nt.probes) > 0 || len(ds) != len(first) {
					continue next
				}
				for j, x := range ds {
					if x.b != i || x.o != first[j].o || len(x.o.bits) != len(o.bits) || x.o.bits[i].weak {
						continue next
					}
				}
				b.nets = append(b.nets, nt)
				if nt.high {
					b.high |= 1 << i
				}
				if !nt.float {
					b.driven |= 1 << i
				}
				if nt.fight {
					b.fight |= 1 << i
				}
			}
			for _, x := range first {
				b.outs = append(b.outs, x.o)
				x.o.bus = b
			}
		}
	}
}

func (a *Island) finish() {
	a.a = make([]float64, len(a.pos))
	a.b = make([]float64, a.n+1)
	a.x = make([]float64, a.n+1)
	a.x0 = make([]float64, a.n+1)
	a.xn = make([]float64, a.n+1)
	a.restart()
	a.next = a.t0 + 1
}

// setDriver turns a digital output into its voltage and resistance.
func (s *Sim) setDriver(d *drvBit) {
	if d.drv == nil {
		return
	}
	d.drv.v = 0
	if d.val {
		d.drv.v = s.vdd
	}
	switch {
	case !d.on:
		d.drv.g = 0
	case d.weak:
		d.drv.g = 1.0 / 10e3
	default:
		d.drv.g = 1.0 / 25
	}
}

// ------------------------------------------------------------- running

// Now returns the simulated time.
func (s *Sim) Now() Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now
}

// SetVdd sets the digital parts' supply voltage.
func (s *Sim) SetVdd(v float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v == s.vdd || v <= 0 {
		return
	}
	s.vdd = v
	for _, is := range s.isl {
		for _, d := range is.drv {
			s.setDriver(d.bit)
		}
		is.poke(s.now)
	}
}

// Vdd returns the digital supply voltage.
func (s *Sim) Vdd() float64 { s.mu.Lock(); defer s.mu.Unlock(); return s.vdd }

// Run advances the circuit by d of simulated time, but works no longer
// than limit; it returns how far it got.
func (s *Sim) Run(d Time, limit time.Duration) Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readValues()
	start := s.now
	end := start + d
	s.maxStep = max(min(d.Seconds(), 20e-3), 1e-10)
	s.advance(end, time.Now().Add(limit))
	for _, p := range s.parts {
		if f, ok := p.el.(Flusher); ok {
			f.Flush(s.now)
		}
	}
	return s.now - start
}

// Step advances to the next thing that happens (one digital event, one
// analog step) and returns how far that was.
func (s *Sim) Step() Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readValues()
	start := s.now
	for i := 0; i < 100000 && s.now == start; i++ {
		t, _ := s.nextTime()
		if t == never {
			break
		}
		s.advance(t, time.Now().Add(time.Second))
	}
	return s.now - start
}

// readValues hands parts the values that were changed since.
func (s *Sim) readValues() {
	for _, p := range s.parts {
		changed := false
		for k, v := range p.values {
			if x := float64(v.Load()); x != p.set[k] {
				p.set[k] = x
				changed = true
			}
		}
		if !changed {
			continue
		}
		p.el.Set(p.set)
		if p.isl != nil && p.solver != nil {
			p.isl.poke(max(s.now, p.isl.t0))
		}
		if p.gate != nil {
			s.log.mark(p)
		}
	}
}

// nextTime finds what comes first: an island's step (its index) or a
// digital event (-1).
func (s *Sim) nextTime() (Time, *Island) {
	if len(s.log.dirty) > 0 {
		return s.now, nil
	}
	t := never
	if len(s.log.heap) > 0 {
		t = s.log.heap[0].t
	}
	var is *Island
	for _, a := range s.isl {
		if a.next <= t && a.next != never {
			t, is = a.next, a
		}
	}
	return t, is
}

func (s *Sim) advance(end Time, stop time.Time) {
	for n := 0; ; n++ {
		if n&63 == 63 && time.Now().After(stop) {
			return
		}
		t, is := s.nextTime()
		if t > end {
			s.now = max(s.now, end)
			return
		}
		if is != nil {
			is.step() // (may end earlier than planned)
			s.steps++
			s.now = max(s.now, min(is.t0, t))
			continue
		}
		if len(s.log.dirty) == 0 {
			// Outputs about to change on analog nets: those are solved up
			// to that moment first, with the old levels.
			if s.catchUp(t) {
				continue
			}
			s.now = max(s.now, t)
			s.log.apply(t)
		}
		s.log.evalDirty()
	}
}

// catchUp plans islands that digital events at t will change to be
// solved exactly up to t first; true if any wasn't.
func (s *Sim) catchUp(t Time) bool {
	behind := false
	for _, is := range s.isl {
		if len(is.drv) > 0 && is.dynamic && is.t0 < t && s.log.touches(is, t) {
			is.next = t
			behind = true
		}
	}
	return behind
}

func (s *Sim) netVolts(n int32) float64 {
	nt := &s.nets[n]
	if nt.ground {
		return 0
	}
	if nt.analog {
		return nt.isl.x0[nt.node]
	}
	if nt.high {
		return s.vdd
	}
	return 0
}

// Stats tells how hard the simulation worked.
type Stats struct {
	Now     float64 `json:"now"`
	Parts   int     `json:"parts"`
	Nets    int     `json:"nets"`
	Islands int     `json:"islands"`
	Events  uint64  `json:"events"`
	Steps   uint64  `json:"steps"`
	Failing bool    `json:"failing,omitempty"` // some analog part of the circuit has no solution the solver can find
}

// Stats returns running totals.
func (s *Sim) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Stats{Now: s.now.Seconds(), Parts: len(s.parts), Nets: len(s.nets), Islands: len(s.isl), Events: s.events, Steps: s.steps}
	for _, is := range s.isl {
		st.Failing = st.Failing || is.fail
	}
	return st
}

// Reading is a look at the circuit at one moment.
type Reading struct{ s *Sim }

// Read calls f with the circuit held still.
func (s *Sim) Read(f func(r Reading)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(Reading{s})
}

// Of says whether the circuit running is the one with this ID. Someone
// who asks about nets must know: while a changed circuit is put in, the
// numbers they have may be those of the one before.
func (r Reading) Of(id uint64) bool { return r.s.id == id }

// Volts is a net's voltage; float says nothing drives it, fight that
// outputs work against each other.
func (r Reading) Volts(n int32) (v float64, float, fight bool) {
	nt := &r.s.nets[n]
	if !nt.analog {
		float, fight = nt.float, nt.fight
	}
	return r.s.netVolts(n), float, fight
}

// IsAnalog says whether a net is solved (or only carries 0 and 1).
func (r Reading) IsAnalog(n int32) bool { return r.s.nets[n].analog }

// Amps returns the currents flowing into a part's pins (nil: none known).
// The slice is reused by the next call for the same part.
func (r Reading) Amps(id string) []float64 {
	p := r.s.byID[id]
	if p == nil {
		return nil
	}
	clear(p.amps)
	if p.solver != nil && p.isl != nil {
		p.solver.Currents(p.isl, p.amps)
	}
	for k := range p.out {
		for b := range p.out[k].bits {
			if d := p.out[k].bits[b].drv; d != nil {
				p.amps[k] += (p.isl0(r.s, p.out[k].bits[b].net) - d.v) * d.g
			}
		}
	}
	return p.amps
}

func (p *part) isl0(s *Sim, n int32) float64 { return s.netVolts(n) }

// View returns a part's own display data, or nil.
func (r Reading) View(id string) any {
	if p := r.s.byID[id]; p != nil {
		if v, ok := p.el.(Viewer); ok {
			return v.View(r.s.now)
		}
	}
	return nil
}

// Out returns what a digital output pin drives now.
func (r Reading) Out(id string, pin int) (val uint32, on bool) {
	if p := r.s.byID[id]; p != nil && pin < len(p.out) {
		return p.out[pin].val, p.out[pin].oe != 0
	}
	return 0, false
}

// crossing: whether an analog net passes a digital input's threshold in
// the step.
func (s *Sim) crossing(a *Island, d *dinput) float64 {
	return crossFrac(a.x0[d.node], a.x[d.node], s.threshold(d.net), 2e-4*s.vdd)
}

// threshold of the digital inputs on a net: half the supply, with some
// hysteresis so that a slow edge switches once.
func (s *Sim) threshold(n int32) float64 {
	if s.nets[n].high {
		return 0.45 * s.vdd
	}
	return 0.55 * s.vdd
}

func (s *Sim) senseAnalog(a *Island, d *dinput) {
	nt := &s.nets[d.net]
	high := a.x[d.node] > s.threshold(d.net)
	if high != nt.high {
		nt.setHigh(high)
		s.log.markFan(nt)
	}
}

// Parts is how many parts the circuit has.
func (r Reading) Parts() int { return len(r.s.parts) }

// Vdd is the digital supply voltage.
func (r Reading) Vdd() float64 { return r.s.vdd }

// Trouble says what is wrong with a part's use ("" nothing): too much
// current, outputs working against each other.
func (r Reading) Trouble(id string) string {
	p := r.s.byID[id]
	if p == nil {
		return ""
	}
	if c, ok := p.el.(Checker); ok {
		if t := c.Trouble(); t != "" {
			return t
		}
	}
	for k := range p.out {
		for b := range p.out[k].bits {
			if n := p.out[k].bits[b].net; r.s.nets[n].fight && p.out[k].oe>>b&1 != 0 {
				return "another output drives the wire at " + p.pins[k].Name + " the other way"
			}
		}
	}
	if p.isl != nil && p.isl.fail {
		return "no solution found for this part of the circuit"
	}
	return ""
}

// Event passes a press to a part.
func (s *Sim) Event(id, name string, args map[string]float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.byID[id]
	if p == nil {
		return errors.New("no such part")
	}
	e, ok := p.el.(Eventer)
	if !ok {
		return errors.New("this part takes no such input")
	}
	err := e.Event(name, args)
	if p.gate != nil {
		s.log.mark(p)
	}
	return err
}

// floating finds the groups of analog parts that hang in the air, and
// names one net of each. A circuit without a ground has its voltages
// only among themselves: the solver ties that one net to 0 V, which
// changes nothing else, as no current can come back by another way.
func (s *Sim) floating() []int32 {
	parent := make([]int32, len(s.nets))
	for i := range parent {
		parent[i] = int32(i)
	}
	find := func(i int32) int32 {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	held := map[int32]bool{} // (by net; roots are looked up at the end)
	for _, p := range s.parts {
		for k, pin := range p.pins {
			if pin.Class != Analog && pin.Class != Probe && pin.Class != In && p.gate != nil {
				for _, n := range p.nets[k] {
					held[n] = true // a digital output
				}
			}
		}
		if p.solver == nil {
			continue
		}
		var groups [][]int
		if x, ok := p.el.(Isolated); ok {
			groups = x.Groups()
			for _, k := range x.Refers() {
				held[p.nets[k][0]] = true
			}
		} else {
			var all []int
			for k, pin := range p.pins {
				if pin.Class == Analog {
					all = append(all, k)
				}
			}
			groups = [][]int{all}
		}
		for _, g := range groups {
			for _, k := range g[1:] {
				parent[find(p.nets[k][0])] = find(p.nets[g[0]][0])
			}
		}
	}
	ok := map[int32]bool{}
	for n := range held {
		ok[find(n)] = true
	}
	for i := range s.nets {
		if s.nets[i].ground {
			ok[find(int32(i))] = true
		}
	}
	var ties []int32
	for i := range s.nets {
		if r := find(int32(i)); s.nets[i].analog && !s.nets[i].ground && !ok[r] {
			ok[r] = true
			ties = append(ties, int32(i))
		}
	}
	return ties
}

// IsGround says whether a net is the ground.
func (r Reading) IsGround(n int32) bool { return r.s.nets[n].ground }

// Reset takes the whole circuit out and turns the time back to 0.
func (s *Sim) Reset() {
	s.Load(Netlist{})
	s.mu.Lock()
	s.now = 0
	s.mu.Unlock()
}
