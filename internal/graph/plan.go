package graph

import (
	"fmt"
	"slices"
	"strings"
)

// instance is a node at work: its part and its values.
type instance struct {
	info   *TypeInfo
	node   Node
	params *Params
}

func portRef(ports []Port, name string) (int, bool) {
	for i, p := range ports {
		if p.Name == name {
			return i, true
		}
	}
	return -1, false
}

func hasPort(ps []Port, name string) bool { _, ok := portRef(ps, name); return ok }

// portTable is every node's ports at one moment, so that all checks of
// one edit look at the same ones.
type portTable map[string]struct{ in, out []Port }

func snapshotPorts(insts map[string]*instance) portTable {
	pt := make(portTable, len(insts))
	for id, inst := range insts {
		in, out := inst.node.Ports()
		pt[id] = struct{ in, out []Port }{in, out}
	}
	return pt
}

// checkWire reports why a wire is invalid, or nil.
func checkWire(w Wire, insts map[string]*instance) error { return checkWireIn(w, snapshotPorts(insts)) }

func checkWireIn(w Wire, pt portTable) error {
	src, ok := pt[w.From]
	if !ok {
		return fmt.Errorf("no node %q", w.From)
	}
	dst, ok := pt[w.To]
	if !ok {
		return fmt.Errorf("no node %q", w.To)
	}
	oi, ok := portRef(src.out, w.Out)
	if !ok {
		return fmt.Errorf("node %s has no pin %q on its right side", w.From, w.Out)
	}
	ii, ok := portRef(dst.in, w.In)
	if !ok {
		return fmt.Errorf("node %s has no pin %q on its left side", w.To, w.In)
	}
	a, b := src.out[oi], dst.in[ii]
	if a.Blank || b.Blank {
		return nil // (a blank group port takes the width of its first wire)
	}
	if a.Kind != Pin || b.Kind != Pin {
		return fmt.Errorf("%s.%s is a value, not a pin: it is set on the card, not wired", w.To, w.In)
	}
	if a.Width() != b.Width() {
		return fmt.Errorf("%s.%s has %d bit(s) but %s.%s has %d: use a splitter or a joiner between them",
			w.From, w.Out, a.Width(), w.To, w.In, b.Width())
	}
	return nil
}

// A wire can be "dormant": kept in the patch but without effect, because
// one of its pins doesn't exist (a chip was given fewer inputs) or has
// another width now. If the pin comes back, the wire works again.

// DeadWire is such a wire, and why: "out" or "in" (its pin is gone),
// "node" (a part it names is gone), "kind" (the widths don't fit; Msg
// says how) or "group" (it can't be followed through a group's port).
type DeadWire struct {
	Wire
	Why string `json:"why"`
	Msg string `json:"msg,omitempty"`
}

// deadWires lists the patch's wires that are not active, in patch order.
func deadWires(doc *Doc, insts map[string]*instance) []DeadWire {
	pt := snapshotPorts(insts)
	act, _ := activeWiresIn(doc, pt)
	if len(act) == len(doc.Wires) {
		return nil
	}
	var dead []DeadWire
	for _, w := range doc.Wires {
		if slices.Contains(act, w) {
			continue
		}
		d := DeadWire{Wire: w}
		src, okS := pt[w.From]
		dst, okD := pt[w.To]
		switch {
		case !okS || !okD:
			d.Why = "node"
		case !hasPort(src.out, w.Out):
			d.Why = "out"
		case !hasPort(dst.in, w.In):
			d.Why = "in"
		default:
			if err := checkWireIn(w, pt); err != nil {
				d.Why, d.Msg = "kind", err.Error()
			} else {
				d.Why = "group"
			}
		}
		dead = append(dead, d)
	}
	return dead
}

// activeWires returns the wires that connect something.
func activeWires(doc *Doc, insts map[string]*instance) []Wire {
	act, _ := activeWiresIn(doc, snapshotPorts(insts))
	return act
}

// activeWiresIn also returns the active wires as the circuit has them,
// with group ports resolved to the port nodes inside; the two lists
// go together (res[i] is act[i]), and off[i] says a wire is cut (a pin
// it ends at is switched off).
func activeWiresIn(doc *Doc, pt portTable) (act, res []Wire) {
	ix := indexClusters(doc)
	for _, w := range doc.Wires {
		if checkWireIn(w, pt) != nil {
			continue
		}
		rw, ok := ix.resolve(w)
		if !ok {
			continue
		}
		act, res = append(act, w), append(res, rw)
	}
	return act, res
}

// offPorts: every pin switched off, as {node, "name"} or {node,
// "out:name"}.
func offPorts(doc *Doc) map[[2]string]bool {
	off := map[[2]string]bool{}
	for _, nd := range doc.Nodes {
		for _, k := range nd.Off {
			off[[2]string{nd.ID, k}] = true
		}
	}
	return off
}

// wireOff: a resolved wire ends at a pin that is off.
func wireOff(off map[[2]string]bool, rw Wire) bool {
	return off[[2]string{rw.To, rw.In}] || off[[2]string{rw.From, "out:" + rw.Out}]
}

// offWires lists the active wires that are cut.
func offWires(doc *Doc, act []Wire) []Wire {
	off := offPorts(doc)
	if len(off) == 0 {
		return nil
	}
	ix := indexClusters(doc)
	var out []Wire
	for _, w := range act {
		if rw, ok := ix.resolve(w); ok && wireOff(off, rw) {
			out = append(out, w)
		}
	}
	return out
}

// portKinds: a group's port without a "kind" setting takes the width of
// its wiring: its wires inside decide first, then those outside. It keeps
// it while any wire is left and goes blank again when the last one goes
// ("autokind"). A kind chosen on purpose stays.
func portKinds(d *Doc, insts map[string]*instance) {
	var byPort map[[2]string][]Wire // wires by {node, "in:"+pin or "out:"+pin}
	for i := range d.Nodes {
		nd := &d.Nodes[i]
		if nd.Type != CinType && nd.Type != CoutType {
			continue
		}
		if nd.Settings["kind"] != "" && nd.Settings["autokind"] != "1" {
			continue
		}
		inst := insts[nd.ID]
		if inst == nil {
			continue
		}
		c, ok := inst.node.(Configurable)
		if !ok {
			continue
		}
		if byPort == nil {
			byPort = map[[2]string][]Wire{}
			for _, w := range d.Wires {
				byPort[[2]string{w.To, "in:" + w.In}] = append(byPort[[2]string{w.To, "in:" + w.In}], w)
				byPort[[2]string{w.From, "out:" + w.Out}] = append(byPort[[2]string{w.From, "out:" + w.Out}], w)
			}
		}
		// The far end's port of a wire.
		far := func(w Wire, source bool) (Port, bool) {
			id, name := w.To, w.In
			if source {
				id, name = w.From, w.Out
			}
			in := insts[id]
			if in == nil {
				return Port{}, false
			}
			ps, outs := in.node.Ports()
			if source {
				ps = outs
			}
			if j, ok := portRef(ps, name); ok && !ps[j].Blank {
				return ps[j], true
			}
			return Port{}, false
		}
		want, found := "", false
		look := func(key [2]string, source bool) {
			for _, w := range byPort[key] {
				if p, ok := far(w, source); ok && !found {
					want, found = p.KindName(), true
				}
			}
		}
		name := portName(nd)
		if nd.Type == CinType {
			look([2]string{nd.ID, "out:out"}, false)
			look([2]string{nd.Parent, "in:" + name}, true)
		} else {
			look([2]string{nd.ID, "in:in"}, true)
			look([2]string{nd.Parent, "out:" + name}, false)
		}
		if found && nd.Settings["kind"] != "" || want == nd.Settings["kind"] {
			continue
		}
		nd.Settings = cloneMap(nd.Settings)
		if nd.Settings == nil {
			nd.Settings = map[string]string{}
		}
		nd.Settings["kind"], nd.Settings["autokind"] = want, "1"
		_ = c.Configure(nd.Settings)
	}
}

// opposite turns "out:x" into {"x", true} and "x" into {"x", false}.
func splitSide(port string) (name string, right bool) {
	name, right = strings.CutPrefix(port, "out:")
	return
}
