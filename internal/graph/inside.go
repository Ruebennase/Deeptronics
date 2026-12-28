package graph

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
)

// "Look inside" swaps a part for a group with the same pins that does the
// same with simpler parts; "Close again" puts the part back. The plans of
// the insides are in internal/inside; here is only the swap.

// ClosedPart is what a group made by "Look inside" was before.
type ClosedPart struct {
	Type     string             `json:"type"`
	Label    string             `json:"label,omitempty"`
	Note     string             `json:"note,omitempty"`
	OnCard   bool               `json:"oncard,omitempty"`
	Params   map[string]float32 `json:"params,omitempty"`
	Settings map[string]string  `json:"settings,omitempty"`
}

func (c *ClosedPart) clone() *ClosedPart {
	if c == nil {
		return nil
	}
	x := *c
	x.Params, x.Settings = cloneMap(c.Params), cloneMap(c.Settings)
	return &x
}

// LogicSupply is the label of the supplies inside opened logic parts.
// They always have the patch's logic voltage.
const LogicSupply = "logic +"

func syncLogicSupply(d *Doc, insts map[string]*instance) {
	for i := range d.Nodes {
		nd := &d.Nodes[i]
		if nd.Type != "supply" || nd.Label != LogicSupply {
			continue
		}
		v := float32(d.Sim.vdd())
		if nd.Params["volts"] != v {
			nd.Params = cloneMap(nd.Params)
			if nd.Params == nil {
				nd.Params = map[string]float32{}
			}
			nd.Params["volts"] = v
		}
		if in := insts[nd.ID]; in != nil {
			in.params.Get("volts", v).Store(v)
		}
	}
}

// Part returns a node with all its values and settings, those never
// touched too, and which of its pins have a wire ("a", "out:y").
func (r *Runtime) Part(id string) (nd NodeDoc, wired map[string]bool, vdd float64, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, _ := r.doc.node(id)
	if p == nil {
		return nd, nil, 0, errNoNode(id)
	}
	nd = *p
	nd.Params, nd.Settings, nd.Off, nd.Closed = maps.Clone(p.Params), maps.Clone(p.Settings), slices.Clone(p.Off), p.Closed.clone()
	if nd.Params == nil {
		nd.Params = map[string]float32{}
	}
	in, _ := r.insts[id].node.Ports()
	for _, q := range in {
		if q.Kind == Val {
			nd.Params[q.Name] = r.insts[id].params.Get(q.Name, q.Default).Load()
		}
	}
	wired = map[string]bool{}
	for _, w := range r.doc.Wires {
		if w.To == id {
			wired[w.In] = true
		}
		if w.From == id {
			wired["out:"+w.Out] = true
		}
	}
	return nd, wired, r.doc.Sim.vdd(), nil
}

// Replace puts piece, whose first node is the one that counts and holds
// all the others, in the place of node id (with everything in it). The
// wires stay at the pins of the same name; those at pins piece doesn't
// have go. It returns the new node's id.
func (r *Runtime) Replace(id string, piece Doc) (string, error) {
	r.mu.Lock()
	nid, gone, err := r.replaceLocked(id, piece.clone())
	r.mu.Unlock()
	if err != nil {
		return "", err
	}
	for _, in := range gone {
		closeNode(in.node)
	}
	r.emit(Event{Kind: "graph"})
	return nid, nil
}

func (r *Runtime) replaceLocked(id string, piece Doc) (string, map[string]*instance, error) {
	was, _ := r.doc.node(id)
	if was == nil {
		return "", nil, errNoNode(id)
	}
	if len(piece.Nodes) == 0 {
		return "", nil, fmt.Errorf("nothing to put in its place")
	}
	off := portsOff(&r.doc, was)
	d := r.doc.clone()
	remove := map[string]bool{id: true}
	for _, k := range descendants(&d, id) {
		remove[k] = true
	}
	newID := map[string]string{}
	for i, nd := range piece.Nodes {
		newID[nd.ID] = "n" + strconv.Itoa(r.nextID+i)
	}
	root := newID[piece.Nodes[0].ID]
	added := map[string]*instance{}
	fail := func(err error) (string, map[string]*instance, error) {
		for k, in := range added {
			delete(r.insts, k)
			closeNode(in.node)
		}
		return "", nil, err
	}
	var fresh []NodeDoc
	for i, nd := range piece.Nodes {
		nd.ID = newID[nd.ID]
		if i == 0 {
			nd.Parent, nd.X, nd.Y = was.Parent, was.X, was.Y
		} else if nd.Parent = newID[nd.Parent]; nd.Parent == "" {
			return fail(fmt.Errorf("a part lies outside the group"))
		}
		withDefaults(&nd)
		in, err := r.newInstance(&nd)
		if err != nil {
			return fail(err)
		}
		added[nd.ID], r.insts[nd.ID] = in, in
		fresh = append(fresh, nd)
	}
	// The pins, as they will be: a group's are its port nodes.
	has := map[string]bool{}
	port := map[string]int{} // a group's pin → the node behind it
	in, out := added[root].node.Ports()
	for _, p := range in {
		has[p.Name] = true
	}
	for _, p := range out {
		has["out:"+p.Name] = true
	}
	for i := range fresh {
		if nd := &fresh[i]; nd.Parent == root && (nd.Type == CinType || nd.Type == CoutType) {
			key := portName(nd)
			if nd.Type == CoutType {
				key = "out:" + key
			}
			has[key], port[key] = true, i
		}
	}
	for _, key := range off {
		if i, ok := port[key]; ok {
			fresh[i].Off = []string{map[string]string{CinType: "in", CoutType: "out:out"}[fresh[i].Type]}
		} else if has[key] {
			fresh[0].Off = append(fresh[0].Off, key)
		}
	}
	// (in the place of the old node, so the drawing order stays)
	var nodes []NodeDoc
	for _, nd := range d.Nodes {
		if nd.ID == id {
			nodes = append(nodes, fresh...)
		}
		if !remove[nd.ID] {
			nodes = append(nodes, nd)
		}
	}
	d.Nodes = nodes
	var wires []Wire
	for _, w := range d.Wires {
		a, b := w.From == id, w.To == id
		if remove[w.From] && !a || remove[w.To] && !b || a && !has["out:"+w.Out] || b && !has[w.In] {
			continue
		}
		if a {
			w.From = root
		}
		if b {
			w.To = root
		}
		wires = append(wires, w)
	}
	for _, w := range piece.Wires {
		wires = append(wires, Wire{From: newID[w.From], Out: w.Out, To: newID[w.To], In: w.In})
	}
	d.Wires = wires
	gone := map[string]*instance{}
	for k := range remove {
		gone[k] = r.insts[k]
		delete(r.insts, k)
	}
	if err := r.commit(d); err != nil {
		maps.Copy(r.insts, gone)
		return fail(err)
	}
	r.nextID += len(piece.Nodes)
	return root, gone, nil
}

// portsOff lists a node's pins that are switched off (a group's are off
// on its port nodes).
func portsOff(d *Doc, nd *NodeDoc) []string {
	if nd.Type != ClusterType {
		return nd.Off
	}
	var off []string
	for i := range d.Nodes {
		p := &d.Nodes[i]
		if p.Parent != nd.ID || len(p.Off) == 0 {
			continue
		}
		switch p.Type {
		case CinType:
			off = append(off, portName(p))
		case CoutType:
			off = append(off, "out:"+portName(p))
		}
	}
	return off
}

// canOpen are the types "Look inside" has a plan for.
var canOpen = map[string]bool{}

// Opens says whether "Look inside" has a plan for a type.
func Opens(typ string) bool { return canOpen[typ] }

// CanOpen notes that there are plans for these types.
func CanOpen(types ...string) {
	for _, t := range types {
		canOpen[t] = true
	}
}
