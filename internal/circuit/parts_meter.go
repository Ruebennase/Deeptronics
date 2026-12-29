package circuit

import (
	"math"
	"sync/atomic"
	"time"
)

// Stat sums up a voltage over time: average, effective value, extremes
// and frequency.
type Stat struct {
	begun    bool
	t0, t    Time
	v        float64
	sum, sq  float64 // integrals of v and v²
	Min, Max float64
	mid      float64 // where crossings are counted
	hy       float64
	up       bool
	first    Time // of the first and last upward crossing, and how many
	last     Time
	n        int
}

// Add takes the value at t. step: it held its old value until now.
func (s *Stat) Add(t Time, v float64, step bool) {
	if !s.begun {
		*s = Stat{begun: true, t0: t, t: t, v: v, Min: v, Max: v, mid: s.mid, hy: s.hy, up: v > s.mid}
		return
	}
	dt := (t - s.t).Seconds()
	a, b := s.v, v
	if step {
		b = a
	}
	s.sum += dt * (a + b) / 2
	s.sq += dt * (a*a + a*b + b*b) / 3
	s.Min, s.Max = min(s.Min, v), max(s.Max, v)
	if s.up && v < s.mid-s.hy {
		s.up = false
	} else if !s.up && v > s.mid+s.hy {
		s.up = true
		at := t
		if !step && v != a { // (between two samples: where the line crossed)
			at = s.t + Time(float64(t-s.t)*min(max((s.mid+s.hy-a)/(v-a), 0), 1))
		}
		if s.n == 0 {
			s.first = at
		}
		s.last = at
		s.n++
	}
	s.t, s.v = t, v
}

// Result is what a Stat found.
type Result struct {
	Last float64 `json:"last"`
	Mean float64 `json:"mean"`
	RMS  float64 `json:"rms"`
	Min  float64 `json:"min"`
	Max  float64 `json:"max"`
	Freq float64 `json:"freq"` // Hz, 0: no regular swing seen
}

func (s *Stat) Result() Result {
	r := Result{Last: s.v, Mean: s.v, RMS: math.Abs(s.v), Min: s.Min, Max: s.Max}
	if d := (s.t - s.t0).Seconds(); d > 0 {
		r.Mean, r.RMS = s.sum/d, math.Sqrt(max(s.sq/d, 0))
	}
	if s.n >= 2 && s.last > s.first {
		r.Freq = float64(s.n-1) / (s.last - s.first).Seconds()
	}
	return r
}

// restart begins anew, counting crossings around the middle seen so far.
func (s *Stat) restart() {
	mid, hy := (s.Min+s.Max)/2, (s.Max-s.Min)/8
	*s = Stat{begun: true, t0: s.t, t: s.t, v: s.v, Min: s.v, Max: s.v, mid: mid, hy: max(hy, 1e-6), up: s.v > mid}
}

// Voltmeter reads the voltage between two nets without loading them.
type Voltmeter struct {
	pins   []Pin
	v      [2]float64
	st     Stat
	shown  Result
	freqAt Stat
	f      float64
}

func NewVoltmeter() *Voltmeter {
	return &Voltmeter{pins: []Pin{{Name: "+", Class: Probe}, {Name: "-", Class: Probe}}}
}
func (e *Voltmeter) Pins() []Pin   { return e.pins }
func (e *Voltmeter) Set([]float64) {}
func (e *Voltmeter) Sample(pin int, t Time, v float64, step bool) {
	e.v[pin] = v
	d := e.v[0] - e.v[1]
	e.st.Add(t, d, step)
	e.freqAt.Add(t, d, step)
}
func (e *Voltmeter) Flush(now Time) { e.Sample(0, now, e.v[0], true) }
func (e *Voltmeter) View(now Time) any {
	if e.st.t > e.st.t0 {
		e.shown = e.st.Result()
		e.st.restart()
	}
	// The frequency needs a longer look: until some periods went by.
	if e.freqAt.n >= 12 || e.freqAt.begun && e.freqAt.n >= 2 && e.freqAt.t-e.freqAt.t0 > 40*(e.freqAt.t-e.freqAt.last) && e.freqAt.n > 3 {
		e.f = e.freqAt.Result().Freq
		e.freqAt.restart()
	} else if e.freqAt.n == 0 && e.freqAt.begun && (e.freqAt.t-e.freqAt.t0).Seconds() > 3/max(e.f, 1e-3) {
		e.f = 0
		e.freqAt.restart()
	}
	r := e.shown
	return map[string]any{"mean": r.Mean, "rms": r.RMS, "min": r.Min, "max": r.Max, "freq": e.f}
}

// Ammeter measures the current through it (it is a tiny resistor).
type Ammeter struct {
	two
	st    Stat
	shown Result
}

func NewAmmeter() *Ammeter          { return &Ammeter{two: twoPins("a", "b")} }
func (e *Ammeter) Set([]float64)    {}
func (e *Ammeter) Load(a *Island)   { a.Cond(e.p, 100) }
func (e *Ammeter) Accept(a *Island) { e.i = 100 * e.v(a); e.st.Add(a.T, e.i, false) }
func (e *Ammeter) Flush(now Time) {
	if e.st.begun {
		e.st.Add(max(now, e.st.t), e.i, true)
	}
}
func (e *Ammeter) View(now Time) any {
	if e.st.t > e.st.t0 {
		e.shown = e.st.Result()
		e.st.restart()
	}
	r := e.shown
	return map[string]any{"mean": r.Mean, "rms": r.RMS, "min": r.Min, "max": r.Max}
}

// Scope draws up to four voltages over time. It keeps the lowest and
// highest value in each of many short stretches of time, so fast signals
// show as a band instead of being missed.
type Scope struct {
	pins  []Pin
	dt    Time // one column
	level float64
	trig  int
	ch    [4]scopeCh
	st    Stat
	res   Result
}

const (
	scopeCols = 250
	scopeRing = 1000
)

type scopeCh struct {
	begun  bool
	k      int64 // the column being filled
	t      Time
	v      float64
	lo, hi [scopeRing]float32
	end    [scopeRing]float32 // the last value in the column
	from   int64              // the oldest column
}

func NewScope() *Scope {
	e := &Scope{dt: Millisecond}
	for _, n := range []string{"A", "B", "C", "D"} {
		e.pins = append(e.pins, Pin{Name: n, Class: Probe})
	}
	return e
}
func (e *Scope) Pins() []Pin { return e.pins }
func (e *Scope) Set(v []float64) { // seconds per division (10 across), trigger level, trigger mode
	dt := max(FromSeconds(v[0]*10/scopeCols), 1)
	if dt != e.dt {
		e.dt = dt
		for i := range e.ch {
			c := &e.ch[i]
			c.begun = false
		}
	}
	e.level, e.trig = v[1], int(v[2]+0.5)
}
func (e *Scope) Sample(pin int, t Time, v float64, step bool) {
	if pin == 0 {
		e.st.Add(t, v, step)
	}
	e.ch[pin].add(t, v, step, e.dt)
}
func (c *scopeCh) add(t Time, v float64, step bool, dt Time) {
	k := int64(t / dt)
	if c.begun && k < c.k && k >= c.from {
		// Flush was a little ahead of the solver, and then a switch was
		// flipped: go on from here, what is drawn before it stays.
		c.k, c.t, c.v = k, t, v
	}
	if !c.begun || k-c.k > 4*scopeRing || k < c.k {
		c.begun, c.k, c.from = true, k, k
		i := k % scopeRing
		c.lo[i], c.hi[i], c.end[i] = float32(v), float32(v), float32(v)
		c.t, c.v = t, v
		return
	}
	at := func(k int64) float64 { // the value where column k starts
		if step || t == c.t {
			return c.v
		}
		return c.v + (v-c.v)*float64(Time(k)*dt-c.t)/float64(t-c.t)
	}
	for c.k < k {
		x := float32(at(c.k + 1))
		i := c.k % scopeRing
		c.lo[i], c.hi[i], c.end[i] = min(c.lo[i], x), max(c.hi[i], x), x
		c.k++
		i = c.k % scopeRing
		c.lo[i], c.hi[i], c.end[i] = x, x, x
	}
	i := k % scopeRing
	c.lo[i], c.hi[i], c.end[i] = min(c.lo[i], float32(v)), max(c.hi[i], float32(v)), float32(v)
	c.t, c.v = t, v
	c.from = max(c.from, c.k-scopeRing+1)
}
func (e *Scope) Flush(now Time) {
	for i := range e.ch {
		if c := &e.ch[i]; c.begun && now > c.t {
			e.Sample(i, now, c.v, true)
		}
	}
}
func (e *Scope) View(now Time) any {
	end := int64(now/e.dt) + 1
	start := end - scopeCols
	if a := &e.ch[0]; e.trig == 0 && a.begun {
		// The latest upward crossing of the level with a full screen after it.
		for k := end - scopeCols; k > max(a.from, end-scopeRing+1); k-- {
			i, j := k%scopeRing, (k-1)%scopeRing
			if float64(a.end[j]) < e.level && float64(a.hi[i]) >= e.level {
				start = k - scopeCols/10
				break
			}
		}
	}
	var ch []any
	for i := range e.ch {
		c := &e.ch[i]
		if !c.begun {
			ch = append(ch, nil)
			continue
		}
		pts := make([]float32, 0, 2*scopeCols)
		skip := 0
		for k := start; k < start+scopeCols && k <= c.k; k++ {
			if k < c.from || k < 0 {
				skip++
				continue
			}
			j := k % scopeRing
			pts = append(pts, sig(c.lo[j]), sig(c.hi[j]))
		}
		ch = append(ch, map[string]any{"skip": skip, "p": pts})
	}
	if e.st.n >= 8 || e.st.t-e.st.t0 > 20*scopeCols*e.dt/10 {
		e.res = e.st.Result()
		e.st.restart()
	}
	res := e.res
	if res == (Result{}) && e.st.t > e.st.t0 {
		res = e.st.Result() // (the first while: what there is so far)
	}
	return map[string]any{"ch": ch, "freq": res.Freq, "min": res.Min, "max": res.Max, "mean": res.Mean}
}

// sig rounds to about 4 digits, for shorter messages.
func sig(x float32) float32 {
	if x == 0 {
		return 0
	}
	m := math.Pow(10, 3-math.Floor(math.Log10(math.Abs(float64(x)))))
	return float32(math.Round(float64(x)*m) / m)
}

// ------------------------------------------------------------- speaker

// Speaker is a loudspeaker: a resistance whose voltage you hear.
type Speaker struct {
	two
	g, vol float64
	tap    *Tap
	st     Stat
	shown  Result
}

func NewSpeaker() *Speaker         { return &Speaker{two: twoPins("a", "b"), tap: &Tap{}} }
func (e *Speaker) Set(v []float64) { e.g, e.vol = 1/max(v[0], 0.5), v[1] }
func (e *Speaker) Load(a *Island)  { a.Cond(e.p, e.g) }
func (e *Speaker) Accept(a *Island) {
	v := e.v(a)
	e.i = e.g * v
	e.tap.sample(a.T, v, a.since == 0, e.vol, a.sim.audioDt)
	e.st.Add(a.T, v, false)
}
func (e *Speaker) Flush(now Time) {
	if e.tap.begun {
		e.tap.sample(now, e.tap.v, true, e.vol, e.tap.dt)
	}
}
func (e *Speaker) Tap() *Tap { return e.tap }
func (e *Speaker) View(now Time) any {
	e.shown = e.st.Result()
	e.st.restart()
	return map[string]any{"vpp": e.shown.Max - e.shown.Min}
}

// Tap carries a speaker's voltage to the sound card: the simulation
// writes samples, the audio callback reads them, without locks.
type Tap struct {
	begun   bool
	t       Time
	v       float64
	dt      float64 // simulated picoseconds per sound sample
	due     float64 // when the present sample ends
	sum     float64
	ring    [1 << 14]float32
	wr, rd  atomic.Uint64
	hold    float32 // reader only
	dc      float32
	playing bool
}

func (p *Tap) sample(t Time, v float64, step bool, vol, dt float64) {
	if dt <= 0 {
		return
	}
	if !p.begun || dt != p.dt || float64(t-p.t) > dt*48000 {
		p.begun, p.dt, p.due, p.sum, p.t, p.v = true, dt, float64(t)+dt, 0, t, v
		return
	}
	a, b := p.v, v
	if step {
		b = a
	}
	from, span := float64(p.t), float64(t-p.t)
	at := func(x float64) float64 {
		if span <= 0 {
			return b
		}
		return a + (b-a)*(x-from)/span
	}
	pos := from
	for p.due <= float64(t) {
		// (the average over each sample: no aliasing worth mentioning)
		p.sum += (p.due - pos) * (at(pos) + at(p.due)) / 2
		w := p.wr.Load()
		if w-p.rd.Load() < uint64(len(p.ring)) {
			p.ring[w%uint64(len(p.ring))] = float32(p.sum / dt * vol)
			p.wr.Store(w + 1)
		}
		p.sum, pos = 0, p.due
		p.due += dt
	}
	p.sum += (float64(t) - pos) * (at(pos) + b) / 2
	p.t, p.v = t, v
}

// Mix adds the sound to out (audio thread: no locks, no allocation).
func (p *Tap) Mix(out []float32) {
	w, r := p.wr.Load(), p.rd.Load()
	n := w - r
	if !p.playing {
		if n < 2400 { // 50 ms in hand before starting
			n = 0
		} else {
			p.playing = true
		}
	}
	if n > 9600 { // too far behind: skip
		r, n = w-4800, 4800
	}
	for i := range out {
		if n > 0 {
			p.hold = p.ring[r%uint64(len(p.ring))]
			r++
			n--
		} else {
			p.playing = false
		}
		p.dc += (p.hold - p.dc) * 0.002 // a speaker doesn't play DC
		out[i] += p.hold - p.dc
	}
	p.rd.Store(r)
}

// SetAudio tells speakers how much simulated time one sound sample takes
// (at 48 kHz and normal speed: 1/48000 s; in slow motion less, and the
// sound gets lower, as with a tape).
func (s *Sim) SetAudio(speed, sampleRate float64) {
	s.mu.Lock()
	s.audioDt = speed / sampleRate * 1e12
	s.mu.Unlock()
}

// Taps lists the speakers.
func (s *Sim) Taps() []*Tap {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Tap
	for _, p := range s.parts {
		if sp, ok := p.el.(*Speaker); ok {
			out = append(out, sp.tap)
		}
	}
	return out
}

// Measure runs the circuit for d while watching nets, and sums up each.
// It gives up after limit of real time; ran says how much was simulated.
func (s *Sim) Measure(nets []int32, d Time, limit time.Duration) (res []Result, ran Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.measure(nets, d, limit)
}

// MeasureOf is Measure for nets of the circuit with this ID; ok false:
// another one is running by now, and nothing was done.
func (s *Sim) MeasureOf(id uint64, nets []int32, d Time, limit time.Duration) (res []Result, ran Time, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.id != id {
		return nil, 0, false
	}
	res, ran = s.measure(nets, d, limit)
	return res, ran, true
}

func (s *Sim) measure(nets []int32, d Time, limit time.Duration) (res []Result, ran Time) {
	watch := func() []*probe {
		ps := make([]*probe, len(nets))
		for i, n := range nets {
			p := &probe{}
			ps[i] = p
			nt := &s.nets[n]
			p.st.Add(s.now, s.netVolts(n), true)
			if nt.analog && !nt.ground {
				nt.isl.samples = append(nt.isl.samples, sampleRef{p, 0, nt.node})
			} else {
				nt.probes = append(nt.probes, sampleRef{p, 0, 0})
			}
		}
		return ps
	}
	drop := func() {
		for _, n := range nets {
			nt := &s.nets[n]
			if nt.analog && !nt.ground {
				nt.isl.samples = nt.isl.samples[:len(nt.isl.samples)-1]
			} else {
				nt.probes = nt.probes[:len(nt.probes)-1]
			}
		}
	}
	s.readValues()
	start, stop := s.now, time.Now().Add(limit)
	s.maxStep = max(min(d.Seconds()/200, 20e-3), 1e-10)
	// A first tenth to learn each net's middle, then the count.
	ps := watch()
	s.advance(start+d/10, stop)
	for _, p := range ps {
		p.st.restart()
	}
	s.advance(start+d, stop)
	drop()
	for i, p := range ps {
		p.st.Add(s.now, s.netVolts(nets[i]), true)
		res = append(res, p.st.Result())
	}
	return res, s.now - start
}

type probe struct {
	st Stat
}

func (p *probe) Sample(_ int, t Time, v float64, step bool) { p.st.Add(t, v, step) }
