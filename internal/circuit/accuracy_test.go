package circuit

import (
	"math"
	"testing"
	"time"
)

// How far the simulator is from the exact solution, for the table in
// docs/simulation.md: change that when a number here changes. Everything
// runs as in the program at real time, 8 ms after 8 ms.

// each calls a function with every accepted step's time and value.
type each func(t, v float64)

func (f each) Sample(_ int, t Time, v float64, _ bool) { f(t.Seconds(), v) }

func (b *bench) watch(net string, f each) {
	nt := &b.s.nets[b.net(net)]
	nt.isl.samples = append(nt.isl.samples, sampleRef{f, 0, nt.node})
}
func (b *bench) live(d float64) {
	b.t.Helper()
	for end := b.s.now + FromSeconds(d); b.s.now < end; {
		was := b.s.now
		if b.s.Run(min(8*Millisecond, end-was), 20*time.Second); b.s.now == was {
			b.t.Fatal("it doesn't get on")
		}
	}
}

// swing measures a wave's frequency by its first and last rising zero
// (a straight line between the steps around it), and its last peak.
type swing struct {
	t0, t1, pt, pv, peak, last float64
	n                          int
}

func (s *swing) see(t, v float64) {
	if s.pv < 0 && v >= 0 && t > s.pt {
		z := s.pt + (t-s.pt)*-s.pv/(v-s.pv)
		if s.n == 0 {
			s.t0 = z
		}
		s.t1, s.last, s.peak = z, s.peak, 0
		s.n++
	}
	s.peak = max(s.peak, v)
	s.pt, s.pv = t, v
}
func (s *swing) freq() float64 { return float64(s.n-1) / (s.t1 - s.t0) }

func (b *bench) within(what string, got, limit float64) {
	b.t.Helper()
	b.t.Logf("%-46s %.2g", what, got)
	if math.Abs(got) > limit || got != got {
		b.t.Errorf("%s: %.3g, more than %.2g", what, got, limit)
	}
}

func TestAccuracy(t *testing.T) {
	t.Run("RC", func(t *testing.T) {
		b := newBench(t)
		b.add("v", NewSupply(), []string{"in"}, 10)
		b.add("r", NewResistor(), []string{"in", "c"}, 10e3)
		b.add("c", NewCapacitor(), []string{"c", "0"}, 1e-6, 0)
		b.start()
		worst, n := 0.0, 0
		b.watch("c", func(t, v float64) {
			worst, n = max(worst, math.Abs(v-10*(1-math.Exp(-t/10.0001e-3)))/10), n+1
		})
		b.live(0.05)
		t.Logf("%d steps", n)
		b.within("charging: worst, of the full voltage", worst, 1e-3)
	})
	t.Run("RLC", func(t *testing.T) {
		b := newBench(t)
		const L, C, R = 1e-3, 1e-6, 6.32
		b.add("c", NewCapacitor(), []string{"a", "0"}, C, 5)
		b.add("l", NewInductor(), []string{"a", "b"}, L, 0)
		b.add("r", NewResistor(), []string{"b", "0"}, R)
		b.start()
		al := R / 2 / L
		w := math.Sqrt(1/(L*C) - al*al)
		worst, n := 0.0, 0
		b.watch("a", func(t, v float64) {
			worst, n = max(worst, math.Abs(v-5*math.Exp(-al*t)*(math.Cos(w*t)+al/w*math.Sin(w*t)))/5), n+1
		})
		b.live(2e-3)
		t.Logf("%d steps for 10 swings", n)
		b.within("damped swing: worst, of the first swing", worst, 1e-2)
	})
	for _, extra := range []bool{false, true} {
		name := "LC pair"
		if extra {
			name = "LC with a third part"
		}
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			b.add("c", NewCapacitor(), []string{"a", "0"}, 1e-6, 5)
			b.add("l", NewInductor(), []string{"a", "0"}, 1e-3, 0)
			if extra {
				b.add("r", NewResistor(), []string{"a", "0"}, 1e12)
			}
			b.start()
			f := 1 / (2 * math.Pi * math.Sqrt(1e-9))
			s, n := &swing{}, 0
			b.watch("a", func(t, v float64) { s.see(t, v); n++ })
			b.live(1000 / f)
			t.Logf("%.0f steps a swing", float64(n)/1000)
			b.within("1000 swings: pitch", s.freq()/f-1, 2e-3)
			b.within("1000 swings: height", s.last/5-1, 1e-1)
		})
	}
	t.Run("diode", func(t *testing.T) {
		b := newBench(t)
		b.add("v", NewSupply(), []string{"in"}, 5)
		b.add("r", NewResistor(), []string{"in", "d"}, 1000)
		b.add("d", NewDiode(), []string{"d", "0"})
		b.start()
		b.live(0.05)
		lo, hi := 0.0, 5.0 // halving finds the exact point
		for range 100 {
			if m := (lo + hi) / 2; 2.5e-9*(math.Exp(m/(1.75*vTherm))-1) < (5-m)/1000.01 {
				lo = m
			} else {
				hi = m
			}
		}
		t.Logf("%.6f V", lo)
		b.within("diode's voltage", b.v("d")/lo-1, 1e-5)
	})
	t.Run("charge", func(t *testing.T) {
		b := newBench(t)
		b.add("c1", NewCapacitor(), []string{"a", "0"}, 1e-6, 10)
		b.add("c2", NewCapacitor(), []string{"b", "0"}, 3e-6, 0)
		b.add("r", NewResistor(), []string{"a", "b"}, 1000)
		b.start()
		b.live(0.05)
		b.within("charge shared by two capacitors", (b.v("a")+3*b.v("b"))/10-1, 1e-6)
	})
	t.Run("low-pass", func(t *testing.T) {
		b := newBench(t)
		b.add("g", NewGenerator(), []string{"0", "in"}, 0, 1000, 1, 0, 0.5, 0.001)
		b.add("r", NewResistor(), []string{"in", "c"}, 1000)
		b.add("c", NewCapacitor(), []string{"c", "0"}, 1/(2*math.Pi*1e6), 0)
		b.start()
		b.live(0.02)
		b.within("RC filter at its corner: height", b.freq("c", 0.02).RMS/0.5-1, 1e-2)
	})
	t.Run("op-amp", func(t *testing.T) {
		b := newBench(t)
		b.add("g", NewGenerator(), []string{"0", "in"}, 0, 3e6/11, 0.05, 0, 0.5, 0.001)
		b.add("r1", NewResistor(), []string{"in", "x"}, 10e3)
		b.add("r2", NewResistor(), []string{"x", "out"}, 100e3)
		b.add("u", NewOpAmp(), []string{"0", "x", "out"}, 9, -9, 3e6, 13)
		b.start()
		b.live(1e-3)
		b.within("× −10 at its corner (3 MHz / 11): height", b.freq("out", 1e-4).RMS/0.25-1, 2e-2)
	})
	t.Run("555", func(t *testing.T) {
		b := newBench(t)
		b.add("v", NewSupply(), []string{"vcc"}, 9)
		b.add("ra", NewResistor(), []string{"vcc", "d"}, 10e3)
		b.add("rb", NewResistor(), []string{"d", "c"}, 47e3)
		b.add("c", NewCapacitor(), []string{"c", "0"}, 100e-9, 0)
		b.add("u", NewTimer555(), []string{"vcc", "c", "c", "vcc", "0", "out", "d", ""})
		b.start()
		b.live(0.1)
		b.within("555: pitch", b.freq("out", 1).Freq*math.Ln2*(10e3+2*47e3)*100e-9-1, 5e-3)
	})
	t.Run("quartz", func(t *testing.T) {
		t.Parallel()
		b := newBench(t)
		b.add("v", NewSupply(), []string{"vdd"}, 3)
		b.add("p", NewMOSFET(true), []string{"g", "o", "vdd"}, 0.8, 1e-5, 1e-13)
		b.add("n", NewMOSFET(false), []string{"g", "o", "0"}, 0.8, 1e-5, 1e-13)
		b.add("rf", NewResistor(), []string{"o", "g"}, 10e6)
		b.add("rd", NewResistor(), []string{"o", "d"}, 330e3)
		b.add("x", NewCrystal(), []string{"d", "g"}, 32768, 20000, 3e-15, 1.5e-12)
		b.add("c1", NewCapacitor(), []string{"g", "0"}, 12e-12, 0)
		b.add("c2", NewCapacitor(), []string{"d", "0"}, 12e-12, 0)
		b.start()
		b.live(0.8)
		want := 32768 * (1 + 3e-15/(2*(1.5e-12+6e-12)))
		f := b.freq("g", 0.2).Freq
		t.Logf("%.3f Hz, formula %.3f Hz", f, want)
		b.within("quartz oscillator: pitch", f/want-1, 5e-5)
	})
}
