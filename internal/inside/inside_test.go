package inside

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/Ruebennase/Deeptronics/internal/graph"
	_ "github.com/Ruebennase/Deeptronics/internal/parts"
)

type variant struct {
	typ string
	set set
	val map[string]float32
}

func (v variant) node() graph.NodeDoc {
	nd := graph.NodeDoc{ID: "n1", Type: v.typ, Settings: set{}, Params: map[string]float32{"delay": 10e-9}}
	if t, ok := graph.Lookup(v.typ); ok {
		for k, x := range t.Defaults {
			nd.Settings[k] = x
		}
	}
	for k, x := range v.set {
		nd.Settings[k] = x
	}
	for k, x := range v.val {
		nd.Params[k] = x
	}
	return nd
}
func (v variant) String() string { return fmt.Sprint(v.typ, v.set, v.val) }

// Every plan does what its part does, in all sizes that are built
// differently.
func TestDigitalPlans(t *testing.T) {
	var all []variant
	add := func(typ string, sets ...set) {
		for _, s := range append(sets, nil) {
			all = append(all, variant{typ, s, nil})
		}
	}
	for _, g := range []string{"and", "or", "nand", "nor", "xor", "xnor"} {
		add(g, set{"inputs": "3"}, set{"inputs": "8"}, set{"bits": "4"})
	}
	for _, g := range []string{"not", "buffer", "tristate"} {
		add(g, set{"bits": "5"})
	}
	for _, g := range []string{"srlatch", "dlatch", "dff", "tff", "jkff", "sevendecoder"} {
		add(g)
	}
	add("register", set{"bits": "1"}, set{"bits": "16"})
	add("shift", set{"bits": "2"})
	add("counter", set{"bits": "1"}, set{"bits": "8"})
	for _, m := range []float32{1, 6, 10, 16} {
		all = append(all, variant{"counter", nil, map[string]float32{"modulo": m}})
	}
	add("mux", set{"bits": "4"}, set{"inputs": "4"}, set{"inputs": "8", "bits": "3"}, set{"inputs": "16"})
	add("decoder", set{"bits": "1"}, set{"bits": "4"})
	add("adder", set{"bits": "1"}, set{"bits": "16"})
	add("compare", set{"bits": "1"}, set{"bits": "2"}, set{"bits": "8"})
	add("alu", set{"bits": "2"}, set{"bits": "16"})
	all = append(all, variant{"ram", set{"addr": "2", "bits": "4"}, nil}, variant{"ram", set{"addr": "4", "bits": "1"}, nil},
		variant{"ram", set{"addr": "3", "bits": "32"}, nil}, variant{"ram", set{"addr": "6", "bits": "8"}, nil}, variant{"ram", set{"addr": "10", "bits": "1"}, nil})
	add("rom", set{"addr": "2", "bits": "4", "text": "5 A F"}, set{"addr": "3", "bits": "12", "text": "123 456 789 ABC DEF"}, set{"addr": "4", "bits": "24", "text": "123456 FF00FF @E ABCDEF 1"},
		set{"addr": "6", "bits": "8", "text": "01 02 03 @1F 55 AA @3F 77"}, set{"addr": "5", "bits": "8", "language": "6502", "text": "start: LDA #$41\nSTA $20\nJMP start"})
	seen := map[string]bool{}
	for _, v := range all {
		seen[v.typ] = true
		t.Run(v.String(), func(t *testing.T) {
			t.Parallel()
			g, err := Open(v.node(), nil, 5)
			if err != nil {
				t.Fatal(err)
			}
			if d, err := Compare(g, v.node(), 5, 400); d != "" || err != nil {
				t.Error(d, err)
			}
			clean(t, g)
		})
	}
	for typ := range plans {
		if !seen[typ] && !analogPart[typ] && typ != "seven" {
			t.Errorf("%s is not tested", typ)
		}
	}
}

// clean: no loose ends in a plan.
func clean(t *testing.T, g graph.Doc) {
	t.Helper()
	rt := graph.NewRuntime(48000)
	defer rt.Close()
	if err := rt.Load(g); err != nil {
		t.Fatal(err)
	}
	if n := len(rt.State().Wires); n != len(g.Wires) {
		t.Errorf("%d wires, %d of them alive", len(g.Wires), n)
	}
	rt.Sim().Run(1000, time.Second)
	outer := map[string]bool{}
	for _, w := range g.Wires { // (what hangs on the group's own pins is wired outside)
		for _, nd := range g.Nodes {
			if nd.Type == graph.CinType && nd.ID == w.From {
				outer[w.To+"."+w.In] = true
			}
		}
	}
	byID := map[string]string{}
	st := rt.State()
	for i, nd := range st.Nodes {
		byID[nd.ID] = g.Nodes[i].ID
	}
	for _, f := range rt.Check() {
		if !outer[byID[f.Node]+"."+f.Pin] {
			t.Logf("check: %s.%s: %s", byID[f.Node], f.Pin, f.Text)
		}
	}
}

// And down to the last transistor.
func TestDownToTransistors(t *testing.T) {
	for _, c := range []struct {
		v     variant
		steps int
		vdd   float64
	}{
		{variant{"not", nil, nil}, 10, 5}, {variant{"nand", set{"inputs": "3"}, nil}, 60, 5}, {variant{"nor", set{"inputs": "3"}, nil}, 60, 1.5},
		{variant{"and", nil, nil}, 30, 5}, {variant{"xor", nil, nil}, 30, 12}, {variant{"tristate", nil, nil}, 40, 5},
		{variant{"srlatch", nil, nil}, 60, 5}, {variant{"dlatch", nil, nil}, 80, 5}, {variant{"dff", nil, nil}, 120, 5}, {variant{"dff", nil, nil}, 120, 1.5},
		{variant{"tff", nil, nil}, 80, 5}, {variant{"adder", set{"bits": "2"}, nil}, 60, 5}, {variant{"counter", set{"bits": "2"}, nil}, 60, 5},
	} {
		t.Run(fmt.Sprint(c.v, c.vdd), func(t *testing.T) {
			t.Parallel()
			g, err := Open(c.v.node(), nil, c.vdd)
			if err == nil {
				g, err = OpenAll(g, c.vdd, 9)
			}
			if err != nil {
				t.Fatal(err)
			}
			n := 0
			for _, nd := range g.Nodes {
				if nd.Type == "nmos" || nd.Type == "pmos" {
					n++
				} else if _, ok := plans[nd.Type]; ok {
					t.Errorf("a %s is left", nd.Type)
				}
			}
			start := time.Now()
			d, err := Compare(g, c.v.node(), c.vdd, c.steps)
			t.Logf("%d transistors, %v", n, time.Since(start).Round(time.Millisecond))
			if d != "" || err != nil {
				t.Error(d, err)
			}
		})
	}
}

// Compare notices when something is wrong.
func TestCompareFindsMistakes(t *testing.T) {
	for _, c := range []struct {
		is, wants string
		change    func(g *graph.Doc)
	}{
		{"nand", "and", nil}, {"dlatch", "dlatch", func(g *graph.Doc) { swapPin(g, "q", "nq") }},
		{"adder", "adder", func(g *graph.Doc) { swapPin(g, "sum", "carry") }},
		{"counter", "counter", func(g *graph.Doc) { swapPin(g, "en", "down") }},
		{"dff", "dff", func(g *graph.Doc) { swapPin(g, "set", "clr") }},
		{"tristate", "buffer", nil},
	} {
		v := variant{c.is, set{"bits": "1"}, nil}
		g, err := Open(v.node(), nil, 5)
		if err != nil {
			t.Fatal(err)
		}
		if c.change != nil {
			c.change(&g)
		}
		d, err := Compare(g, variant{c.wants, set{"bits": "1"}, nil}.node(), 5, 200)
		if d == "" && err == nil {
			t.Errorf("%s as %s: nothing noticed", c.is, c.wants)
		}
		t.Log(d, err)
	}
}
func swapPin(g *graph.Doc, a, b string) {
	for i := range g.Nodes {
		switch nd := &g.Nodes[i]; {
		case nd.Type != graph.CinType && nd.Type != graph.CoutType:
		case nd.Label == a:
			nd.Label = b
		case nd.Label == b:
			nd.Label = a
		}
	}
}

// ---- analog chips: the part and its inside in the same circuit

// bench puts part (as it is, or opened to some depth) into a circuit.
// conns: "pin=net" of the part; the others: {type, "pin=net …", values}.
type bench struct {
	t  *testing.T
	rt *graph.Runtime
}
type other struct {
	typ, conns string
	val        val
}

func newBench(t *testing.T, part graph.NodeDoc, conns string, depth int, others ...other) bench {
	t.Helper()
	p := &plan{nets: map[string]*net{}, vdd: 5, part: part}
	for _, o := range append([]other{{part.Type, conns, nil}}, others...) {
		p.addWith(o.typ, "", o.conns, nil, o.val)
	}
	for k, x := range part.Params {
		p.doc.Nodes[0].Params[k] = x
	}
	p.wire()
	if p.err != nil {
		t.Fatal(p.err)
	}
	for i := range p.doc.Nodes {
		p.doc.Nodes[i].Parent = ""
		p.doc.Nodes[i].ID = fmt.Sprint("n", i+1)
	}
	fix := func(id string) string {
		if id[0] == 'j' {
			var k int
			fmt.Sscan(id[1:], &k)
			return fmt.Sprint("n", k+1)
		}
		var k int
		fmt.Sscan(id[1:], &k)
		return fmt.Sprint("n", k+1)
	}
	for i := range p.doc.Wires {
		w := &p.doc.Wires[i]
		w.From, w.To = fix(w.From), fix(w.To)
	}
	rt := graph.NewRuntime(48000)
	t.Cleanup(rt.Close)
	if err := rt.Load(p.doc); err != nil {
		t.Fatal(err)
	}
	if depth > 0 {
		id, err := Look(rt, "n1")
		if err != nil {
			t.Fatal(err)
		}
		if depth > 1 {
			d := rt.Doc()
			d, err = OpenAll(d, 5, depth-1)
			if err != nil {
				t.Fatal(err)
			}
			if err := rt.Load(d); err != nil {
				t.Fatal(err)
			}
		}
		_ = id
	}
	return bench{t, rt}
}

// scan measures the voltmeters (in the order of the parts) over d seconds.
func (b bench) measure(d float64) (rs []result) {
	b.t.Helper()
	var ps []graph.Probe
	for _, n := range b.rt.State().Nodes {
		if n.Type == "voltmeter" {
			ps = append(ps, graph.Probe{Node: n.ID, Port: "+"})
		}
	}
	r, _, err := b.rt.Measure(ps, d, 40*time.Second)
	if err != nil {
		b.t.Fatal(err)
	}
	for _, x := range r {
		rs = append(rs, result{x.Mean, x.Min, x.Max, x.Freq})
	}
	return rs
}

type result struct{ mean, lo, hi, freq float64 }

func TestOpampInside(t *testing.T) {
	part := variant{"opamp", nil, map[string]float32{"supply +": 12, "supply -": -12, "bandwidth": 3e6, "slew": 13}}.node()
	delete(part.Params, "delay")
	for depth := 0; depth < 2; depth++ {
		// × −10, a sine.
		b := newBench(t, part, "+=0 -=m out=o", depth, other{"ground", "0V=0", nil}, other{"generator", "+=in -=0", val{"hertz": 1000, "volts": 0.5}},
			other{"resistor", "a=in b=m", val{"ohms": 10e3}}, other{"resistor", "a=m b=o", val{"ohms": 100e3}}, other{"voltmeter", "+=o", nil})
		r := b.measure(5e-3)[0]
		t.Logf("depth %d: inverting %+v", depth, r)
		if r.hi < 4.9 || r.hi > 5.1 || r.lo > -4.9 || r.lo < -5.1 {
			t.Error("gain −10")
		}
		// Follower: how exact, and how far it reaches, with a load.
		for _, v := range []float64{-10, -1, 0, 1, 10} {
			b = newBench(t, part, "+=in -=o out=o", depth, other{"ground", "0V=0", nil}, other{"supply", "+=in", val{"volts": v}},
				other{"resistor", "a=o b=0", val{"ohms": 2000}}, other{"voltmeter", "+=o", nil})
			r = b.measure(1e-3)[0]
			t.Logf("depth %d: follower %g → %.5f (ripple %.2g)", depth, v, r.mean, r.hi-r.lo)
			if d := r.mean - v; d > 0.01 || d < -0.01 || r.hi-r.lo > 1e-3 {
				t.Error("follower")
			}
		}
		// A square wave shows whether it swings, and the slew rate.
		b = newBench(t, part, "+=in -=o out=o", depth, other{"ground", "0V=0", nil}, other{"generator", "+=in -=0", val{"wave": 1, "hertz": 1e5, "volts": 2}},
			other{"capacitor", "a=o b=0", val{"farads": 50e-12}}, other{"voltmeter", "+=o", nil})
		r = b.measure(1e-4)[0]
		t.Logf("depth %d: square %+v", depth, r)
		if r.hi > 3 || r.hi < 1.9 {
			t.Error("step")
		}
		// Clipping.
		b = newBench(t, part, "+=in -=0 out=o", depth, other{"ground", "0V=0", nil}, other{"generator", "+=in -=0", val{"hertz": 100, "volts": 1}}, other{"voltmeter", "+=o", nil})
		r = b.measure(5e-2)[0]
		t.Logf("depth %d: reaches %.2f … %.2f", depth, r.lo, r.hi)
		if r.hi < 10.5 || r.lo > -10.5 {
			t.Error("reach")
		}
	}
}

func TestComparatorInside(t *testing.T) {
	part := variant{"comparator", nil, map[string]float32{"volts": 5, "dead band": 0.01}}.node()
	delete(part.Params, "delay")
	for depth := 0; depth < 2; depth++ {
		for _, ref := range []float64{-10, 0, 0.05, 3, 11} {
			for _, d := range []float64{-0.02, 0.02} {
				b := newBench(t, part, "+=a -=b out=o", depth, other{"ground", "0V=0", nil}, other{"supply", "+=a", val{"volts": ref + d}}, other{"supply", "+=b", val{"volts": ref}},
					other{"resistor", "a=o b=0", val{"ohms": 10e3}}, other{"voltmeter", "+=o", nil})
				r := b.measure(1e-3)[0]
				if high := r.mean > 4.9; high != (d > 0) || !high && r.mean > 0.1 {
					t.Errorf("depth %d: %g against %g gives %+v", depth, ref+d, ref, r)
				}
			}
		}
	}
}

func Test555Inside(t *testing.T) {
	part := variant{"timer555", nil, nil}.node()
	delete(part.Params, "delay")
	for _, vcc := range []float64{5, 9, 15} {
		for depth := 0; depth < 6; depth++ {
			if depth > 2 && vcc != 9 {
				continue
			}
			// The blinker: 1.44/((R1 + 2·R2)·C)
			b := newBench(t, part, "vcc=v reset=v thres=c trig=c gnd=0 out=o disch=d", depth, other{"ground", "0V=0", nil}, other{"battery", "+=v -=0", val{"volts": vcc}},
				other{"resistor", "a=v b=d", val{"ohms": 1e3}}, other{"resistor", "a=d b=c", val{"ohms": 10e3}}, other{"capacitor", "a=c b=0", val{"farads": 100e-9}},
				other{"resistor", "a=o b=0", val{"ohms": 1000}}, other{"voltmeter", "+=o", nil}, other{"voltmeter", "+=c", nil})
			start := time.Now()
			rs := b.measure(10e-3)
			want := 1.4427 / (21e3 * 100e-9)
			t.Logf("%g V, depth %d: %.1f Hz (formula %.1f), out %.2f…%.2f, C %.2f…%.2f, %v", vcc, depth, rs[0].freq, want, rs[0].lo, rs[0].hi, rs[1].lo, rs[1].hi, time.Since(start).Round(time.Millisecond))
			if f := rs[0].freq / want; f < 0.98 || f > 1.02 || rs[0].hi < 0.9*vcc || rs[0].lo > 0.3 || rs[0].lo < -1 {
				t.Error("blinker")
			}
		}
	}
	// reset at 0 V stops it.
	for depth := 0; depth < 2; depth++ {
		b := newBench(t, part, "vcc=v thres=c trig=c gnd=0 reset=0 out=o", depth, other{"ground", "0V=0", nil}, other{"battery", "+=v -=0", nil}, other{"resistor", "a=v b=c", nil}, other{"resistor", "a=c b=0", val{"ohms": 1}}, other{"voltmeter", "+=o", nil})
		if r := b.measure(1e-3)[0]; r.hi > 0.1 {
			t.Errorf("reset: %+v", r)
		}
	}
}

// The memories open again and again, down to cells and transistors, and
// still hold the same.
func TestMemoriesAllTheWay(t *testing.T) {
	for _, v := range []variant{{"rom", set{"addr": "5", "bits": "8", "text": "01 02 04 08 10 20 40 80 @10 FF 81 @1F A5"}, nil}, {"ram", set{"addr": "5", "bits": "4"}, nil}} {
		t.Run(v.typ, func(t *testing.T) {
			t.Parallel()
			g, err := Open(v.node(), nil, 5)
			for l := 0; l < 3 && err == nil; l++ { // (only the memories: all the gates would take too long)
				g, err = openOnly(g, v.typ)
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, nd := range g.Nodes {
				if nd.Type == v.typ {
					t.Errorf("a %s is left", v.typ)
				}
			}
			if d, err := Compare(g, v.node(), 5, 300); d != "" || err != nil {
				t.Error(d, err)
			}
		})
	}
}
func openOnly(g graph.Doc, typ string) (graph.Doc, error) {
	return openLevels(g, 5, 1, func(nd graph.NodeDoc) bool { return nd.Type == typ })
}

func TestSevenInside(t *testing.T) {
	part := variant{"seven", nil, nil}.node()
	delete(part.Params, "delay")
	b := newBench(t, part, "a=h b=l c=h d=l e=h f=l g=h", 1, other{"ground", "0V=0", nil}, other{"input", "y=h", val{"value": 1}}, other{"input", "y=l", val{"value": 0}})
	b.rt.Sim().Run(1e9, 10*time.Second)
	n := 0
	for _, nd := range b.rt.State().Nodes {
		if nd.Type != "led" {
			continue
		}
		n++
		look := fmt.Sprint(b.rt.Look(map[string]bool{nd.ID: true}).Nodes[nd.ID])
		t.Log(nd.Label, look)
	}
	if n != 7 {
		t.Errorf("%d bars", n)
	}
}

func TestSwitchInside(t *testing.T) {
	for _, c := range []struct{ ohms, th, closed float32 }{{85, 2, 0}, {200, 0.75, 0}, {85, 2, 1}, {5, -1, 0}} {
		part := variant{"analogswitch", nil, map[string]float32{"ohms": c.ohms, "threshold": c.th, "closed": c.closed}}.node()
		delete(part.Params, "delay")
		for depth := 0; depth < 2; depth++ {
			for _, on := range []float32{c.th - 0.2, c.th + 0.2} {
				for _, v := range []float64{-10, -3, 0.5, 5, 10} {
					// as a divider with a resistor of its own size
					b := newBench(t, part, "a=in b=o on=ctl", depth, other{"ground", "0V=0", nil}, other{"supply", "+=in", val{"volts": v}}, other{"supply", "+=ctl", val{"volts": float64(on)}},
						other{"resistor", "a=o b=0", val{"ohms": 10 * float64(c.ohms)}}, other{"voltmeter", "+=o", nil})
					r, want := b.measure(1e-3)[0], 0.0
					if (on > c.th) != (c.closed == 1) {
						want = v * 10 / 11
					}
					if d := r.mean - want; d > 0.02 || d < -0.02 {
						t.Errorf("%+v depth %d, control %g: %g V gives %.4f, want %.4f", c, depth, on, v, r.mean, want)
					}
				}
			}
		}
	}
}

func TestCrystalInside(t *testing.T) {
	// The oscillator of a7: it settles at the pitch the crystal has with
	// the capacitors around it, whether closed or open.
	fet := val{"threshold": 0.8, "gain": 1e-5, "gate": 1e-13}
	for _, hz := range []float32{32768, 60000} {
		t.Run(fmt.Sprint(hz), func(t *testing.T) {
			t.Parallel()
			part := variant{"crystal", nil, map[string]float32{"hertz": hz, "quality": 20000, "motion": 3e-15, "plates": 1.5e-12}}.node()
			delete(part.Params, "delay")
			want := float64(hz) * (1 + 3e-15/2/(1.5e-12+6e-12)) // (the capacitors pull it up a little)
			var was result
			for depth := 0; depth < 2; depth++ {
				b := newBench(t, part, "a=x b=g", depth, other{"ground", "0V=0", nil}, other{"supply", "+=v", val{"volts": 3}},
					other{"pmos", "g=g d=o s=v", fet}, other{"nmos", "g=g d=o s=0", fet}, other{"resistor", "a=o b=g", val{"ohms": 10e6}}, other{"resistor", "a=o b=x", val{"ohms": 330e3}},
					other{"capacitor", "a=x b=0", val{"farads": 12e-12}}, other{"capacitor", "a=g b=0", val{"farads": 12e-12}}, other{"voltmeter", "+=g", nil})
				b.measure(0.6)
				start := time.Now()
				r := b.measure(0.05)[0]
				t.Logf("depth %d: %.2f Hz (formula %.2f), %.3f … %.3f V, %v", depth, r.freq, want, r.lo, r.hi, time.Since(start).Round(time.Millisecond))
				if math.Abs(r.freq/want-1) > 6e-5 || depth == 1 && math.Abs(r.freq/was.freq-1) > 3e-6 {
					t.Error("pitch")
				}
				if depth == 0 {
					was = r
				} else if math.Abs((r.hi-r.lo)/(was.hi-was.lo)-1) > 0.03 {
					t.Error("strength")
				}
			}
		})
	}
}

func TestMultiplierInside(t *testing.T) {
	for _, c := range []struct{ unit, limit float32 }{{10, 11}, {1, 5}} {
		part := variant{"multiplier", nil, map[string]float32{"unit": c.unit, "limit": c.limit, "bandwidth": 1e6}}.node()
		delete(part.Params, "delay")
		worst := 0.0
		for _, x := range []float64{-10, -6, -2, 0, 3, 7, 10} {
			for _, y := range []float64{-10, -5, 0, 4, 10} {
				x, y := x, y
				if c.unit == 1 {
					x, y = x/5, y/5
				}
				b := newBench(t, part, "X=x Y=y out=o", 1, other{"ground", "0V=0", nil}, other{"supply", "+=x", val{"volts": x}}, other{"supply", "+=y", val{"volts": y}},
					other{"resistor", "a=o b=0", val{"ohms": 10e3}}, other{"voltmeter", "+=o", nil})
				b.measure(1e-4)
				r := b.measure(1e-4)[0]
				d := r.mean - x*y/float64(c.unit)
				worst = max(worst, math.Abs(d))
			}
		}
		if worst > 0.004*10 {
			t.Errorf("unit %g: off by up to %.3f V", c.unit, worst)
		}
		t.Logf("unit %g: off by up to %.3f V", c.unit, worst)
		for depth := 0; depth < 2; depth++ { // how much is left of a fast wave
			b := newBench(t, part, "X=x Y=y out=o", depth, other{"ground", "0V=0", nil}, other{"generator", "+=x -=0", val{"hertz": 1e6, "volts": 1}}, other{"supply", "+=y", val{"volts": float64(min(c.unit, 10))}},
				other{"resistor", "a=o b=0", val{"ohms": 10e3}}, other{"voltmeter", "+=o", nil})
			b.measure(1e-5)
			t.Logf("depth %d at 1 MHz: %+v", depth, b.measure(1e-5)[0])
		}
	}
}
