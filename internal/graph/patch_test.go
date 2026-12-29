package graph_test

import (
	"math"
	"testing"

	"github.com/Ruebennase/Deeptronics/internal/circuit"
	"github.com/Ruebennase/Deeptronics/internal/graph"
	_ "github.com/Ruebennase/Deeptronics/internal/parts"
)

type kit struct {
	t *testing.T
	*graph.Runtime
}

func newKit(t *testing.T) kit {
	r := graph.NewRuntime(48000)
	t.Cleanup(r.Close)
	return kit{t, r}
}
func (k kit) add(typ string, vals map[string]float32, set map[string]string) string {
	k.t.Helper()
	id, err := k.AddNodeWith(typ, "", 0, 0, set)
	if err != nil {
		k.t.Fatal(err)
	}
	for n, v := range vals {
		k.ok(k.SetParam(id, n, v))
	}
	return id
}
func (k kit) ok(err error) {
	k.t.Helper()
	if err != nil {
		k.t.Fatal(err)
	}
}
func (k kit) wire(a, out, b, in string) {
	k.t.Helper()
	k.ok(k.Connect(graph.Wire{From: a, Out: out, To: b, In: in}))
}
func (k kit) run(d float64) { k.Sim().Run(circuit.FromSeconds(d), 0) }

// amps: the current of the wire into pin b.in.
func (k kit) look(b, in string) graph.WireView {
	k.t.Helper()
	st, l := k.State(), k.Look(nil)
	if len(l.Wires) != len(st.Wires) {
		k.t.Fatalf("%d wires seen, %d in the patch", len(l.Wires), len(st.Wires))
	}
	for i, w := range st.Wires {
		if w.To == b && w.In == in {
			return l.Wires[i]
		}
	}
	k.t.Fatalf("no wire into %s.%s", b, in)
	return graph.WireView{}
}
func (k kit) near(what string, got, want float64) {
	k.t.Helper()
	if math.Abs(got-want) > 0.02*math.Abs(want)+1e-6 {
		k.t.Errorf("%s: %g, want %g", what, got, want)
	}
}

// An LED with its resistor: voltages and currents on every wire, also
// after part of it went into a group, came out again, and after undo.
func TestLEDThroughEverything(t *testing.T) {
	k := newKit(t)
	bat := k.add("battery", map[string]float32{"volts": 9, "inner": 0.001}, nil)
	r := k.add("resistor", map[string]float32{"ohms": 720}, nil)
	led := k.add("led", nil, nil)
	g := k.add("ground", nil, nil)
	k.wire(bat, "+", r, "a")
	k.wire(r, "b", led, "a")
	k.wire(led, "k", g, "0V")
	k.ok(k.Join(graph.PortEnd{Node: bat, Port: "-"}, graph.PortEnd{Node: g, Port: "0V"})) // left pin to left pin
	check := func(when string) {
		t.Helper()
		k.run(0.001)
		k.near(when+": battery wire", float64(k.look(r, "a").V), 9)
		k.near(when+": battery current", float64(k.look(r, "a").A), 0.01)
		// (All of it goes straight back to the battery, none to ground.)
		k.near(when+": return current", float64(k.look(bat, "-").A), 0.01)
		k.near(when+": to ground", float64(k.look(g, "0V").A), 0)
		k.near(when+": LED voltage", float64(k.look(led, "a").V), 1.8)
	}
	check("flat")
	// A left pin joined to a left pin that is already wired: no junction.
	if n := len(k.State().Nodes); n != 4 {
		t.Errorf("%d parts, want 4", n)
	}
	cid, err := k.Group([]string{r, led})
	k.ok(err)
	_, err = k.DeclarePorts(cid)
	k.ok(err)
	k.run(0.001)
	k.near("grouped: current into the group", float64(k.look(r, "a").A), 0.01)
	k.near("grouped: LED", float64(k.look(led, "a").V), 1.8)
	st, l := k.State(), k.Look(nil)
	for i, w := range st.Wires {
		if w.To == cid || w.From == cid {
			if w.To != g {
				k.near("wire at the group", float64(l.Wires[i].A), 0.01)
			}
		}
	}
	k.ok(k.Ungroup(cid))
	check("ungrouped")
	k.Checkpoint("delete", "")
	k.ok(k.RemoveNode(r))
	k.run(0.001)
	_, err = k.Undo()
	k.ok(err)
	check("undone")
}

// Two left pins with nothing across get a junction dot.
func TestJoinMakesAJunction(t *testing.T) {
	k := newKit(t)
	a, b := k.add("resistor", nil, nil), k.add("capacitor", nil, nil)
	k.ok(k.Join(graph.PortEnd{Node: a, Port: "a"}, graph.PortEnd{Node: b, Port: "a"}))
	k.ok(k.Join(graph.PortEnd{Node: a, Port: "out:b"}, graph.PortEnd{Node: b, Port: "out:b"}))
	n := 0
	for _, nd := range k.State().Nodes {
		if nd.Type == graph.JunctionType {
			n++
		}
	}
	if n != 2 || len(k.State().Wires) != 4 {
		t.Fatalf("%d junctions, %d wires", n, len(k.State().Wires))
	}
	if k.Join(graph.PortEnd{Node: a, Port: "a"}, graph.PortEnd{Node: a, Port: "a"}) == nil {
		t.Error("a pin can't be joined with itself")
	}
}

// A junction is one point: a wire from its right dot to another right pin
// needs no second junction. Without wires it goes with a layout.
func TestJunctionIsOnePoint(t *testing.T) {
	k := newKit(t)
	j, a, b := k.add(graph.JunctionType, nil, nil), k.add("resistor", nil, nil), k.add("resistor", nil, nil)
	k.ok(k.Join(graph.PortEnd{Node: j, Port: "out:b"}, graph.PortEnd{Node: a, Port: "out:b"}))
	k.ok(k.Join(graph.PortEnd{Node: b, Port: "a"}, graph.PortEnd{Node: j, Port: "a"}))
	st := k.State()
	if len(st.Nodes) != 3 || len(st.Wires) != 2 {
		t.Fatalf("%d parts, %d wires, want 3 and 2: %v", len(st.Nodes), len(st.Wires), st.Wires)
	}
	if k.Join(graph.PortEnd{Node: j, Port: "a"}, graph.PortEnd{Node: j, Port: "a"}) == nil {
		t.Error("a junction can't be joined with itself")
	}
	lone := k.add(graph.JunctionType, nil, nil)
	k.ok(k.RemoveLone([]string{lone, j, a}))
	if n := len(k.State().Nodes); n != 3 {
		t.Errorf("%d parts, want 3: only the lone junction goes", n)
	}
}

// Voltages stay harmless, whoever sets them.
func TestVoltsHaveALimit(t *testing.T) {
	k := newKit(t)
	volts := func(id string) float32 {
		for _, nd := range k.Doc().Nodes {
			if nd.ID == id {
				return nd.Params["volts"]
			}
		}
		return -1
	}
	b := k.add("battery", map[string]float32{"volts": 230}, nil)
	if v := volts(b); v != 30 {
		t.Errorf("set: %g V", v)
	}
	k.ok(k.Load(graph.Doc{Nodes: []graph.NodeDoc{{ID: "n1", Type: "supply", Params: map[string]float32{"volts": -325}}}}))
	if v := volts("n1"); v != -30 {
		t.Errorf("loaded: %g V", v)
	}
}

// A group pin that joins several parts keeps joining them when the group
// is unpacked.
func TestUngroupKeepsTheNet(t *testing.T) {
	k := newKit(t)
	v := k.add("supply", map[string]float32{"volts": 6}, nil)
	r1, r2 := k.add("resistor", nil, nil), k.add("resistor", nil, nil)
	g := k.add("ground", nil, nil)
	cid, err := k.Group([]string{r1, r2, g})
	k.ok(err)
	p, err := k.AddPort(cid, "in", &graph.PortEnd{Node: r1, Port: "a"}, nil, 0, 0)
	k.ok(err)
	k.wire(p, "out", r2, "a")
	k.wire(r1, "b", g, "0V")
	k.wire(r2, "b", g, "0V")
	k.run(1e-3)
	k.ok(k.Ungroup(cid)) // nothing outside: r1.a and r2.a must stay joined
	k.wire(v, "+", r1, "a")
	k.run(1e-3)
	k.near("current of the second resistor", float64(k.look(g, "0V").A), 0.006)
	var sum float64
	st, l := k.State(), k.Look(nil)
	for i, w := range st.Wires {
		if w.To == g {
			sum += float64(l.Wires[i].A)
		}
	}
	k.near("both", sum, 0.012)
}

// Buses only fit pins of the same width; group pins take the width of
// their first wire.
func TestWidths(t *testing.T) {
	k := newKit(t)
	in := k.add("input", map[string]float32{"value": 0xa5}, map[string]string{"bits": "8"})
	not := k.add("not", nil, nil)
	if k.Connect(graph.Wire{From: in, Out: "y", To: not, In: "a"}) == nil {
		t.Fatal("8 bits into 1 accepted")
	}
	k.ok(k.Configure(not, map[string]string{"bits": "8"}))
	k.wire(in, "y", not, "a")
	show := k.add("hexdisplay", nil, map[string]string{"bits": "8"})
	k.wire(not, "y", show, "a")
	cid, err := k.Group([]string{not})
	k.ok(err)
	_, err = k.DeclarePorts(cid)
	k.ok(err)
	k.run(1e-6)
	if v := k.look(show, "a"); v.V != 0x5a {
		t.Errorf("NOT 0xa5 = %#x", int(v.V))
	}
	k.ok(k.Configure(in, map[string]string{"bits": "4"}))
	if d := k.State().Dead; len(d) != 1 || d[0].Why != "kind" {
		t.Errorf("dead wires: %+v", d)
	}
	k.ok(k.Configure(in, map[string]string{"bits": "8"}))
	if d := k.State().Dead; len(d) != 0 {
		t.Errorf("still dead: %+v", d)
	}
}

// Rewiring a running circuit keeps what the other parts remember, and
// labels join without a wire.
func TestStateSurvivesEdits(t *testing.T) {
	k := newKit(t)
	ck := k.add("clock", map[string]float32{"hertz": 1000}, nil)
	l1 := k.add("label", nil, map[string]string{"name": "beat"})
	l2 := k.add("label", nil, map[string]string{"name": "beat"})
	cnt := k.add("counter", nil, map[string]string{"bits": "8"})
	k.wire(ck, "clk", l1, "a")
	k.wire(l2, "b", cnt, "clk")
	k.run(0.0101)
	show := k.add("hexdisplay", nil, map[string]string{"bits": "8"})
	k.wire(cnt, "q", show, "a")
	k.run(0.01)
	if v := k.look(show, "a").V; v < 20 || v > 21 {
		t.Errorf("counted %v, want 20", v)
	}
	// A switch flipped is not an undo step.
	sw := k.add("switch", nil, nil)
	k.Checkpoint("a", "")
	k.ok(k.SetParam(sw, "closed", 1))
	k.Checkpoint("b", "")
	k.ok(k.SetLabel(sw, "S1"))
	_, err := k.Undo()
	k.ok(err)
	if v := k.Doc().Nodes; v[len(v)-1].Params["closed"] != 1 {
		t.Error("undo flipped the switch back")
	}
}
