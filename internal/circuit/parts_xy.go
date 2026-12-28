package circuit

import "math"

// XYScope draws one voltage against another. It keeps the path of the
// point (X, Y): a corner wherever it moved visibly, so a slow drift costs
// little and a fast swing stays round. In dots mode it notes only where
// the point is each time Z rises: one dot per step of a system that moves
// in steps.
type XYScope struct {
	pins  []Pin
	level float64
	dots  bool
	in    [3]xyIn
	last  xyPoint // where the point is, whether kept or not
	begun bool
	ring  [xyRing]xyPoint
	seq   int64 // points kept since the last reset
	run   int   // resets
	size  [2]float64
}

const (
	xyRing = 4096
	xySend = 1000 // points a view carries; the browser keeps the longer trail
)

type xyPoint struct {
	t Time
	v [3]float64 // X, Y, Z
}

// xyIn is one pin: its value until now and what came since. The pins may
// sit in parts of the circuit that are solved apart, each with its own
// steps, so they are brought together only when all have got there.
type xyIn struct {
	begun bool
	t     Time
	v     float64
	q     []xySample
}
type xySample struct {
	t    Time
	v    float64
	step bool
}

func NewXYScope() *XYScope {
	return &XYScope{level: 1, pins: []Pin{{Name: "X", Class: Probe}, {Name: "Y", Class: Probe}, {Name: "Z", Class: Probe}}}
}
func (e *XYScope) Pins() []Pin { return e.pins }
func (e *XYScope) Set(v []float64) { // glow (the browser's), level, draw
	if dots := v[2] > 0.5; dots != e.dots {
		e.dots = dots
		e.reset()
	}
	e.level = v[1]
}
func (e *XYScope) reset() { e.seq, e.size = 0, [2]float64{}; e.run++ }

func (e *XYScope) Sample(pin int, t Time, v float64, step bool) {
	p := &e.in[pin]
	if !p.begun || t < p.t {
		*p = xyIn{begun: true, t: t, v: v}
		return
	}
	p.q = append(p.q, xySample{t, v, step})
	if len(p.q) >= 8192 {
		e.merge(t)
	}
}
func (e *XYScope) Flush(now Time) { e.merge(now) }

// merge follows all pins together up to `to`, or as far as every analog
// pin that is moving has been solved.
func (e *XYScope) merge(to Time) {
	for i := range e.in {
		if q := e.in[i].q; len(q) > 0 && !q[len(q)-1].step {
			to = min(to, q[len(q)-1].t)
		}
	}
	var at [3]int
	for {
		t := never
		for i := range e.in {
			if q := e.in[i].q; at[i] < len(q) {
				t = min(t, q[at[i]].t)
			}
		}
		if t == never || t > to {
			break
		}
		var before, after xyPoint
		before.t, after.t = t, t
		jump := false
		for i := range e.in {
			p := &e.in[i]
			before.v[i] = p.v
			if at[i] < len(p.q) {
				if s := p.q[at[i]]; !s.step && s.t > p.t {
					before.v[i] += (s.v - p.v) * float64(t-p.t) / float64(s.t-p.t)
				}
			}
			after.v[i] = before.v[i]
			for at[i] < len(p.q) && p.q[at[i]].t == t { // (a digital net may change more than once)
				s := p.q[at[i]]
				jump = jump || s.v != after.v[i]
				p.t, p.v, after.v[i] = t, s.v, s.v
				at[i]++
			}
		}
		e.move(before)
		if jump {
			e.move(after)
		}
	}
	for i := range e.in {
		p := &e.in[i]
		p.q = p.q[:copy(p.q, p.q[at[i]:])]
	}
}

// move takes the point to p in a straight line.
func (e *XYScope) move(p xyPoint) {
	was := e.last
	e.last = p
	if !e.begun {
		e.begun = true
		if !e.dots {
			e.keep(p)
		}
		return
	}
	if e.dots {
		if a, b := was.v[2], p.v[2]; a < e.level && b >= e.level {
			// Where it was as Z crossed the level. If a digital Z jumps
			// together with X or Y, that is the place before the jump.
			f := 0.0
			if p.t > was.t {
				f = (e.level - a) / (b - a)
			}
			q := xyPoint{t: was.t + Time(f*float64(p.t-was.t))}
			for i := range q.v {
				q.v[i] = was.v[i] + f*(p.v[i]-was.v[i])
			}
			e.keep(q)
		}
		return
	}
	if e.seq > 0 {
		k := e.ring[(e.seq-1)%xyRing]
		if math.Abs(p.v[0]-k.v[0]) <= e.size[0]/300 && math.Abs(p.v[1]-k.v[1]) <= e.size[1]/300 {
			return // (it hardly moved)
		}
		// A long straight way after standing still starts where it stood.
		if math.Abs(was.v[0]-k.v[0]) > e.size[0]/2000 || math.Abs(was.v[1]-k.v[1]) > e.size[1]/2000 {
			if math.Abs(p.v[0]-was.v[0]) > e.size[0]/50 || math.Abs(p.v[1]-was.v[1]) > e.size[1]/50 {
				e.keep(was)
			}
		}
	}
	e.keep(p)
}
func (e *XYScope) keep(p xyPoint) {
	e.ring[e.seq%xyRing] = p
	e.seq++
	// How big the picture is, every so often from what is kept.
	if e.seq < 64 || e.seq%256 == 0 {
		lo, hi := e.extent(min(e.seq, 1024))
		e.size = [2]float64{hi[0] - lo[0], hi[1] - lo[1]}
	}
}
func (e *XYScope) extent(n int64) (lo, hi [2]float64) {
	for k := e.seq - n; k < e.seq; k++ {
		for i := range lo {
			v := e.ring[k%xyRing].v[i]
			if k == e.seq-n {
				lo[i], hi[i] = v, v
			}
			lo[i], hi[i] = min(lo[i], v), max(hi[i], v)
		}
	}
	return lo, hi
}

// View: the newest points as x, y, age (seconds), oldest first; seq counts
// them, so the browser knows which are new; at is where the point is now.
func (e *XYScope) View(now Time) any {
	n := min(e.seq, xySend)
	pts := make([]float32, 0, 3*n)
	for k := e.seq - n; k < e.seq; k++ {
		p := &e.ring[k%xyRing]
		pts = append(pts, sig(float32(p.v[0])), sig(float32(p.v[1])), sig(float32((now - p.t).Seconds())))
	}
	lo, hi := e.extent(min(e.seq, xyRing))
	return map[string]any{"p": pts, "seq": e.seq, "run": e.run, "now": now.Seconds(), "at": []float32{sig(float32(e.last.v[0])), sig(float32(e.last.v[1]))},
		"xrange": []float32{sig(float32(lo[0])), sig(float32(hi[0]))}, "yrange": []float32{sig(float32(lo[1])), sig(float32(hi[1]))}}
}
