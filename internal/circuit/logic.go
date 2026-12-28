package circuit

import "math/bits"

// Logic is the digital half: a queue of output changes ordered by time.
// When one arrives, its nets change and every part reading them is asked
// for its new outputs, which arrive after that part's delay.
type Logic struct {
	s     *Sim
	heap  []event
	seq   uint32
	dirty []*part
	eval  []*part
	cur   *part
}

type event struct {
	t   Time
	seq uint32
	tok uint32
	p   int32 // the part's number (no pointer: these are moved about all the time)
	pin int32 // -1: a wake-up call
}

func (e *event) before(o *event) bool { return e.t < o.t || e.t == o.t && e.seq < o.seq }

func (l *Logic) push(e event) {
	l.seq++
	e.seq = l.seq
	h := append(l.heap, e)
	i := len(h) - 1
	for i > 0 {
		up := (i - 1) / 2
		if !h[i].before(&h[up]) {
			break
		}
		h[i], h[up] = h[up], h[i]
		i = up
	}
	l.heap = h
}

func (l *Logic) pop() event {
	h := l.heap
	top := h[0]
	n := len(h) - 1
	h[0] = h[n]
	h = h[:n]
	i := 0
	for {
		c := 2*i + 1
		if c >= n {
			break
		}
		if c+1 < n && h[c+1].before(&h[c]) {
			c++
		}
		if !h[c].before(&h[i]) {
			break
		}
		h[i], h[c] = h[c], h[i]
		i = c
	}
	l.heap = h
	return top
}

func (l *Logic) mark(p *part) {
	if p.gate != nil && !p.dirty {
		p.dirty = true
		l.dirty = append(l.dirty, p)
	}
}

func (l *Logic) markFan(nt *net) {
	for _, p := range nt.fan {
		l.mark(p)
	}
	for _, p := range nt.lazy {
		if p.listens {
			l.mark(p)
		}
	}
}

// Listen says whether the part wants to be asked again when its lazy pins
// change (a memory: only while it is being written).
func (l *Logic) Listen(on bool) { l.cur.listens = on }

// touches: an event at time t changes an output on island is.
func (l *Logic) touches(is *Island, t Time) bool {
	// (Only the events at the top can be at t; a heap keeps them in its
	// first branches.)
	var look func(i int) bool
	look = func(i int) bool {
		if i >= len(l.heap) || l.heap[i].t > t {
			return false
		}
		e := &l.heap[i]
		if e.pin < 0 {
			return look(2*i+1) || look(2*i+2)
		}
		if o := &l.s.parts[e.p].out[e.pin]; o.pending && o.tok == e.tok {
			for b := range o.bits {
				if d := o.bits[b].drv; d != nil && l.s.nets[o.bits[b].net].isl == is {
					return true
				}
			}
		}
		return look(2*i+1) || look(2*i+2)
	}
	return look(0)
}

// apply carries out every event at time t.
func (l *Logic) apply(t Time) {
	for len(l.heap) > 0 && l.heap[0].t <= t {
		e := l.pop()
		p := l.s.parts[e.p]
		if e.pin < 0 {
			if p.wakeTok == e.tok {
				p.wake = never
				l.mark(p)
			}
			continue
		}
		o := &p.out[e.pin]
		if !o.pending || o.tok != e.tok {
			continue // overtaken by a newer change
		}
		o.pending = false
		l.s.events++
		l.drive(o, o.nval, o.noe)
	}
}

// drive puts an output's new value on its nets.
func (l *Logic) drive(o *outPin, val, oe uint32) {
	was := (o.val ^ val) | (o.oe ^ oe)
	o.val, o.oe = val, oe
	if o.bus != nil {
		l.s.resolveBus(o.bus)
		return
	}
	for ; was != 0; was &= was - 1 { // (only the bits that change)
		b := bits.TrailingZeros32(was)
		if b >= len(o.bits) {
			break
		}
		d := &o.bits[b]
		d.val, d.on = val>>b&1 != 0, oe>>b&1 != 0
		if d.drv != nil {
			l.s.setDriver(d)
			l.s.nets[d.net].isl.poke(l.s.now)
			continue
		}
		l.s.resolve(d.net, true)
	}
}

// resolve works out a digital net's value from its drivers.
func (s *Sim) resolve(n int32, tell bool) {
	nt := &s.nets[n]
	if nt.analog {
		return
	}
	var high, driven, fight, weakHigh, weak bool
	for _, d := range nt.drv {
		if !d.on {
			continue
		}
		if d.weak {
			weak, weakHigh = true, weakHigh || d.val
			continue
		}
		if driven && d.val != high {
			fight = true
			high = false // (a low wins, as with most real outputs)
			continue
		}
		driven, high = true, d.val
	}
	if !driven && weak {
		high = weakHigh
	}
	was := nt.float
	nt.float, nt.fight = !driven && !weak, fight
	if high == nt.high {
		// (Same level, but driven now, or let go: an input that reads
		// "not connected" as 1 must look again.)
		if tell && was != nt.float {
			s.log.markFan(nt)
		}
		return
	}
	nt.setHigh(high)
	if tell {
		s.log.markFan(nt)
		for _, r := range nt.probes {
			r.s.Sample(r.pin, s.now, s.netVolts(n), true)
		}
	}
}

// bus is a group of digital nets that always go together: every one of
// them is driven by the same outputs, wire for wire.
type bus struct {
	outs                []*outPin
	nets                []*net
	high, driven, fight uint32
}

// resolveBus does for all wires of a bus at once what resolve does for a
// net.
func (s *Sim) resolveBus(b *bus) {
	var hi, lo uint32
	for _, o := range b.outs {
		hi |= o.val & o.oe
		lo |= ^o.val & o.oe
	}
	high, driven, fight := hi&^lo, hi|lo, hi&lo // (a low wins)
	turned := high ^ b.high
	look := turned | (driven ^ b.driven) | (fight ^ b.fight)
	b.high, b.driven, b.fight = high, driven, fight
	for ; look != 0; look &= look - 1 {
		i := bits.TrailingZeros32(look)
		nt, bit := b.nets[i], uint32(1)<<i
		was := nt.float
		nt.float, nt.fight = driven&bit == 0, fight&bit != 0
		if turned&bit != 0 {
			nt.setHigh(high&bit != 0)
		} else if was == nt.float {
			continue
		}
		s.log.markFan(nt)
	}
}

func (l *Logic) evalDirty() {
	l.eval, l.dirty = l.dirty, l.eval[:0]
	for _, p := range l.eval {
		p.dirty = false
		l.cur = p
		p.gate.Eval(l)
		p.first = false
	}
}

// Now is the present time.
func (l *Logic) Now() Time { return l.s.now }

// Start says this is the part's first look at its inputs: the level of a
// clock that is high now is no edge.
func (l *Logic) Start() bool { return l.cur.first }

// In reads an input (a bus: bit 0 is its lowest bit).
func (l *Logic) In(pin int) uint32 {
	return *l.cur.in[pin]
}

// Bit reads a single-wire input.
func (l *Logic) Bit(pin int) bool { return *l.cur.in[pin]&1 != 0 }

// Open says nothing drives an input (its first bit), for inputs that mean
// something when left unconnected (an enable).
func (l *Logic) Open(pin int) bool {
	nt := &l.s.nets[l.cur.nets[pin][0]]
	return !nt.analog && nt.float
}

// Out sets an output, arriving after delay.
func (l *Logic) Out(pin int, v uint32, delay Time) {
	l.OutZ(pin, v, ^uint32(0), delay)
}

// OutZ sets an output whose bits only hold their nets where oe is 1.
// A new change replaces one still on its way (inertial delay: pulses
// shorter than the delay are swallowed, as in real gates).
func (l *Logic) OutZ(pin int, v, oe uint32, delay Time) {
	o := &l.cur.out[pin]
	oe &= o.mask
	v &= oe
	if o.pending {
		if o.nval == v && o.noe == oe {
			return
		}
		o.pending = false
	}
	if o.val == v && o.oe == oe {
		return
	}
	o.nval, o.noe, o.pending = v, oe, true
	o.tok++
	l.push(event{t: l.s.now + max(1, delay), tok: o.tok, p: l.cur.num, pin: int32(pin)})
}

// Wake asks for another Eval at time t (a clock's next edge). Only the
// latest call counts.
func (l *Logic) Wake(t Time) {
	p := l.cur
	if p.wake == t {
		return
	}
	p.wakeTok++
	p.wake = t
	l.push(event{t: max(t, l.s.now+1), tok: p.wakeTok, p: p.num, pin: -1})
}
