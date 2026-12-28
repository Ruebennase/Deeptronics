package graph

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Ruebennase/Deeptronics/internal/circuit"
)

// Fault is something that looks wrong in the circuit.
type Fault struct {
	Node string `json:"node,omitempty"`
	Pin  string `json:"pin,omitempty"`
	Text string `json:"text"`
}

// pins that have a sensible meaning with nothing on them.
var restful = map[string]bool{"en": true, "set": true, "clr": true, "load": true, "cs": true, "oe": true, "rdy": true, "irq": true,
	"nmi": true, "cin": true, "down": true, "reset": true, "ser": true, "rw": true, "t": true, "ctrl": true, "wait": true, "d": true, "tap": true}

// Check looks for the usual mistakes: dead wires, inputs on nothing,
// parts on one leg only, LEDs the wrong way round, outputs that fight,
// too much current. Let the circuit run a moment before.
func (r *Runtime) Check() []Fault {
	r.mu.Lock()
	doc := r.doc.clone()
	dead := deadWires(&r.doc, r.insts)
	nm := r.net.Load()
	r.mu.Unlock()
	fs := []Fault{}
	for _, d := range dead {
		msg := d.Msg
		if msg == "" {
			msg = "the pin it was wired to is gone"
		}
		fs = append(fs, Fault{Node: d.To, Pin: d.In, Text: fmt.Sprintf("the wire from %s.%s carries nothing: %s", d.From, d.Out, msg)})
	}
	pinsOn := make([]int, nm.nl.Nets) // how many part pins a net has
	drives := make([]bool, nm.nl.Nets)
	for _, pm := range nm.parts {
		for k, p := range pm.pins {
			for b := 0; b < p.Width(); b++ {
				n := nm.net[pm.first[k]+b]
				pinsOn[n]++
				if p.Class != circuit.In && p.Class != circuit.Probe && p.Class != circuit.Link {
					drives[n] = true
				}
			}
		}
	}
	spare := spareInputs(&doc)
	grounded := len(nm.nl.Ground) > 0
	supply, analog, digital := "", false, false
	ok := false
	r.sim.Read(func(rd circuit.Reading) {
		if ok = rd.Of(nm.nl.ID); !ok {
			return
		}
		for _, nd := range doc.Nodes {
			pm := nm.parts[nd.ID]
			if pm == nil {
				continue
			}
			if pm.wrong != "" {
				fs = append(fs, Fault{Node: nd.ID, Text: pm.wrong})
			}
			if t := rd.Trouble(nd.ID); t != "" {
				fs = append(fs, Fault{Node: nd.ID, Text: t})
			}
			if nd.Type == "supply" {
				supply = nd.ID
			}
			volts := map[string]float64{}
			var analogPins, loose []string
			for k, p := range pm.pins {
				n := nm.net[pm.first[k]]
				volts[p.Name], _, _ = rd.Volts(n)
				switch p.Class {
				case circuit.Analog:
					analog = true
					analogPins = append(analogPins, p.Name)
					if pinsOn[n] < 2 && !rd.IsGround(n) && !restful[p.Name] && !spare[[2]string{nd.ID, p.Name}] {
						loose = append(loose, p.Name)
					}
				case circuit.Out:
					digital = true // (its outputs are volts against ground: it brings one)
				case circuit.In:
					if !drives[n] && !rd.IsAnalog(n) && !restful[p.Name] {
						what := "nothing is connected, so it reads 0"
						if pinsOn[n] > 1 {
							what = "its wire is driven by nothing, so it reads 0"
						}
						fs = append(fs, Fault{Node: nd.ID, Pin: p.Name, Text: what})
					}
				}
			}
			if len(loose) > 0 && len(analogPins) > 1 {
				fs = append(fs, Fault{Node: nd.ID, Pin: strings.Join(loose, ", "), Text: "not connected: no current can flow through there"})
			}
			if nd.Type == "led" && volts["a"]-volts["k"] < -0.3 {
				fs = append(fs, Fault{Node: nd.ID, Text: "the LED is the wrong way round: its cathode (k) is more positive than its anode (a)"})
			}
		}
	})
	if !ok { // edited just now: look again
		return r.Check()
	}
	if !grounded {
		if supply != "" {
			fs = append(fs, Fault{Node: supply, Text: "a Supply pushes current against ground, but there is no Ground in the patch for it to come back"})
		} else if analog && !digital {
			fs = append(fs, Fault{Text: "there is no Ground: voltages have no common zero (it works, but readings are only relative)"})
		}
	}
	sort.SliceStable(fs, func(i, j int) bool { return fs[i].Node < fs[j].Node })
	return fs
}

// Restart switches the power off and on: every part starts anew, time
// at 0.
func (r *Runtime) Restart() error {
	r.mu.Lock()
	fresh := map[string]*instance{}
	for i := range r.doc.Nodes {
		nd := &r.doc.Nodes[i]
		in, err := r.newInstance(nd)
		if err != nil {
			r.mu.Unlock()
			for _, x := range fresh {
				closeNode(x.node)
			}
			return err
		}
		fresh[nd.ID] = in
	}
	old := r.insts
	r.insts = fresh
	r.sim.Reset()
	err := r.commit(r.doc.clone())
	r.mu.Unlock()
	for _, x := range old {
		closeNode(x.node)
	}
	r.emit(Event{Kind: "graph"})
	return err
}

// JoinPins connects two pins given by name; the sides are looked up
// ("out:name" says right when a name is on both).
func (r *Runtime) JoinPins(a, b PortEnd) error {
	r.mu.Lock()
	var ends [2][]PortEnd
	for i, e := range []PortEnd{a, b} {
		in := r.insts[e.Node]
		if in == nil {
			r.mu.Unlock()
			return errNoNode(e.Node)
		}
		name, right := splitSide(e.Port)
		ps, outs := in.node.Ports()
		if j, ok := portRef(outs, name); ok && outs[j].Kind == Pin {
			ends[i] = append(ends[i], PortEnd{e.Node, "out:" + name})
		}
		if j, ok := portRef(ps, name); ok && ps[j].Kind == Pin && !right {
			ends[i] = append(ends[i], PortEnd{e.Node, name})
		}
		if len(ends[i]) == 0 {
			var names []string
			for _, p := range append(append([]Port{}, ps...), outs...) {
				if p.Kind == Pin {
					names = append(names, p.Name)
				}
			}
			r.mu.Unlock()
			return fmt.Errorf("%s has no pin %q; it has: %s", e.Node, name, strings.Join(names, ", "))
		}
	}
	r.mu.Unlock()
	for _, x := range ends[0] {
		for _, y := range ends[1] {
			if strings.HasPrefix(x.Port, "out:") != strings.HasPrefix(y.Port, "out:") {
				return r.Join(x, y)
			}
		}
	}
	return r.Join(ends[0][0], ends[1][0])
}

// spareInputs: the pins (node, pin) inside groups that hang on an input
// of the group which nobody uses, while others of its inputs are wired: a
// summer has more inputs than most sums need. That is no fault.
func spareInputs(doc *Doc) map[[2]string]bool {
	wired := map[[2]string]bool{} // group, input
	used := map[string]bool{}
	for _, w := range doc.Wires {
		wired[[2]string{w.To, w.In}] = true
		used[w.To] = true
	}
	open := map[string]bool{} // the inner nodes of those inputs
	for i := range doc.Nodes {
		if n := &doc.Nodes[i]; n.Type == CinType && used[n.Parent] && !wired[[2]string{n.Parent, portName(n)}] {
			open[n.ID] = true
		}
	}
	spare := map[[2]string]bool{}
	for _, w := range doc.Wires {
		if open[w.From] {
			spare[[2]string{w.To, w.In}] = true
		}
	}
	return spare
}
