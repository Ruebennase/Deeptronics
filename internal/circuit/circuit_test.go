package circuit

import (
	"fmt"
	"math"
	"testing"
	"time"
)

type val float32

func (v val) Load() float32 { return float32(v) }

// bench builds circuits for tests: parts wired by net names ("0" is
// ground; a bus is "name*" and its bits are name.0, name.1 …).
type bench struct {
	t    testing.TB
	nl   Netlist
	nets map[string]int32
	s    *Sim
}

func newBench(t testing.TB) *bench {
	return &bench{t: t, nets: map[string]int32{}, s: NewSim()}
}
func (b *bench) net(name string) int32 {
	n, ok := b.nets[name]
	if !ok {
		n = int32(b.nl.Nets)
		b.nl.Nets++
		b.nets[name] = n
		if name == "0" {
			b.nl.Ground = append(b.nl.Ground, n)
		}
	}
	return n
}
func (b *bench) add(id string, el Element, nets []string, vals ...float64) {
	p := Part{ID: id, El: el}
	for _, v := range vals {
		p.Values = append(p.Values, val(v))
	}
	pins := el.Pins()
	if len(nets) != len(pins) {
		b.t.Fatalf("%s: %d nets for %d pins", id, len(nets), len(pins))
	}
	for i, pin := range pins {
		var bits []int32
		for k := 0; k < pin.Width(); k++ {
			n := nets[i]
			if n == "" {
				n = fmt.Sprintf("open %s %d", id, i)
			}
			if pin.Width() > 1 {
				n = fmt.Sprintf("%s.%d", n, k)
			}
			bits = append(bits, b.net(n))
		}
		p.Nets = append(p.Nets, bits)
	}
	b.nl.Parts = append(b.nl.Parts, p)
}
func (b *bench) start() { b.s.Load(b.nl) }
func (b *bench) run(d float64) {
	b.t.Helper()
	b.s.maxStep = min(d/200, 20e-3)
	want := FromSeconds(d)
	b.s.mu.Lock()
	b.s.readValues()
	from := b.s.now
	b.s.advance(from+want, time.Now().Add(20*time.Second))
	got := b.s.now - from
	b.s.mu.Unlock()
	if got < want {
		b.t.Fatalf("too slow: %v of %v s", got.Seconds(), d)
	}
}
func (b *bench) v(net string) float64 { return b.s.netVolts(b.net(net)) }
func (b *bench) bus(net string, bits int) (v uint32) {
	for k := 0; k < bits; k++ {
		if b.s.nets[b.net(fmt.Sprintf("%s.%d", net, k))].high {
			v |= 1 << k
		}
	}
	return
}
func (b *bench) near(what string, got, want, tol float64) {
	b.t.Helper()
	if math.Abs(got-want) > tol || got != got {
		b.t.Errorf("%s = %.6g, want %.6g ± %.2g", what, got, want, tol)
	}
}
func (b *bench) freq(net string, d float64) Result {
	b.t.Helper()
	r, ran := b.s.Measure([]int32{b.net(net)}, FromSeconds(d), 20*time.Second)
	if ran < FromSeconds(d) {
		b.t.Fatalf("too slow: %v of %v s", ran.Seconds(), d)
	}
	return r[0]
}

func TestDivider(t *testing.T) {
	b := newBench(t)
	b.add("v", NewSupply(), []string{"in"}, 9)
	b.add("r1", NewResistor(), []string{"in", "m"}, 1000)
	b.add("r2", NewResistor(), []string{"m", "0"}, 2000)
	b.start()
	b.run(1e-3)
	b.near("middle", b.v("m"), 6, 1e-3)
	b.s.Read(func(r Reading) { b.near("current", r.Amps("r1")[0], 3e-3, 1e-6) })
}

func TestRCCharge(t *testing.T) {
	b := newBench(t)
	b.add("v", NewSupply(), []string{"in"}, 10)
	b.add("r", NewResistor(), []string{"in", "c"}, 10e3)
	b.add("c", NewCapacitor(), []string{"c", "0"}, 1e-6, 0)
	b.start()
	for i := 1; i <= 5; i++ { // τ = 10 ms
		b.run(10e-3)
		b.near(fmt.Sprintf("after %d τ", i), b.v("c"), 10*(1-math.Exp(-float64(i))), 0.01)
	}
	if b.s.steps > 1500 {
		t.Errorf("%d steps for 5 time constants", b.s.steps)
	}
}

func TestLCRings(t *testing.T) {
	b := newBench(t)
	b.add("c", NewCapacitor(), []string{"a", "0"}, 1e-6, 5)
	b.add("l", NewInductor(), []string{"a", "0"}, 1e-3, 0)
	b.start()
	f := 1 / (2 * math.Pi * math.Sqrt(1e-9)) // 5033 Hz
	r := b.freq("a", 100/f)
	b.near("frequency", r.Freq, f, f*0.003)
	b.near("peak", r.Max, 5, 0.1) // no energy lost
}

func TestRLCDamping(t *testing.T) {
	b := newBench(t)
	b.add("c", NewCapacitor(), []string{"a", "0"}, 1e-6, 5)
	b.add("l", NewInductor(), []string{"a", "b"}, 1e-3, 0)
	b.add("r", NewResistor(), []string{"b", "0"}, 6.32)
	b.start()
	b.run(5 / 5033.0)
	// Envelope e^(−R/2L·t): after 5 periods 5·e^(−3.14) = 0.216
	r := b.freq("a", 1/5033.0)
	if r.Max < 0.1 || r.Max > 0.25 {
		t.Errorf("after 5 periods the swing is %.3f", r.Max)
	}
}

func TestDiodeAndLED(t *testing.T) {
	b := newBench(t)
	b.add("v", NewSupply(), []string{"in"}, 5)
	b.add("r", NewResistor(), []string{"in", "d"}, 4300)
	b.add("d", NewDiode(), []string{"d", "0"})
	b.add("r2", NewResistor(), []string{"in", "l"}, 320)
	b.add("l", NewLED(), []string{"l", "0"}, 0)
	b.add("r3", NewResistor(), []string{"in", "z"}, 1000)
	b.add("z", NewZener(), []string{"0", "z"}, 3.3)
	b.start()
	b.run(1e-3)
	b.near("diode", b.v("d"), 0.59, 0.06)
	b.near("LED", b.v("l"), 1.8, 0.03)
	b.near("zener", b.v("z"), 3.3, 0.15)
}

func TestRectifier(t *testing.T) {
	b := newBench(t)
	b.add("g", NewGenerator(), []string{"0", "in"}, 0, 50, 10, 0, 0.5, 1)
	b.add("d", NewDiode(), []string{"in", "out"})
	b.add("c", NewCapacitor(), []string{"out", "0"}, 1000e-6, 0)
	b.add("r", NewResistor(), []string{"out", "0"}, 1000)
	b.start()
	b.run(0.2)
	r := b.freq("out", 0.1)
	b.near("smoothed", r.Mean, 9.1, 0.3)
	if rip := r.Max - r.Min; rip < 0.1 || rip > 0.25 { // I·T/C = 9 mA · 20 ms / 1 mF = 0.18 V
		t.Errorf("ripple %.3f V", rip)
	}
}

func TestTransistorAmplifier(t *testing.T) {
	b := newBench(t)
	b.add("v", NewSupply(), []string{"vcc"}, 12)
	b.add("r1", NewResistor(), []string{"vcc", "b"}, 47e3)
	b.add("r2", NewResistor(), []string{"b", "0"}, 10e3)
	b.add("rc", NewResistor(), []string{"vcc", "c"}, 4700)
	b.add("re", NewResistor(), []string{"e", "0"}, 1000)
	b.add("q", NewBJT(false), []string{"b", "c", "e"}, 200)
	b.add("g", NewGenerator(), []string{"0", "in"}, 0, 1000, 0.1, 0, 0.5, 50)
	b.add("ci", NewCapacitor(), []string{"in", "b"}, 10e-6, 0)
	b.start()
	b.run(0.5)
	r := b.freq("c", 0.01)
	gain := (r.Max - r.Min) / 0.2
	b.near("gain RC/RE", gain, 4.6, 0.3)
	b.near("frequency", r.Freq, 1000, 5)
	b.near("resting collector", r.Mean, 12-4.7*1.38, 0.6)
}

func TestMultivibrator(t *testing.T) {
	b := newBench(t)
	b.add("v", NewSupply(), []string{"vcc"}, 5)
	for i, s := range []string{"1", "2"} {
		o := []string{"2", "1"}[i]
		b.add("rc"+s, NewResistor(), []string{"vcc", "c" + s}, 1000)
		b.add("rb"+s, NewResistor(), []string{"vcc", "b" + s}, 47e3+float64(i)*500)
		b.add("c"+s, NewCapacitor(), []string{"c" + s, "b" + o}, 1e-6, 0)
		b.add("q"+s, NewBJT(false), []string{"b" + s, "c" + s, "0"}, 200)
	}
	b.start()
	b.run(0.5)
	r := b.freq("c1", 1)
	b.near("frequency", r.Freq, 1/(0.693*1e-6*(47e3+47.5e3)), 1.6) // ln 2 · (R1C1+R2C2)
}

func TestCMOSInverterAndRing(t *testing.T) {
	b := newBench(t)
	b.add("v", NewSupply(), []string{"vdd"}, 5)
	inv := func(k int, in, out string) {
		b.add(fmt.Sprint("p", k), NewMOSFET(true), []string{in, out, "vdd"}, 1, 1e-3, 1e-12)
		b.add(fmt.Sprint("n", k), NewMOSFET(false), []string{in, out, "0"}, 1, 1e-3, 1e-12)
	}
	inv(0, "r0", "r1")
	inv(1, "r1", "r2")
	inv(2, "r2", "r0")
	b.add("c", NewCapacitor(), []string{"r0", "0"}, 1e-12, 0.3)
	b.start()
	b.run(200e-9)
	r := b.freq("r0", 200e-9)
	if r.Freq < 10e6 || r.Freq > 1e9 || r.Max < 4.5 || r.Min > 0.5 {
		t.Errorf("ring oscillator: %+v", r)
	}
}

func TestOpAmp(t *testing.T) {
	b := newBench(t)
	b.add("g", NewGenerator(), []string{"0", "in"}, 0, 1000, 0.5, 0, 0.5, 1)
	b.add("r1", NewResistor(), []string{"in", "x"}, 1000)
	b.add("r2", NewResistor(), []string{"x", "out"}, 10e3)
	b.add("u", NewOpAmp(), []string{"0", "x", "out"}, 9, -9, 1e6, 0.5)
	b.start()
	b.run(5e-3)
	r := b.freq("out", 5e-3)
	b.near("−10×: peak", r.Max, 5, 0.08)
	b.near("−10×: low", r.Min, -5, 0.08)
	// Too much input: it stops at the supply.
	b.add("g2", NewGenerator(), []string{"0", "in2"}, 0, 100, 3, 0, 0.5, 1)
	b.add("r3", NewResistor(), []string{"in2", "x2"}, 1000)
	b.add("r4", NewResistor(), []string{"x2", "out2"}, 10e3)
	b.add("u2", NewOpAmp(), []string{"0", "x2", "out2"}, 9, -9, 1e6, 0.5)
	b.start()
	b.run(0.02)
	b.near("clipped", b.freq("out2", 0.02).Max, 9, 0.05)
}

func Test555(t *testing.T) {
	b := newBench(t)
	b.add("v", NewSupply(), []string{"vcc"}, 9)
	b.add("ra", NewResistor(), []string{"vcc", "d"}, 10e3)
	b.add("rb", NewResistor(), []string{"d", "c"}, 47e3)
	b.add("c", NewCapacitor(), []string{"c", "0"}, 100e-9, 0)
	b.add("u", NewTimer555(), []string{"vcc", "c", "c", "vcc", "0", "out", "d", ""})
	b.start()
	b.run(0.1)
	r := b.freq("out", 0.5)
	want := 1.44 / ((10e3 + 2*47e3) * 100e-9)
	b.near("frequency", r.Freq, want, want*0.01)
	b.near("duty", r.Mean/9, (10+47.0)/(10+94), 0.02)
}

func TestTransformer(t *testing.T) {
	b := newBench(t)
	b.add("g", NewGenerator(), []string{"0", "in"}, 0, 50, 325, 0, 0.5, 1)
	b.add("t", NewTransformer(), []string{"in", "0", "s", "0"}, 10, 0.05, 0.999)
	b.add("r", NewResistor(), []string{"s", "0"}, 100)
	b.start()
	b.run(0.1)
	b.near("230 V → 11.5 V", b.freq("s", 0.1).RMS, 11.5, 0.2)
}

// The quartz crystal in its usual oscillator (Pierce: an inverter that
// feeds itself through the crystal) finds 32768 Hz by itself.
func TestQuartzOscillator(t *testing.T) {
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
	t0 := time.Now()
	b.run(0.5)
	t.Logf("0.5 s of quartz took %v, %d steps", time.Since(t0), b.s.steps)
	r := b.freq("o", 0.05)
	b.near("frequency", r.Freq, 32768*(1+3e-15/(2*(1.5e-12+6e-12))), 5)
	if r.Max-r.Min < 1 {
		t.Errorf("it doesn't swing: %+v", r)
	}
}

func BenchmarkRCStep(tb *testing.B) {
	b := newBench(tb)
	b.add("g", NewGenerator(), []string{"0", "in"}, 0, 1000, 5, 0, 0.5, 1)
	b.add("r", NewResistor(), []string{"in", "c"}, 1000)
	b.add("c", NewCapacitor(), []string{"c", "0"}, 1e-7, 0)
	b.start()
	b.run(1e-3)
	n0 := b.s.steps
	for tb.Loop() {
		b.run(1e-3)
	}
	tb.ReportMetric(float64(tb.Elapsed().Nanoseconds())/float64(b.s.steps-n0), "ns/step")
}

// A circuit needs no ground to work; its voltages are only relative then.
func TestNoGround(t *testing.T) {
	b := newBench(t)
	b.add("bat", NewBattery(), []string{"m", "p"}, 9, 0.001)
	b.add("c", NewCapacitor(), []string{"x", "m"}, 1e-6, 0)
	b.add("r", NewResistor(), []string{"p", "x"}, 1000)
	b.add("tr", NewTransformer(), []string{"p", "x", "s1", "s2"}, 1, 0.5, 0.99)
	b.add("r2", NewResistor(), []string{"s1", "s2"}, 1000)
	b.start()
	b.run(0.2)
	if b.s.Stats().Failing {
		t.Fatal("no solution")
	}
	b.near("battery", b.v("p")-b.v("m"), 9, 0.01)
	b.near("capacitor full", b.v("x")-b.v("m"), 9, 0.05)
}
