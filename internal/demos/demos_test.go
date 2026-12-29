package demos

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ruebennase/Deeptronics/internal/circuit"
	"github.com/Ruebennase/Deeptronics/internal/graph"
	"github.com/Ruebennase/Deeptronics/internal/inside"
)

// lab runs one shipped circuit.
type lab struct {
	t     *testing.T
	rt    *graph.Runtime
	names map[string]string // ids found, by name
	right map[string]bool   // "id.pin" of the pins on the right side
}

func load(t *testing.T, name string) lab {
	data, err := os.ReadFile(filepath.Join("..", "..", "circuits", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var d graph.Doc
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	return open(t, d)
}
func open(t *testing.T, d graph.Doc) lab {
	rt := graph.NewRuntime(48000)
	t.Cleanup(rt.Close)
	if err := rt.Load(d); err != nil {
		t.Fatal(err)
	}
	l := lab{t, rt, map[string]string{}, map[string]bool{}}
	for _, n := range rt.State().Nodes {
		for _, p := range n.Outputs {
			l.right[n.ID+"."+p.Name] = true
		}
	}
	return l
}

// id finds a part by its label, or by its type if it has none like that.
func (l lab) id(name string) string {
	l.t.Helper()
	if id, ok := l.names[name]; ok {
		return id
	}
	for _, by := range []func(graph.NodeState) string{func(n graph.NodeState) string { return n.Label }, func(n graph.NodeState) string { return n.Type }} {
		for _, n := range l.rt.State().Nodes {
			if by(n) == name {
				l.names[name] = n.ID
				return n.ID
			}
		}
	}
	l.t.Fatalf("no part %q", name)
	return ""
}
func (l lab) set(name, param string, v float32) {
	l.t.Helper()
	if err := l.rt.SetParam(l.id(name), param, v); err != nil {
		l.t.Fatal(err)
	}
}
func (l lab) run(d float64) { l.rt.Sim().Run(circuit.FromSeconds(d), time.Minute) }

// view is what a part shows; volts its pins' voltages (left ones first).
func (l lab) view(name string) map[string]any {
	l.t.Helper()
	id := l.id(name)
	x, _ := l.look(id)["x"].(map[string]any)
	if x == nil {
		l.t.Fatalf("%s shows nothing", name)
	}
	return x
}
func (l lab) look(id string) map[string]any {
	return l.rt.Look(map[string]bool{id: true}).Nodes[id].(map[string]any)
}
func (l lab) volts(name string) []float32 { return l.look(l.id(name))["v"].([]float32) }
func (l lab) num(name string) int         { l.t.Helper(); return int(num(l.view(name)["v"])) }
func num(v any) float64 {
	var f float64
	fmt.Sscan(fmt.Sprint(v), &f)
	return f
}
func (l lab) want(what string, got, want, tol float64) {
	l.t.Helper()
	if got < want-tol || got > want+tol {
		l.t.Errorf("%s: %.6g, want %.6g ± %.3g", what, got, want, tol)
	}
}
func (l lab) measure(name, pin string, d float64) circuit.Result {
	l.t.Helper()
	rs, _, err := l.rt.Measure([]graph.Probe{l.probe(name, pin)}, d, time.Minute)
	if err != nil {
		l.t.Fatal(err)
	}
	return rs[0]
}

func (l lab) probe(name, pin string) graph.Probe {
	id := l.id(name)
	if l.right[id+"."+pin] {
		pin = "out:" + pin
	}
	return graph.Probe{Node: id, Port: pin}
}

// Every shipped circuit is the one the program makes, loads without dead
// wires or warnings, and has nothing for "Check" to complain about.
func TestShipped(t *testing.T) {
	for _, d := range All {
		t.Run(d.Name, func(t *testing.T) {
			t.Parallel()
			made, err := Make(d)
			if err != nil {
				t.Fatal(err)
			}
			l := load(t, d.Name)
			doc := l.rt.Doc()
			if len(doc.Nodes) != len(made.Nodes) || len(doc.Wires) != len(made.Wires) {
				t.Errorf("circuits/%s.json is old: run go run ./tools/circuits", d.Name)
			}
			if dead := l.rt.State().Dead; len(dead) > 0 {
				t.Errorf("dead wires: %+v", dead)
			}
			l.run(2e-4)
			for _, f := range l.rt.Check() {
				t.Errorf("check: %+v", f)
			}
		})
	}
}

func TestAnalog(t *testing.T) {
	each := func(name string, f func(l lab)) {
		t.Run(name, func(t *testing.T) { t.Parallel(); f(load(t, name)) })
	}
	each("a1_first_light", func(l lab) {
		l.run(0.01)
		l.want("off", num(l.view("ammeter")["mean"]), 0, 1e-6)
		l.set("switch", "closed", 1)
		l.run(0.6)
		l.want("current", num(l.view("ammeter")["mean"]), 15.2e-3, 0.5e-3)
		l.want("LED", num(l.view("over the LED")["mean"]), 1.82, 0.1)
	})
	each("a2_capacitor", func(l lab) {
		l.run(1)
		v := l.volts("capacitor")
		l.want("63 % after 1 s", float64(v[0]-v[1]), 5*0.632, 0.03)
		l.set("fill / empty", "to", 0)
		l.run(5)
		v = l.volts("capacitor")
		l.want("emptied", float64(v[0]-v[1]), 0, 0.05)
	})
	each("a3_swing", func(l lab) {
		l.set("press me", "pressed", 1)
		l.run(1)
		l.set("press me", "pressed", 0)
		l.want("pendulum", l.measure("spring", "a", 1).Freq, 5.03, 0.15)
	})
	each("a4_rectifier", func(l lab) {
		l.run(0.3)
		r := l.measure("load", "a", 0.1)
		l.want("steady voltage", r.Mean, 14, 1.5)
		l.want("ripple frequency", r.Freq, 100, 1)
	})
	each("a5_amplifier", func(l lab) {
		l.run(0.5)
		a, b := l.measure("A in, B out", "A", 0.02), l.measure("A in, B out", "B", 0.02)
		l.want("gain", (b.Max-b.Min)/(a.Max-a.Min), 4.4, 0.4)
	})
	each("a6_blinker_555", func(l lab) {
		l.run(1)
		l.want("blinks", l.measure("timer555", "out", 5).Freq, 1.386, 0.04)
	})
	each("a7_quartz_crystal", func(l lab) {
		l.run(0.5)
		r := l.measure("A out, B at the quartz", "A", 0.02)
		l.want("swings", r.Freq, 32774, 6)
	})
	each("a9_two_waves_one_picture", func(l lab) {
		l.run(1)
		x := l.view("xyscope")
		for _, axis := range []string{"xrange", "yrange"} {
			r := x[axis].([]float32)
			l.want(axis+" low", float64(r[0]), -1, 0.02)
			l.want(axis+" high", float64(r[1]), 1, 0.02)
		}
	})
	// sides runs Chua's circuit and counts how often X changes between the
	// two scrolls, and gives how wide the picture is.
	sides := func(l lab, ohms float32) (changes int, wide float64) {
		l.set("the knob", "ohms", ohms)
		l.run(0.06)
		side, lo, hi := 0, 99.0, -99.0
		for i := 0; i < 40; i++ {
			l.run(5e-4)
			p := l.view("double scroll")["p"].([]float32)
			for k := 0; k < len(p); k += 3 {
				if p[k+2] > 5e-4 {
					continue // (seen before)
				}
				lo, hi = min(lo, float64(p[k])), max(hi, float64(p[k]))
				if s := map[bool]int{true: 1, false: -1}[p[k] > 0]; (p[k] > 1 || p[k] < -1) && s != side {
					side = s
					changes++
				}
			}
		}
		return changes - 1, hi - lo
	}
	each("c1_chaos", func(l lab) {
		if n, wide := sides(l, 1750); n < 6 || wide < 7 || wide > 10 {
			l.t.Errorf("chaos: %d changes of side, %.2f V wide", n, wide)
		}
	})
	t.Run("c1 one loop", func(t *testing.T) {
		t.Parallel()
		if n, wide := sides(load(t, "c1_chaos"), 1950); n != 0 || wide < 3 {
			t.Errorf("one loop: %d changes of side, %.2f V wide", n, wide)
		}
	})
	t.Run("c1 at rest", func(t *testing.T) {
		t.Parallel()
		if n, wide := sides(load(t, "c1_chaos"), 2100); n > 0 || wide > 0.1 {
			t.Errorf("at rest: %d changes of side, %.2f V wide", n, wide)
		}
	})
	each("a8_radio", func(l lab) {
		l.run(8e-3)
		r := l.measure("louder", "a", 4e-3)
		l.t.Logf("sound: %+v", r)
		l.want("the tone", r.Freq, 1000, 30)
		if r.Max-r.Min < 0.3 {
			l.t.Errorf("too quiet: %+v", r)
		}
		loud := r.Max - r.Min
		l.set("tuning", "farads", 150e-12) // another station's place
		l.run(6e-3)
		if r := l.measure("louder", "a", 3e-3); r.Max-r.Min > loud/3 {
			l.t.Errorf("detuned it is still loud: %+v (tuned %.2f V)", r, loud)
		}
	})
}

func TestDigital(t *testing.T) {
	each := func(name string, f func(l lab)) {
		t.Run(name, func(t *testing.T) { t.Parallel(); f(load(t, name)) })
	}
	each("b1_not_from_transistors", func(l lab) {
		for in, out := range map[float32]int{0: 1, 1: 0} {
			l.set("in", "value", in)
			l.run(1e-3)
			l.want(fmt.Sprint("NOT ", in), float64(l.num("out")), float64(out), 0)
		}
	})
	each("b2_nand_from_transistors", func(l lab) {
		for i := 0; i < 4; i++ {
			l.set("A", "value", float32(i&1))
			l.set("B", "value", float32(i>>1))
			l.run(1e-3)
			want := 1.0
			if i == 3 {
				want = 0
			}
			l.want("transistors", float64(l.num("transistors")), want, 0)
			l.want("gate", float64(l.num("gate")), want, 0)
		}
	})
	each("b3_memory_of_one_bit", func(l lab) {
		for _, k := range []string{"set", "reset", "set"} {
			l.set(k, "pressed", 1)
			l.run(0.01)
			l.set(k, "pressed", 0)
			l.run(0.2)
			on, off := num(l.view("remembers")["ma"]), num(l.view("forgot")["ma"])
			if (on > 1) != (k == "set") || (off > 1) != (k == "reset") {
				l.t.Errorf("after %s: %g mA and %g mA", k, on, off)
			}
		}
	})
	each("b4_dice", func(l lab) {
		seen := map[int]bool{}
		for i := 0; i < 60; i++ {
			l.set("hold to roll", "pressed", 1)
			l.run(0.001 * float64(10+i*i%17))
			l.set("hold to roll", "pressed", 0)
			l.run(0.002)
			seen[int(l.volts("adder")[3])] = true
		}
		if len(seen) != 6 {
			l.t.Errorf("faces seen: %v", seen)
		}
	})
	each("d1_counter_00_to_99", func(l lab) {
		l.run(0.01 + 37.0/4)
		l.want("tens", digit(l, "tens"), 3, 0)
		l.want("ones", digit(l, "ones"), 7, 1) // (the first edge may come at the start)
	})
	each("d2_quartz_watch", func(l lab) {
		l.run(1.2)
		s0 := num(l.view("watchmotor")["steps"])
		l.run(10)
		l.want("ten seconds", num(l.view("watchmotor")["steps"])-s0, 10, 0)
	})
	each("d2_quartz_watch", func(l lab) { // driven by the quartz itself
		l.set("real quartz", "closed", 1)
		l.run(0.8)
		hz := l.measure("real quartz oscillator", "swings", 0.2).Freq
		l.t.Logf("%.3f Hz", hz)
		l.want("the quartz (a second a day is 12 millionths)", hz, 32768, 0.05)
		s0 := num(l.view("watchmotor")["steps"])
		l.run(1)
		l.want("a second", num(l.view("watchmotor")["steps"])-s0, 1, 0)
		l.set("real quartz", "closed", 0) // and back: the resting quartz costs little
		l.run(3)
		start := time.Now()
		l.run(2)
		l.t.Logf("two seconds with the quartz off again: %v", time.Since(start))
	})
	each("e1_adder_from_gates", func(l lab) {
		for i := 0; i < 256; i += 5 {
			l.set("A", "value", float32(i&15))
			l.set("B", "value", float32(i>>4))
			l.run(1e-6)
			l.want(fmt.Sprintf("%d + %d", i&15, i>>4), float64(l.num("A + B")), float64(i&15+i>>4), 0)
		}
	})
	each("e2_alu_from_gates", func(l lab) {
		rnd := rand.New(rand.NewSource(1))
		pins := []string{"y", "carry", "zero", "neg", "over"}
		for i := 0; i < 300; i++ {
			a, b, op, c := rnd.Intn(256), rnd.Intn(256), i%8, rnd.Intn(2)
			if i%5 == 0 {
				b = a
			}
			l.set("a", "value", float32(a))
			l.set("b", "value", float32(b))
			l.set("operation", "value", float32(op))
			l.set("cin", "value", float32(c))
			l.run(1e-6)
			g, p := outs(l, "ALU from gates", pins), outs(l, "ALU part", pins)
			if op > 1 {
				g[4], p[4] = 0, 0 // (overflow means nothing here)
			}
			if op > 1 && op < 5 || op == 7 {
				g[1], p[1] = 0, 0
			}
			if fmt.Sprint(g) != fmt.Sprint(p) {
				l.t.Fatalf("op %d a %d b %d cin %d: gates %v, part %v", op, a, b, c, g, p)
			}
		}
	})
	each("e3_processor_from_parts", func(l lab) {
		l.set("clock", "hertz", 1000)
		x, y := 0, 1
		seen := map[int]bool{}
		for i := 0; i < 120; i++ {
			l.run(1e-3)
			seen[l.num("hexdisplay")] = true
		}
		for i := 0; i < 11; i++ {
			if !seen[y] {
				l.t.Errorf("%d never came", y)
			}
			x, y = y, x+y
		}
	})
	each("e4_computer_6502", func(l lab) {
		l.run(0.9)
		text := l.view("terminal")["text"].(string)
		want := "HELLO! I AM A 6502.\nPRIMES: 2 3 5 7 11 13 17 19 23 29 31 37 41 43 47 53 59 61 67 71 73 79 83 89 97 \n>"
		if text != want {
			l.t.Fatalf("it wrote %q", text)
		}
		for _, c := range "HI" {
			if err := l.rt.Event(l.id("terminal"), "key", map[string]float64{"code": float64(c)}); err != nil {
				l.t.Fatal(err)
			}
		}
		l.run(0.02)
		if text := l.view("terminal")["text"].(string); !strings.HasSuffix(text, ">HI") {
			l.t.Errorf("after typing: %q", text[len(text)-10:])
		}
	})
	each("e5_computer_6502_video", func(l lab) {
		// find: where the picture has this colour.
		find := func(c byte) (at [][2]int) {
			v := l.view("video")
			pix, side := v["pix"].(string), v["w"].(int)
			for i := range pix {
				if pix[i] == c {
					at = append(at, [2]int{i % side, i / side})
				}
			}
			return at
		}
		one := func(c byte) [2]int {
			l.t.Helper()
			at := find(c)
			if len(at) != 1 {
				l.t.Fatalf("colour %c at %v, want one pixel", c, at)
			}
			return at[0]
		}
		l.run(0.5)
		if n := len(find('e')); n != 4*63 {
			l.t.Errorf("a frame of %d pixels", n)
		}
		if p := one('1'); p != [2]int{32, 50} {
			l.t.Errorf("the pen starts at %v", p)
		}
		// The ball: one step per frame, slantwise, and always inside.
		was := one('7')
		for i := 0; i < 150; i++ {
			l.run(1.0 / 60)
			b := one('7')
			for k := range b {
				if d := b[k] - was[k]; d < -1 || d > 1 || b[k] < 1 || b[k] > 62 {
					l.t.Fatalf("frame %d: the ball went from %v to %v", i, was, b)
				}
			}
			if b == was {
				l.t.Fatalf("frame %d: the ball stood still at %v", i, b)
			}
			was = b
		}
		// Two keys at once: up and right for half a second, 15 steps.
		l.set("gamepad", "value", 4+32)
		l.run(0.5)
		l.set("gamepad", "value", 0)
		l.run(0.05)
		p := one('1')
		if p[0]-32 != 50-p[1] || p[0] < 32+14 || p[0] > 32+16 {
			l.t.Errorf("the pen went to %v", p)
		}
		if n := len(find('5')); n < p[0]-32-1 || n > p[0]-32 { // (the ball may have been drawn over)
			l.t.Errorf("a green trail of %d pixels, the pen moved %d", n, p[0]-32)
		}
		l.set("gamepad", "value", 128)
		l.run(0.1)
		l.set("gamepad", "value", 0)
		l.run(0.3)
		if p, n := one('1'), len(find('5')); p != [2]int{32, 50} || n != 0 {
			l.t.Errorf("after Enter: the pen at %v, %d green pixels", p, n)
		}
	})
}

func digit(l lab, group string) float64 {
	gid := l.id(group)
	for _, n := range l.rt.State().Nodes {
		if n.Parent == gid && n.Type == "counter" {
			return num(l.look(n.ID)["x"].(map[string]any)["v"])
		}
	}
	return -1
}

// outs reads right-hand pins (of a group or a part) from the wires at them
// or, if nothing is wired, by measuring.
func outs(l lab, name string, pins []string) []float64 {
	l.t.Helper()
	var ps []graph.Probe
	for _, p := range pins {
		ps = append(ps, l.probe(name, p))
	}
	rs, _, err := l.rt.Measure(ps, 1e-9, time.Minute)
	if err != nil {
		l.t.Fatal(err)
	}
	out := make([]float64, len(rs))
	for i, r := range rs {
		out[i] = float64(int(r.Max + 0.5))
	}
	return out
}

// The library's files are what MakeGroup makes, and load.
func TestLibrary(t *testing.T) {
	for i, l := range Library {
		g, err := MakeGroup(i)
		if err != nil {
			t.Error(err)
			continue
		}
		data, err := os.ReadFile(filepath.Join("..", "..", "parts", l.Name+".json"))
		if err != nil {
			t.Error(err)
			continue
		}
		want, _ := json.MarshalIndent(g, "", " ")
		if string(want)+"\n" != string(data) {
			t.Errorf("parts/%s.json is old: run go run ./tools/circuits", l.Name)
		}
		open(t, g)
	}
}

// What the note of the blinker suggests: with 100 nF it is a tone, and a
// loudspeaker at the output (100 Ω in front) lets you hear it.
func TestHearIt(t *testing.T) {
	l := load(t, "a6_blinker_555")
	add := func(typ string) string {
		id, err := l.rt.AddNode(typ, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	r, sp, g := add("resistor"), add("speaker"), add("ground")
	for _, w := range []graph.Wire{{From: l.id("timer555"), Out: "out", To: r, In: "a"}, {From: r, Out: "b", To: sp, In: "a"}, {From: sp, Out: "b", To: g, In: "0V"}} {
		if err := l.rt.Connect(w); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.rt.SetParam(r, "ohms", 100); err != nil {
		t.Fatal(err)
	}
	l.set("C", "farads", 100e-9)
	// As the program does: the circuit runs in slices, the sound card
	// takes what they gave.
	l.rt.Sim().SetAudio(1, 48000)
	var sound []float32
	left, right := make([]float32, 128), make([]float32, 128)
	for i := 0; i < 375; i++ { // 1 s
		l.run(128.0 / 48000)
		l.rt.Process(nil, left, right)
		sound = append(sound, left...)
	}
	sound = sound[len(sound)/2:]
	ups, peak, mean := 0, float32(0), float32(0)
	for _, v := range sound {
		mean += v / float32(len(sound))
		peak = max(peak, v, -v)
	}
	for i := 1; i < len(sound); i++ {
		if sound[i-1] < mean && sound[i] >= mean {
			ups++
		}
	}
	t.Logf("%d swings in half a second, peak %.3f", ups, peak)
	l.want("pitch", float64(ups)*2, 138.6, 6)
	if peak < 0.01 || peak > 1 {
		t.Errorf("peak %g", peak)
	}
}

// The analog computing elements do the sums they promise.
func TestAnalogElements(t *testing.T) {
	// build wires an element's pins to voltages and returns the lab.
	build := func(t *testing.T, name string, in map[string]float32) lab {
		d, err := Make(Demo{name, func(b *B) {
			id := analogParts[name](b, "it")
			for pin, v := range in {
				b.net(b.part("supply", "", V{"volts": v}, nil)+".+", id+"."+pin)
			}
			b.net(id+".out", b.part("voltmeter", "result", nil, nil)+".+")
			b.part("ground", "", nil, nil)
		}})
		if err != nil {
			t.Fatal(err)
		}
		return open(t, d)
	}
	for _, c := range []struct {
		name string
		in   map[string]float32
		want float64
	}{
		{"Analog summer", map[string]float32{"1a": 1, "1d": 2, "10a": 0.5, "10c": -0.1}, -7},
		{"Analog inverter", map[string]float32{"in": 4}, -4},
		{"Analog coefficient", map[string]float32{"in": -6}, -3},
		{"Analog comparator", map[string]float32{"a": 2, "b": -1, ">0": 7, "<0": -5}, 7},
		{"Analog comparator", map[string]float32{"a": 1, "b": -2, ">0": 7, "<0": -5}, -5},
	} {
		l := build(t, c.name, c.in)
		l.run(0.01)
		l.want(c.name, float64(l.volts("result")[0]), c.want, 0.02)
	}
	l := build(t, "Analog integrator", map[string]float32{"1b": 1, "10a": -0.2})
	r := l.measure("result", "+", 0.5)                  // −(1 − 2) V, 9.901 a second
	l.want("integrator", r.Max-r.Min, 0.45*9.901, 0.02) // (the first tenth isn't counted)
}

func TestAnalogComputer(t *testing.T) {
	t.Run("spring", func(t *testing.T) {
		t.Parallel()
		l := load(t, "f1_analog_computer_spring")
		l.run(0.2)
		l.want("start", float64(l.volts("position over time")[0]), 8, 0.02)
		l.run(0.5)
		l.want("swings", l.measure("position over time", "A", 5).Freq, 9.901*0.6325/6.2832, 0.02) // √stiffness
	})
	// The same equations worked out with numbers give the same path.
	t.Run("lorenz", func(t *testing.T) {
		t.Parallel()
		l := load(t, "f2_analog_computer_lorenz")
		l.run(6 + 1.5)
		a, b, c := 0.0, -0.1, 0.0 // (−y is set to −1 V … of −b)
		b = 0.1
		const h = 1e-5
		for i := 0; i < 150000; i++ {
			k := h * 1e6 / (1e6 * 1e6 * 101e-9) // seconds → machine time
			a, b, c = a+k*(1.2*b-a), b+k*(2.33333*a-4.16667*a*c-0.1*b), c+k*(1.5*a*b-0.26667*c)
		}
		v := l.volts("the butterfly: x →, z ↑")
		l.want("x", float64(v[0]), 10*a, 0.3)
		l.want("z", float64(v[1]), 10*c, 0.3)
	})
}

// The sample and hold gives what was there at the last rising edge, not
// what comes in after it.
func TestSampleHold(t *testing.T) {
	d, err := Make(Demo{"sh", func(b *B) {
		id := sampleHold(b, "it")
		clk := b.part("clock", "", V{"hertz": 33e3}, nil)
		g := b.part("generator", "wave", V{"hertz": 1000, "volts": 8}, nil)
		b.net(clk+".clk", id+".clock")
		b.net(g+".+", id+".in", b.part("voltmeter", "before it", nil, nil)+".+")
		b.net(id+".out", b.part("voltmeter", "behind it", nil, nil)+".+")
		b.part("ground", "", nil, nil)
	}})
	if err != nil {
		t.Fatal(err)
	}
	l := open(t, d)
	const T = 1 / 33e3
	l.run(T/2 - 1e-7) // just before the clock rises
	for i := 0; i < 40; i++ {
		was := float64(l.volts("before it")[0])
		l.run(0.4 * T)
		early := float64(l.volts("behind it")[0])
		l.run(0.6 * T)
		if i == 0 {
			continue
		}
		l.want("soon after the edge", early, was, 0.05)
		l.want("until the next", float64(l.volts("behind it")[0]), was, 0.05)
	}
}

// Every step of the circuit is a step of the formula. (The whole path
// can't be compared: chaos makes the smallest difference grow.)
func TestHourglass(t *testing.T) {
	l := load(t, "f3_hourglass_attractor")
	const T, name = 1 / 33e3, "the hourglass: x →, before ↑"
	l.run(T/2 - 1e-7)
	at := func() (x, before float64) {
		v := l.volts(name)
		return float64(v[0]) / 10, float64(v[1]) / 10
	}
	x, p := at()
	lo, hi, off, late := 0.0, 0.0, 0.0, 0.0
	for i := 0; i < 1500; i++ {
		l.run(T)
		x1, p1 := at()
		if i > 2 {
			off = max(off, math.Abs(x1-(2*x*(0.925-2*p*p)-0.0009)))
			late = max(late, math.Abs(p1-x))
		}
		x, p = x1, p1
		lo, hi = min(lo, x), max(hi, x)
	}
	t.Logf("x from %.3f to %.3f; a step is off by at most %.5f, the memory by %.5f", lo, hi, off, late)
	if off > 0.005 || late > 0.002 {
		t.Error("the circuit doesn't follow the formula")
	}
	l.want("highest", hi, 0.81, 0.02)
	l.want("lowest", lo, -0.81, 0.02)
}

// "Look inside" in the shipped circuits: every kind of part in them opens
// where it is, and closing it leaves the circuit as it was.
func TestLookInsideDemos(t *testing.T) {
	for _, d := range All {
		t.Run(d.Name, func(t *testing.T) {
			t.Parallel()
			l := load(t, d.Name)
			seen := map[string]bool{}
			for _, n := range l.rt.Doc().Nodes {
				if !graph.Opens(n.Type) || seen[n.Type] {
					continue
				}
				wires := len(l.rt.State().Wires)
				id, err := inside.Look(l.rt, n.ID)
				if n.Type == "ram" && err != nil {
					continue // (too large, and it says so)
				}
				seen[n.Type] = true
				if err != nil {
					t.Errorf("%s: %v", n.Type, err)
					continue
				}
				if dead := l.rt.State().Dead; len(dead) > 0 {
					t.Errorf("%s: dead wires %v", n.Type, dead)
				}
				l.run(1e-6)
				if l.rt.SimState().Failing {
					t.Errorf("%s: no solution", n.Type)
				}
				if id, err = inside.Close(l.rt, id); err != nil {
					t.Errorf("%s: %v", n.Type, err)
				}
				was, _, _, _ := l.rt.Part(id)
				if was.Type != n.Type || was.Label != n.Label || was.Parent != n.Parent || was.Note != n.Note || len(l.rt.State().Wires) != wires {
					t.Errorf("%s: closed as %+v, it was %+v; %d wires, %d before", n.Type, was, n, len(l.rt.State().Wires), wires)
				}
			}
		})
	}
}

// The circuits still do what they should with parts of them open.
func TestOpenedDemosWork(t *testing.T) {
	open := func(l lab, typ string, n int) (ids []string) {
		for _, x := range l.rt.Doc().Nodes {
			if x.Type == typ && n > 0 {
				id, err := inside.Look(l.rt, x.ID)
				if err != nil {
					t.Fatal(err)
				}
				ids, n = append(ids, id), n-1
			}
		}
		if len(ids) == 0 {
			t.Fatalf("no %s", typ)
		}
		l.names = map[string]string{}
		return ids
	}
	t.Run("blinker", func(t *testing.T) {
		t.Parallel()
		l := load(t, "a6_blinker_555")
		id := open(l, "timer555", 1)[0]
		l.run(1)
		rs, _, err := l.rt.Measure([]graph.Probe{{Node: id, Port: "out:out"}}, 5, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		l.want("blinks", rs[0].Freq, 1.386, 0.05)
	})
	// The watch, with one flip-flop of its divider opened to gates, and one
	// of these to transistors.
	t.Run("watch", func(t *testing.T) {
		t.Parallel()
		l := load(t, "d2_quartz_watch")
		typ := "tff"
		for _, n := range l.rt.Doc().Nodes {
			if n.Type == "dff" {
				typ = "dff"
			}
		}
		open(l, typ, 1)
		if typ == "tff" {
			open(l, "dff", 1)
		}
		open(l, "nand", 1)
		l.run(1.2)
		s0 := num(l.view("watchmotor")["steps"])
		l.run(4)
		l.want("four seconds", num(l.view("watchmotor")["steps"])-s0, 4, 0)
	})
	t.Run("counter", func(t *testing.T) {
		t.Parallel()
		l := load(t, "d1_counter_00_to_99")
		open(l, "counter", 2)
		l.run(0.01 + 37.0/4)
		shown := func(group string) float64 { // (what the digit's decoder gets)
			gid := l.id(group)
			for _, n := range l.rt.State().Nodes {
				if n.Parent == gid && n.Type == "sevendecoder" {
					return float64(l.look(n.ID)["v"].([]float32)[0])
				}
			}
			return -1
		}
		l.want("tens", shown("tens"), 3, 0)
		l.want("ones", shown("ones"), 7, 1)
	})
}

// Flipping a switch must not wipe what the oscilloscope has drawn, and the
// numbers below it are there from the start.
func TestScopeKeepsItsPicture(t *testing.T) {
	l := load(t, "a2_capacitor")
	l.run(2)
	x := l.view("scope")
	l.want("highest after 2 s", num(x["max"]), 5*(1-math.Exp(-2)), 0.05)
	l.set("fill / empty", "to", 0)
	l.run(1.5)
	ch := l.view("scope")["ch"].([]any)[0].(map[string]any)
	pts := ch["p"].([]float32)
	if n := len(pts) / 2; n < 170 {
		t.Fatalf("%d columns left of 175", n)
	}
	l.want("1 s after the start", float64(pts[2*50]), 5*(1-math.Exp(-1)), 0.1)
	l.want("now", float64(pts[len(pts)-1]), 5*(1-math.Exp(-2))*math.Exp(-1.5), 0.05)
}
