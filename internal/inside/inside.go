// Package inside knows what is in a part: for each one a plan that builds
// the same thing from simpler parts, one level down. A counter opens into
// flip-flops and gates, a flip-flop into gates, a gate into transistors.
//
// A plan is a function that adds parts and names the nets their pins are
// on. Nets with the name of one of the part's pins lead outside. Compare
// (compare.go) checks a plan against the part; the tests do it for all.
package inside

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/Ruebennase/Deeptronics/internal/graph"
)

// plan is a part being opened: the group that takes its place.
type plan struct {
	part  graph.NodeDoc
	bits  int
	wires map[string]bool // the pins that have one (nil: all)
	vdd   float64
	delay float64 // of the parts inside, set by speed
	doc   graph.Doc
	nets  map[string]*net
	order []string // the nets as they came up
	err   error
}

// net: the pins on it, by the side of the card they are on. Wires run
// from a right pin to a left one.
type net struct{ left, right []graph.PortEnd }

// opener: a part's plan. ones are pins that count as 1 with nothing
// wired to them.
type opener struct {
	build func(p *plan)
	note  string
	ones  string
	// can says why a part with these settings can't be opened ("": it can).
	can func(nd graph.NodeDoc) string
}

const root = "g"

// Open makes the inside of a part as a group with the same pins. wired
// says which pins have a wire: the others get a resistor to 0 or 1, as on
// a real board (nil: all are wired).
func Open(nd graph.NodeDoc, wired map[string]bool, vdd float64) (graph.Doc, error) {
	o, ok := plans[nd.Type]
	if !ok {
		return graph.Doc{}, fmt.Errorf("there is no plan for the inside of this part (%s)", nd.Type)
	}
	if o.can != nil {
		if why := o.can(nd); why != "" {
			return graph.Doc{}, fmt.Errorf("%s", why)
		}
	}
	in, out, err := graph.TypePortsWith(nd.Type, nd.Settings)
	if err != nil {
		return graph.Doc{}, err
	}
	title := nd.Label
	if t, ok := graph.Lookup(nd.Type); ok && title == "" {
		title = t.Title
	}
	p := &plan{part: nd, vdd: vdd, wires: wired, nets: map[string]*net{}, bits: 1}
	if n, err := strconv.Atoi(nd.Settings["bits"]); err == nil {
		p.bits = min(max(n, 1), 32)
	}
	p.speed(3)
	p.doc.Nodes = []graph.NodeDoc{{ID: root, Type: graph.ClusterType, Label: title, Note: strings.TrimSpace(o.note),
		Closed: &graph.ClosedPart{Type: nd.Type, Label: nd.Label, Note: nd.Note, OnCard: nd.OnCard, Params: nd.Params, Settings: nd.Settings}}}
	port := func(typ, pin string, q graph.Port) string {
		id := fmt.Sprint(typ, len(p.doc.Nodes))
		p.doc.Nodes = append(p.doc.Nodes, graph.NodeDoc{ID: id, Type: typ, Label: q.Name, Parent: root, Y: float64(120 * len(p.doc.Nodes)),
			Settings: map[string]string{"kind": q.KindName()}})
		p.on(q.Name, graph.PortEnd{Node: id, Port: pin}, typ == graph.CinType)
		return id
	}
	ones := strings.Fields(o.ones)
	for _, q := range in {
		if q.Kind != graph.Pin {
			continue
		}
		port(graph.CinType, "out", q)
		switch bits := strconv.Itoa(q.Width()); {
		case slices.Contains(ones, q.Name):
			p.addWith("pullup", "", "y="+q.Name, set{"bits": bits}, nil)
		case wired != nil && !wired[q.Name] && !analogPart[nd.Type]:
			p.addWith("pulldown", "", "y="+q.Name, set{"bits": bits}, nil)
		}
	}
	for _, q := range out {
		port(graph.CoutType, "in", q)
	}
	o.build(p)
	p.wire()
	return p.doc, p.err
}

type set = map[string]string
type val = map[string]float64

func (p *plan) wired(pin string) bool { return p.wires == nil || p.wires[pin] }

func (p *plan) fail(err error) {
	if p.err == nil {
		p.err = err
	}
}

// speed sets the delay of the parts inside to a share of the part's own,
// so that the way through all of them takes about as long.
func (p *plan) speed(share float64) {
	d := float64(p.part.Params["delay"])
	if d <= 0 {
		d = 10e-9
	}
	p.delay = max(d/share, 1e-9)
}

func (p *plan) on(name string, e graph.PortEnd, right bool) {
	n := p.nets[name]
	if n == nil {
		n = &net{}
		p.nets[name] = n
		p.order = append(p.order, name)
	}
	if right {
		n.right = append(n.right, e)
	} else {
		n.left = append(n.left, e)
	}
}

// add puts in a part. conns says which net each pin is on: "a=x b=y y=z".
// It has as many bits as given (0: no such setting).
func (p *plan) add(typ, label, conns string, bits int) {
	s := set{}
	if bits > 0 {
		s["bits"] = strconv.Itoa(bits)
	}
	p.addWith(typ, label, conns, s, nil)
}

// quick: a part with another share of the delay (a race someone must win).
func (p *plan) quick(typ, label, conns string, share float64) {
	p.addWith(typ, label, conns, nil, val{"delay": max(p.delay*share, 1e-9*share)})
}

func (p *plan) addWith(typ, label, conns string, s set, v val) {
	in, out, err := graph.TypePortsWith(typ, s)
	if err != nil {
		p.fail(err)
		return
	}
	nd := graph.NodeDoc{ID: "p" + strconv.Itoa(len(p.doc.Nodes)), Type: typ, Label: label, Parent: root,
		X: 300, Y: float64(120 * len(p.doc.Nodes)), Settings: s, Params: map[string]float32{}}
	has := func(ps []graph.Port, name string) bool {
		return slices.ContainsFunc(ps, func(q graph.Port) bool { return q.Name == name })
	}
	if has(in, "delay") {
		nd.Params["delay"] = float32(p.delay)
	}
	for k, x := range v {
		nd.Params[k] = float32(x)
	}
	p.doc.Nodes = append(p.doc.Nodes, nd)
	for _, c := range strings.Fields(conns) {
		pin, name, _ := strings.Cut(c, "=")
		right := has(out, pin)
		if !right && !has(in, pin) {
			p.fail(fmt.Errorf("%s has no pin %q", typ, pin))
			continue
		}
		p.on(name, graph.PortEnd{Node: nd.ID, Port: pin}, right)
	}
}

// wire turns the nets into wires.
func (p *plan) wire() {
	to := func(r, l graph.PortEnd) {
		p.doc.Wires = append(p.doc.Wires, graph.Wire{From: r.Node, Out: r.Port, To: l.Node, In: l.Port})
	}
	for _, name := range p.order {
		n := p.nets[name]
		if len(n.left)+len(n.right) < 2 {
			continue
		}
		if len(n.left) == 0 || len(n.right) == 0 { // all on one side: a dot between them
			id := "j" + strconv.Itoa(len(p.doc.Nodes))
			p.doc.Nodes = append(p.doc.Nodes, graph.NodeDoc{ID: id, Type: graph.JunctionType, Parent: root, X: 300, Y: float64(120 * len(p.doc.Nodes)),
				Settings: set{"bits": strconv.Itoa(p.width(append(n.left, n.right...)[0]))}})
			if len(n.left) == 0 {
				n.left = []graph.PortEnd{{Node: id, Port: "a"}}
			} else {
				n.right = []graph.PortEnd{{Node: id, Port: "b"}}
			}
		}
		for _, l := range n.left {
			to(n.right[0], l)
		}
		for _, r := range n.right[1:] {
			to(r, n.left[0])
		}
	}
}

func (p *plan) width(e graph.PortEnd) int {
	for _, nd := range p.doc.Nodes {
		if nd.ID != e.Node {
			continue
		}
		in, out, _ := graph.TypePortsWith(nd.Type, nd.Settings)
		for _, q := range append(in, out...) {
			if q.Name == e.Port {
				return q.Width()
			}
		}
	}
	return 1
}

// ---- buses

// bit is the net of bit i of a bus of n bits (of one: the bus itself).
func bit(bus string, i, n int) string {
	if n == 1 {
		return bus
	}
	return bus + "." + strconv.Itoa(i)
}

// split takes a bus apart into the nets bit(bus, i, n); join puts them
// together.
func (p *plan) split(bus string, n int) { p.bundle("split", bus, n) }
func (p *plan) join(bus string, n int)  { p.bundle("join", bus, n) }
func (p *plan) bundle(typ, bus string, n int) {
	if n == 1 {
		return
	}
	c := "bus=" + bus
	for i := 0; i < n; i++ {
		c += fmt.Sprintf(" %d=%s", i, bit(bus, i, n))
	}
	p.addWith(typ, "", c, set{"bits": strconv.Itoa(n), "each": "1"}, nil)
}

// spread makes a bus whose n bits are all the net from.
func (p *plan) spread(from, bus string, n int) {
	if n == 1 {
		p.add("junction", "", "a="+from+" b="+bus, 1)
		return
	}
	c := "bus=" + bus
	for i := 0; i < n; i++ {
		c += fmt.Sprintf(" %d=%s", i, from)
	}
	p.addWith("join", "", c, set{"bits": strconv.Itoa(n), "each": "1"}, nil)
}

// gate adds one with the input nets given in a row: gate("nand", "q", "a", "b").
func (p *plan) gate(typ, out string, in ...string) { p.gates(typ, 1, out, in...) }
func (p *plan) gates(typ string, bits int, out string, in ...string) {
	p.addWith(typ, "", pins(out, in), gateSet(typ, len(in), bits), nil)
}
func gateSet(typ string, inputs, bits int) set {
	s := set{"bits": strconv.Itoa(bits)}
	if typ != "not" && typ != "buffer" {
		s["inputs"] = strconv.Itoa(inputs)
	}
	return s
}
func pins(out string, in []string) string {
	c := "y=" + out
	for i, n := range in {
		c += fmt.Sprintf(" %c=%s", 'a'+i, n)
	}
	return c
}

// choose: out is b where sel is 1, else a (n bits).
func (p *plan) choose(label, sel, a, b, out string, n int) {
	p.addWith("mux", label, fmt.Sprintf("0=%s 1=%s sel=%s y=%s", a, b, sel, out), set{"inputs": "2", "bits": strconv.Itoa(n)}, nil)
}

// number is a constant of n bits.
func (p *plan) number(label, out string, v uint32, n int) {
	p.addWith("input", label, "y="+out, set{"bits": strconv.Itoa(n)}, val{"value": float64(v)})
}

// ---- transistors

// The transistors of a gate: as large as a chip needs to light an LED,
// their threshold low enough for the logic voltage.
func (p *plan) mos() val {
	return val{"threshold": math.Min(1.5, 0.3*p.vdd), "gain": 0.02, "gate": 5e-12}
}
func (p *plan) nmos(label, g, d, s string) {
	p.addWith("nmos", label, fmt.Sprintf("g=%s d=%s s=%s", g, d, s), nil, p.mos())
}
func (p *plan) pmos(label, g, d, s string) {
	p.addWith("pmos", label, fmt.Sprintf("g=%s d=%s s=%s", g, d, s), nil, p.mos())
}

// ground gives a net the 0 V symbol; plus the logic voltage.
func (p *plan) ground(net string) { p.addWith("ground", "", "0V="+net, nil, nil) }
func (p *plan) plus(net string) {
	p.addWith("supply", graph.LogicSupply, "+="+net, nil, val{"volts": p.vdd})
}

// ---- in the patch

// Look opens a part of the running patch.
func Look(r *graph.Runtime, id string) (string, error) {
	nd, wired, vdd, err := r.Part(id)
	if err != nil {
		return "", err
	}
	if nd.Type == graph.ClusterType {
		return "", fmt.Errorf("this is a group already: zoom in to see its inside")
	}
	d, err := Open(nd, wired, vdd)
	if err != nil {
		return "", err
	}
	return r.Replace(id, d)
}

// Close puts the simple part back in the place of a group made by Look.
func Close(r *graph.Runtime, id string) (string, error) {
	nd, _, _, err := r.Part(id)
	if err != nil {
		return "", err
	}
	c := nd.Closed
	if c == nil {
		return "", fmt.Errorf("this was not opened from a part")
	}
	return r.Replace(id, graph.Doc{Nodes: []graph.NodeDoc{{ID: "p", Type: c.Type, Label: c.Label, Note: c.Note, OnCard: c.OnCard, Params: c.Params, Settings: c.Settings}}})
}

func init() {
	for t := range plans {
		graph.CanOpen(t)
	}
}
