// Package demos builds the circuits that come with Deeptronics (the
// folder circuits/, written by tools/circuits). They are made by program
// so that a chip of a hundred gates is made of the same few functions its
// groups show, and so tests can check that each one does what its note says.
package demos

import (
	"fmt"
	"strings"

	"github.com/Ruebennase/Deeptronics/internal/graph"
	_ "github.com/Ruebennase/Deeptronics/internal/parts"
)

// V are a part's values, S its choices and texts.
type V map[string]float32
type S map[string]string

// Demo is one circuit.
type Demo struct {
	Name  string
	Build func(b *B)
}

// B builds a circuit. Errors stop it: the first one is kept.
type B struct {
	rt     *graph.Runtime
	parent string // the group parts go into
	y      map[string]float64
	Err    error
}

func (b *B) try(what string, err error) {
	if err != nil && b.Err == nil {
		b.Err = fmt.Errorf("%s: %w", what, err)
	}
}

// Make builds a demo's document.
func Make(d Demo) (graph.Doc, error) {
	b := &B{rt: graph.NewRuntime(48000), y: map[string]float64{}}
	defer b.rt.Close()
	d.Build(b)
	doc := b.rt.Doc()
	doc.Name = d.Name
	return doc, b.Err
}

// part adds a part (kind "resistor"), named label if not "", and returns
// its id.
func (b *B) part(kind, label string, v V, s S) string {
	b.y[b.parent] += 120
	id, err := b.rt.AddNodeWith(kind, b.parent, 0, b.y[b.parent], s)
	b.try(kind+" "+label, err)
	for n, x := range v {
		b.try(kind+"."+n, b.rt.SetParam(id, n, x))
	}
	if label != "" {
		b.try("label", b.rt.SetLabel(id, label))
	}
	return id
}

// note adds a card with text; tell writes a note on a part.
func (b *B) note(text string)     { b.tell(b.part("note", "", nil, nil), text) }
func (b *B) tell(id, text string) { b.try("note", b.rt.SetNote(id, strings.TrimSpace(text))) }

// group makes a group and builds its inside.
func (b *B) group(label, note string, inside func()) string {
	id := b.part("cluster", label, nil, nil)
	if note != "" {
		b.tell(id, note)
	}
	was := b.parent
	b.parent = id
	inside()
	b.parent = was
	return id
}

// in and out make a pin of the group being built, left or right, wired to
// the pins inside ("id.pin").
func (b *B) in(name string, inside ...string) string {
	id := b.part("cin", name, nil, nil)
	for _, p := range inside {
		n, pin := cut(p)
		if b.right(n, pin) {
			b.try("pin "+name, b.rt.Join(graph.PortEnd{Node: id, Port: "out:out"}, graph.PortEnd{Node: n, Port: "out:" + pin}))
			continue
		}
		b.try("pin "+name, b.rt.Connect(graph.Wire{From: id, Out: "out", To: n, In: pin}))
	}
	return id + ".out"
}
func (b *B) out(name, inside string) {
	id := b.part("cout", name, nil, nil)
	n, pin := cut(inside)
	if !b.right(n, pin) {
		b.try("pin "+name, b.rt.Join(graph.PortEnd{Node: id, Port: "in"}, graph.PortEnd{Node: n, Port: pin}))
		return
	}
	b.try("pin "+name, b.rt.Connect(graph.Wire{From: n, Out: pin, To: id, In: "in"}))
}

func cut(p string) (id, pin string) {
	i := strings.Index(p, ".")
	return p[:i], p[i+1:]
}

// right: is this pin on the right side of its card?
func (b *B) right(id, pin string) bool {
	for _, n := range b.rt.State().Nodes {
		if n.ID == id {
			for _, p := range n.Outputs {
				if p.Name == pin {
					return true
				}
			}
			for _, p := range n.Inputs {
				if p.Name == pin {
					return false
				}
			}
			b.try("net", fmt.Errorf("%s (%s) has no pin %q", n.Type, n.Label, pin))
		}
	}
	return false
}

// net joins pins ("id.pin") into one wire: from its right pins to its
// left ones as far as it can, else through a junction.
func (b *B) net(pins ...string) {
	var L, R []graph.PortEnd
	for _, p := range pins {
		id, pin := cut(p)
		if b.right(id, pin) {
			R = append(R, graph.PortEnd{Node: id, Port: pin})
		} else {
			L = append(L, graph.PortEnd{Node: id, Port: pin})
		}
	}
	wire := func(r, l graph.PortEnd) {
		b.try(fmt.Sprint("wire ", r, l), b.rt.Connect(graph.Wire{From: r.Node, Out: r.Port, To: l.Node, In: l.Port}))
	}
	switch {
	case len(L) > 0 && len(R) > 0:
		for _, l := range L {
			wire(R[0], l)
		}
		for _, r := range R[1:] {
			wire(r, L[0])
		}
	case len(L) > 1:
		for _, l := range L[1:] {
			b.try("join", b.rt.Join(L[0], l))
		}
	case len(R) > 1:
		for i := range R {
			R[i].Port = "out:" + R[i].Port
		}
		for _, r := range R[1:] {
			b.try("join", b.rt.Join(R[0], r))
		}
	}
}

func (b *B) sim(speed, vdd float64) {
	b.rt.SetSim(func(d *graph.SimDoc) { d.Speed, d.Vdd = speed, vdd })
}

// ground joins pins to 0 V, each to a symbol of its own (one symbol for
// all would drag a wire across the whole drawing). A left pin's symbol
// hangs on the next right pin.
func (b *B) ground(pins ...string) {
	var left []string
	hub := ""
	for _, p := range pins {
		if !b.right(cut(p)) {
			left = append(left, p)
			continue
		}
		b.net(p, b.gnd())
		if hub == "" {
			hub = p
		}
	}
	for _, p := range left {
		if hub == "" {
			hub = b.gnd()
		}
		b.net(hub, p)
	}
}

// The parts used most.
func (b *B) gnd() string { return b.part("ground", "", nil, nil) + ".0V" }
func (b *B) r(name string, ohms float32) string {
	return b.part("resistor", name, V{"ohms": ohms}, nil)
}
func (b *B) c(name string, f float32) string { return b.part("capacitor", name, V{"farads": f}, nil) }
func (b *B) gate(kind string, inputs int) string {
	if kind == "not" || kind == "buffer" {
		return b.part(kind, "", nil, nil)
	}
	return b.part(kind, "", nil, S{"inputs": fmt.Sprint(inputs)})
}
func (b *B) scope(name string, perDiv, level float32) string {
	return b.part("scope", name, V{"time/div": perDiv, "level": level}, nil)
}
func (b *B) xy(name string, glow float32) string {
	return b.part("xyscope", name, V{"glow": glow}, nil)
}
func bitsS(n int) S { return S{"bits": fmt.Sprint(n)} }
