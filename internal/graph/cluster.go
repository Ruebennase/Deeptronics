package graph

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Clusters pack a group of nodes into one node, like Grasshopper's.
//
// The patch stays a flat list: every node records the cluster it lives
// in (NodeDoc.Parent, "" = the top level), and a cluster is a node of
// type "cluster". Inside, "Cluster input" and "Cluster output" nodes are
// the cluster's ports: an input's label is the port name, and the inputs'
// order top to bottom is the ports' order.
//
// The compiler redirects wires: one into a cluster's port goes to the
// input node inside, one from a cluster's port comes from the output node
// inside. Input and output nodes pass their signal straight through, so
// the audio thread runs an ordinary flat plan.

const (
	ClusterType = "cluster"
	CinType     = "cin"
	CoutType    = "cout"
)

func init() {
	Register(TypeInfo{Name: ClusterType, Title: "Group", Category: "Groups", UI: "cluster",
		Doc: "A circuit packed into one card, like a chip. Zoom in to see and change what is inside; its pins are the group pins inside.",
		New: func(*Ctx) (Node, error) { return &clusterNode{}, nil }})
	Register(TypeInfo{Name: CinType, Title: "Group pin, left", Category: "Groups", UI: "cport", Settings: []string{"kind"},
		Doc: "Inside a group: one of the pins on its left edge. Its label is the pin's name.",
		New: func(c *Ctx) (Node, error) { return &passNode{ctx: c, bits: 1, blank: true}, nil }}) // (blank until a kind is set or wired)
	Register(TypeInfo{Name: CoutType, Title: "Group pin, right", Category: "Groups", UI: "cport", Settings: []string{"kind"},
		Doc: "Inside a group: one of the pins on its right edge. Its label is the pin's name.",
		New: func(c *Ctx) (Node, error) { return &passNode{ctx: c, bits: 1, blank: true}, nil }}) // (blank until a kind is set or wired)
}

// clusterNode does no processing; its ports mirror its input and output
// nodes and are set by syncClusters (under the runtime's lock).
type clusterNode struct{ in, out []Port }

func (c *clusterNode) Ports() (in, out []Port) { return c.in, c.out }

// Configure: a cluster's settings are for the editor only ("opaque": "1"
// draws it as a plain card; "frame": "1" makes it a frame, "tint" its
// colour); they are kept in the patch and the library.
func (*clusterNode) Configure(s map[string]string) error {
	switch s["opaque"] {
	case "", "0", "1":
	default:
		return fmt.Errorf("opaque must be 1 or empty, not %q", s["opaque"])
	}
	switch s["frame"] {
	case "", "1":
	default:
		return fmt.Errorf("frame must be 1 or empty, not %q", s["frame"])
	}
	if s["frame"] == "1" && s["opaque"] == "1" {
		return fmt.Errorf("a frame is always open: it can't be opaque")
	}
	if t := s["tint"]; t != "" && (len(t) != 1 || t[0] < '0' || t[0] > '0'+MaxTint) {
		return fmt.Errorf("tint must be 0 … %d, not %q", MaxTint, t)
	}
	return nil
}

// A frame is a cluster that only keeps nodes together for the eye: always
// open, at full size, with a title and a tint, and no ports (wires run
// straight to the nodes in it). The sound doesn't change. MaxTint is the
// last of its colours (the editor's palette).
const MaxTint = 7

// IsFrame says whether nd is a frame.
func IsFrame(nd *NodeDoc) bool {
	return nd != nil && nd.Type == ClusterType && nd.Settings["frame"] == "1"
}

var errFramePorts = fmt.Errorf("a frame has no ports: wires go straight to the nodes in it (make it a group to give it ports)")

// Frame puts nodes into a new frame (see IsFrame) and returns its id.
func (r *Runtime) Frame(ids []string) (string, error) {
	r.mu.Lock()
	id, err := r.groupLocked(ids)
	if err == nil {
		d := r.doc.clone()
		nd, _ := d.node(id)
		nd.Settings = map[string]string{"frame": "1"}
		nd.Unfolded = true
		r.doc = d // (display only: no new plan needed)
	}
	r.mu.Unlock()
	if err == nil {
		r.emit(Event{Kind: "graph"})
	}
	return id, err
}

// passNode is a cluster input or output: its two pins are one net.
type passNode struct {
	ctx   *Ctx
	bits  int
	blank bool // (no width yet: see Port.Blank)
}

func (p *passNode) Ports() (in, out []Port) {
	return []Port{{Name: "in", Kind: Pin, Bits: p.bits, Blank: p.blank}}, []Port{{Name: "out", Kind: Pin, Bits: p.bits, Blank: p.blank}}
}

// Configure takes "kind": "pin", or "pin8" for a bus of eight; none (""):
// blank, decided by its first wire.
func (p *passNode) Configure(s map[string]string) error {
	bits, blank := 1, false
	if k := s["kind"]; k == "" {
		blank = true
	} else if n, ok := strings.CutPrefix(k, "pin"); !ok {
		return fmt.Errorf("kind must be pin, or pin and a number of bits (pin8), not %q", k)
	} else if n != "" {
		var err error
		if bits, err = strconv.Atoi(n); err != nil || bits < 1 || bits > 32 {
			return fmt.Errorf("a bus has 1 to 32 bits, not %q", n)
		}
	}
	if bits != p.bits || blank != p.blank {
		p.bits, p.blank = bits, blank
		if p.ctx.PortsChanged != nil {
			p.ctx.PortsChanged()
		}
	}
	return nil
}

// portName is the cluster port a Cluster input/output node stands for.
func portName(nd *NodeDoc) string {
	if nd.Label != "" {
		return nd.Label
	}
	if nd.Type == CinType {
		return "in"
	}
	return "out"
}

// clusterIndex finds the input/output node behind each cluster port.
type clusterIndex struct {
	cluster map[string]bool
	cin     map[[2]string]string // [cluster, port] → node id
	cout    map[[2]string]string
}

func indexClusters(d *Doc) clusterIndex {
	ix := clusterIndex{cluster: map[string]bool{}, cin: map[[2]string]string{}, cout: map[[2]string]string{}}
	for i := range d.Nodes {
		nd := &d.Nodes[i]
		switch nd.Type {
		case ClusterType:
			ix.cluster[nd.ID] = true
		case CinType, CoutType:
			if nd.Parent == "" {
				continue
			}
			m := ix.cin
			if nd.Type == CoutType {
				m = ix.cout
			}
			k := [2]string{nd.Parent, portName(nd)}
			if _, dup := m[k]; !dup {
				m[k] = nd.ID
			}
		}
	}
	return ix
}

// resolve turns a wire touching cluster ports into the wire the plan
// really uses. ok is false when the port has no node behind it.
func (ix clusterIndex) resolve(w Wire) (Wire, bool) {
	if ix.cluster[w.To] {
		id, ok := ix.cin[[2]string{w.To, w.In}]
		if !ok {
			return w, false
		}
		w.To, w.In = id, "in"
	}
	if ix.cluster[w.From] {
		id, ok := ix.cout[[2]string{w.From, w.Out}]
		if !ok {
			return w, false
		}
		w.From, w.Out = id, "out"
	}
	return w, true
}

// depth is how many clusters a node is nested in.
func depth(d *Doc, id string) int {
	n := 0
	for seen := 0; seen < 64; seen++ { // a broken patch with a parent loop must not hang
		nd, _ := d.node(id)
		if nd == nil || nd.Parent == "" {
			return n
		}
		id = nd.Parent
		n++
	}
	return n
}

// syncClusters gives every cluster node its ports, from its input and
// output nodes. A port borrows range, menu and default from the first
// input it feeds inside, so a cluster's "cutoff" behaves like a cutoff.
// An input port's value (when nothing is wired to it) is the cluster's
// own param, shared with the input node inside, so it is saved with the
// cluster and changes take effect at once.
//
// Clusters inside clusters are done first: an outer port may borrow from
// an inner cluster's port. Caller holds the runtime's lock.
func syncClusters(d *Doc, insts map[string]*instance) {
	var clusters []*NodeDoc
	kids := map[string][]*NodeDoc{}
	for i := range d.Nodes {
		nd := &d.Nodes[i]
		if nd.Type == ClusterType {
			clusters = append(clusters, nd)
		}
		if nd.Parent != "" && (nd.Type == CinType || nd.Type == CoutType) {
			kids[nd.Parent] = append(kids[nd.Parent], nd)
		}
	}
	slices.SortStableFunc(clusters, func(a, b *NodeDoc) int { return depth(d, b.ID) - depth(d, a.ID) })
	for _, c := range clusters {
		ci := insts[c.ID]
		cn, ok := ci.node.(*clusterNode)
		if !ok {
			continue
		}
		ports := kids[c.ID]
		slices.SortStableFunc(ports, func(a, b *NodeDoc) int { return cmp.Or(cmp.Compare(a.Y, b.Y), cmp.Compare(a.X, b.X)) })
		var in, out []Port
		seen := map[string]bool{}
		for _, nd := range ports {
			pi := insts[nd.ID]
			if pi == nil {
				continue
			}
			name := portName(nd)
			key := nd.Type + "/" + name
			if seen[key] {
				continue // a second node with the same name: ignored, like a duplicate port
			}
			seen[key] = true
			pin, _ := pi.node.Ports()
			if len(pin) == 0 {
				continue
			}
			p := Port{Name: name, Kind: Pin, Bits: pin[0].Bits, Blank: pin[0].Blank}
			if nd.Type == CoutType {
				out = append(out, p)
				continue
			}
			in = append(in, p)
		}
		cn.in, cn.out = in, out
	}
}

// descendants lists every node inside cluster id, at any depth.
func descendants(d *Doc, id string) []string {
	var out []string
	stack := []string{id}
	for len(stack) > 0 {
		p := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, nd := range d.Nodes {
			if nd.Parent == p && nd.ID != id && !slices.Contains(out, nd.ID) {
				out = append(out, nd.ID)
				stack = append(stack, nd.ID)
			}
		}
	}
	return out
}

// uniqueName returns name, or name 2, name 3 … if taken.
func uniqueName(name string, taken map[string]bool) string {
	n := name
	for i := 2; taken[n]; i++ {
		n = name + " " + strconv.Itoa(i)
	}
	taken[n] = true
	return n
}

// ------------------------------------------------------------ editing

// Group packs nodes (all in the same cluster or all at the top level)
// into a new cluster and returns its id. Their wires stay as they are: a
// wire crossing the new cluster's edge is drawn as a dot on it (an
// implicit port). DeclarePorts turns those into named ports.
func (r *Runtime) Group(ids []string) (string, error) {
	r.mu.Lock()
	id, err := r.groupLocked(ids)
	r.mu.Unlock()
	if err == nil {
		r.emit(Event{Kind: "graph"})
	}
	return id, err
}

func (r *Runtime) groupLocked(ids []string) (string, error) {
	if len(ids) == 0 {
		return "", fmt.Errorf("select the nodes to group first")
	}
	d := r.doc.clone()
	in := map[string]bool{}
	parent := ""
	minX, minY := 1e18, 1e18
	for k, id := range ids {
		nd, _ := d.node(id)
		if nd == nil {
			return "", fmt.Errorf("no node %q", id)
		}
		if k == 0 {
			parent = nd.Parent
		} else if nd.Parent != parent {
			return "", fmt.Errorf("the nodes to group must be in the same place")
		}
		in[id] = true
		minX, minY = min(minX, nd.X), min(minY, nd.Y)
	}
	nd := NodeDoc{Type: ClusterType, Parent: parent, X: minX, Y: minY, ID: "n" + strconv.Itoa(r.nextID)}
	inst, err := r.newInstance(&nd)
	if err != nil {
		return "", err
	}
	r.nextID++
	r.insts[nd.ID] = inst
	d.Nodes = append(d.Nodes, nd)
	for i := range d.Nodes {
		if in[d.Nodes[i].ID] {
			d.Nodes[i].Parent = nd.ID
		}
	}
	if err := r.commit(d); err != nil {
		closeNode(inst.node)
		delete(r.insts, nd.ID)
		return "", err
	}
	return nd.ID, nil
}

// DeclarePorts gives cluster cid a named port for every wire that crosses
// its edge directly (for the library: a saved cluster can't keep wires to
// nodes outside it): one input per outside source, named after the input
// it feeds, one output per inside output used outside, named after it.
// The wires then run through the ports; the sound stays the same. It
// returns the ids of the new input/output nodes.
func (r *Runtime) DeclarePorts(cid string) ([]string, error) {
	r.mu.Lock()
	ids, err := r.declarePortsLocked(cid, nil)
	r.mu.Unlock()
	if err == nil && len(ids) > 0 {
		r.emit(Event{Kind: "graph"})
	}
	return ids, err
}

// Crossing names one implicit port of a cluster: the wires crossing its
// edge from one source (Dir "in": a source outside; "out": one inside).
// Name and Settings are the new port's (empty name: after the input or
// output it leads to).
type Crossing struct {
	Dir      string            `json:"dir"`
	From     string            `json:"from"`
	Out      string            `json:"out"`
	Name     string            `json:"name"`
	Settings map[string]string `json:"settings"`
	Y        *float64          `json:"y"` // where the port node goes (its height orders the ports); nil: beside what it connects to
}

// DeclarePort makes one implicit port of cluster cid a declared one (a
// named port, its wires running through it). It returns the new input or
// output node's id.
func (r *Runtime) DeclarePort(cid string, x Crossing) (string, error) {
	r.mu.Lock()
	ids, err := r.declarePortsLocked(cid, &x)
	r.mu.Unlock()
	if err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "", fmt.Errorf("no wire crosses the edge of %s from %s.%s", cid, x.From, x.Out)
	}
	r.emit(Event{Kind: "graph"})
	return ids[0], nil
}

func (r *Runtime) declarePortsLocked(cid string, only *Crossing) ([]string, error) {
	d := r.doc.clone()
	if c, _ := d.node(cid); c == nil || c.Type != ClusterType {
		return nil, fmt.Errorf("%q is not a cluster", cid)
	} else if IsFrame(c) {
		return nil, errFramePorts
	}
	// Inside: the cluster's nodes at any depth (a wire may go straight to
	// a node nested in a cluster inside it).
	inside := map[string]bool{}
	for _, id := range descendants(&d, cid) {
		inside[id] = true
	}
	// Where the new port nodes go (their height orders the ports): left of
	// the cluster's own nodes, right of them, each at the height of what it
	// connects to, never closer than portGap to the one before.
	minX, maxX := 1e18, -1e18
	for _, nd := range d.Nodes {
		if nd.Parent == cid {
			minX, maxX = min(minX, nd.X), max(maxX, nd.X)
		}
	}
	if minX > maxX {
		minX, maxX = 0, 0
	}
	const portGap = 80
	inY, outY := -1e18, -1e18
	place := func(last *float64, y float64) float64 {
		y = max(y, *last+portGap)
		*last = y
		return y
	}
	// at: the height of a node in the cluster's own frame (a nested node:
	// the height of the cluster around it that sits in this one).
	at := func(id string) float64 {
		for depth := 0; depth < 64; depth++ {
			nd, _ := d.node(id)
			if nd == nil {
				return 0
			}
			if nd.Parent == cid {
				return nd.Y
			}
			id = nd.Parent
		}
		return 0
	}
	pt := snapshotPorts(r.insts)
	kindOf := func(id, port string, out bool) string {
		ps := pt[id].in
		if out {
			ps = pt[id].out
		}
		if i, ok := portRef(ps, port); ok {
			return ps[i].KindName()
		}
		return "pin"
	}
	names := func(typ string) map[string]bool { // names in use
		m := map[string]bool{}
		for _, nd := range d.Nodes {
			if nd.Parent == cid && nd.Type == typ {
				m[portName(&nd)] = true
			}
		}
		return m
	}
	inNames, outNames := names(CinType), names(CoutType)
	// One crossing only: its wires, its name and settings.
	pick := func(w Wire, dir string) bool {
		return only == nil || only.Dir == dir && w.From == only.From && w.Out == only.Out
	}
	settings := func(kind string) map[string]string {
		m := map[string]string{"kind": kind}
		if only != nil {
			for k, v := range only.Settings {
				m[k] = v
			}
		}
		return m
	}
	at0 := func(y float64) float64 {
		if only != nil && only.Y != nil {
			return *only.Y
		}
		return y
	}
	nameFor := func(def string, used map[string]bool) string {
		if only != nil && only.Name != "" {
			def = only.Name
		}
		return uniqueName(def, used)
	}

	var created []string
	add := func(nd NodeDoc) (string, error) {
		nd.ID = "n" + strconv.Itoa(r.nextID)
		inst, err := r.newInstance(&nd)
		if err != nil {
			for _, id := range created {
				closeNode(r.insts[id].node)
				delete(r.insts, id)
			}
			return "", err
		}
		r.nextID++
		r.insts[nd.ID] = inst
		created = append(created, nd.ID)
		d.Nodes = append(d.Nodes, nd)
		return nd.ID, nil
	}
	cinFor := map[string]string{}  // outside source "from/out/kind" → input node id
	coutFor := map[string]string{} // inside source "from/out" → output node id
	var wires []Wire
	for _, w := range d.Wires {
		into, from := inside[w.To], inside[w.From]
		switch {
		case into && !from && w.To != cid && pick(w, "in"): // outside → inside
			kind := kindOf(w.To, w.In, false)
			key := w.From + "/" + w.Out + "/" + kind
			cin, ok := cinFor[key]
			if !ok {
				name := nameFor(w.In, inNames)
				id, err := add(NodeDoc{Type: CinType, Label: name, Parent: cid, X: minX - 240, Y: at0(place(&inY, at(w.To))),
					Settings: settings(kind)})
				if err != nil {
					return nil, err
				}
				cin, cinFor[key] = id, id
				wires = append(wires, Wire{From: w.From, Out: w.Out, To: cid, In: name})
			}
			wires = append(wires, Wire{From: cin, Out: "out", To: w.To, In: w.In})
		case from && !into && w.From != cid && pick(w, "out"): // inside → outside
			key := w.From + "/" + w.Out
			cout, ok := coutFor[key]
			if !ok {
				name := nameFor(w.Out, outNames)
				id, err := add(NodeDoc{Type: CoutType, Label: name, Parent: cid, X: maxX + 400, Y: at0(place(&outY, at(w.From))),
					Settings: settings(kindOf(w.From, w.Out, true))})
				if err != nil {
					return nil, err
				}
				cout, coutFor[key] = id, id
				wires = append(wires, Wire{From: w.From, Out: w.Out, To: cout, In: "in"})
			}
			nd, _ := d.node(cout)
			wires = append(wires, Wire{From: cid, Out: nd.Label, To: w.To, In: w.In})
		default:
			wires = append(wires, w)
		}
	}
	if len(created) == 0 {
		return nil, nil
	}
	d.Wires = wires
	if err := r.commit(d); err != nil {
		for _, id := range created {
			closeNode(r.insts[id].node)
			delete(r.insts, id)
		}
		return nil, err
	}
	return created, nil
}

// Ungroup dissolves a cluster: its nodes move out to where the cluster
// was, and wires through its ports become direct wires again. A port
// that joined several pins stays as a junction.
func (r *Runtime) Ungroup(cid string) error {
	r.mu.Lock()
	err := r.ungroupLocked(cid)
	r.mu.Unlock()
	if err == nil {
		r.emit(Event{Kind: "graph"})
	}
	return err
}

func (r *Runtime) ungroupLocked(cid string) error {
	d := r.doc.clone()
	c, _ := d.node(cid)
	if c == nil || c.Type != ClusterType {
		return fmt.Errorf("%q is not a cluster", cid)
	}
	parent, cx, cy := c.Parent, c.X, c.Y
	ix := indexClusters(&d)
	ports := map[string]bool{} // the input/output nodes, to remove
	for k, id := range ix.cin {
		if k[0] == cid {
			ports[id] = true
		}
	}
	for k, id := range ix.cout {
		if k[0] == cid {
			ports[id] = true
		}
	}
	// Keep the inner layout, shifted to where the cluster was.
	minX, minY := 1e18, 1e18
	for _, nd := range d.Nodes {
		if nd.Parent == cid && nd.Type != CinType && nd.Type != CoutType {
			minX, minY = min(minX, nd.X), min(minY, nd.Y)
		}
	}
	// A port that joins several pins inside keeps doing so as a junction
	// (a plain wire through it becomes a direct one).
	dots := map[string]bool{}
	for id := range ports {
		if portJoins(&d, id) {
			dots[id] = true
			delete(ports, id)
		}
	}
	undo, err := r.portsToJunctions(&d, cid, dots)
	if err != nil {
		return err
	}
	var wires []Wire
	for _, w := range d.Wires {
		switch {
		case w.To == cid: // outside → port: to every pin the port fed
			id := ix.cin[[2]string{cid, w.In}]
			for _, iw := range d.Wires {
				if iw.From == id {
					wires = append(wires, Wire{From: w.From, Out: w.Out, To: iw.To, In: iw.In})
				}
			}
		case w.From == cid: // port → outside: from what fed the port
			id := ix.cout[[2]string{cid, w.Out}]
			for _, iw := range d.Wires {
				if iw.To == id {
					wires = append(wires, Wire{From: iw.From, Out: iw.Out, To: w.To, In: w.In})
				}
			}
		case ports[w.From] || ports[w.To]: // the inner half: handled above
		default:
			wires = append(wires, w)
		}
	}
	d.Wires = wires
	var removed []string
	d.Nodes = slices.DeleteFunc(d.Nodes, func(nd NodeDoc) bool {
		if nd.ID == cid || ports[nd.ID] {
			removed = append(removed, nd.ID)
			return true
		}
		return false
	})
	for i := range d.Nodes {
		if nd := &d.Nodes[i]; nd.Parent == cid {
			nd.Parent = parent
			nd.X, nd.Y = cx+nd.X-minX, cy+nd.Y-minY
		}
	}
	old := map[string]*instance{}
	for _, id := range removed {
		old[id] = r.insts[id]
		delete(r.insts, id)
	}
	if err := r.commit(d); err != nil {
		for id, in := range old {
			r.insts[id] = in
		}
		undo()
		return err
	}
	for _, in := range old {
		closeNode(in.node)
	}
	return nil
}

// RemovePort removes a cluster's declared port (its input or output node
// id): the wires through it become direct wires again (an implicit port,
// if they still cross the edge). One that joins
// several pins becomes a junction, as in Ungroup.
func (r *Runtime) RemovePort(id string) error {
	r.mu.Lock()
	err := r.removePortLocked(id)
	r.mu.Unlock()
	if err == nil {
		r.emit(Event{Kind: "graph"})
	}
	return err
}

func (r *Runtime) removePortLocked(id string) error {
	d := r.doc.clone()
	nd, _ := d.node(id)
	if nd == nil || (nd.Type != CinType && nd.Type != CoutType) || nd.Parent == "" {
		return fmt.Errorf("%q is not a cluster's input or output", id)
	}
	cid, name, isIn := nd.Parent, portName(nd), nd.Type == CinType
	if portJoins(&d, id) { // it joins several pins: a junction stays
		undo, err := r.portsToJunctions(&d, cid, map[string]bool{id: true})
		if err == nil {
			if err = r.commit(d); err != nil {
				undo()
			}
		}
		return err
	}
	var outer, inner, rest []Wire
	for _, w := range d.Wires {
		switch {
		case isIn && w.To == cid && w.In == name, !isIn && w.From == cid && w.Out == name:
			outer = append(outer, w)
		case isIn && w.From == id, !isIn && w.To == id:
			inner = append(inner, w)
		default:
			rest = append(rest, w)
		}
	}
	for _, iw := range inner {
		for _, ow := range outer {
			if isIn {
				rest = append(rest, Wire{From: ow.From, Out: ow.Out, To: iw.To, In: iw.In})
			} else {
				rest = append(rest, Wire{From: iw.From, Out: iw.Out, To: ow.To, In: ow.In})
			}
		}
	}
	d.Wires = rest
	d.Nodes = slices.DeleteFunc(d.Nodes, func(n NodeDoc) bool { return n.ID == id })
	inst := r.insts[id]
	delete(r.insts, id)
	if err := r.commit(d); err != nil {
		r.insts[id] = inst
		return err
	}
	closeNode(inst.node)
	return nil
}

// portJoins: the group port node id connects pins inside with each other
// (or several outside with several inside), which direct wires wouldn't.
func portJoins(d *Doc, id string) bool {
	nd, _ := d.node(id)
	name, in, out := portName(nd), 0, 0
	for _, w := range d.Wires {
		if w.From == id || w.To == id {
			in++
		}
		if nd.Type == CinType && w.To == nd.Parent && w.In == name || nd.Type == CoutType && w.From == nd.Parent && w.Out == name {
			out++
		}
	}
	return in > 1 && out != 1
}

// portsToJunctions turns port nodes of cluster cid into junctions with
// the same wires. undo puts the old instances back.
func (r *Runtime) portsToJunctions(d *Doc, cid string, ids map[string]bool) (undo func(), err error) {
	old := map[string]*instance{}
	undo = func() {
		for id, in := range old {
			r.insts[id] = in
		}
	}
	for id := range ids {
		nd, _ := d.node(id)
		name, isIn := portName(nd), nd.Type == CinType
		bits := strings.TrimPrefix(nd.Settings["kind"], "pin")
		if bits == "" {
			bits = "1"
		}
		for i := range d.Wires {
			w := &d.Wires[i]
			switch {
			case isIn && w.To == cid && w.In == name:
				w.To, w.In = id, "a"
			case isIn && w.From == id:
				w.Out = "b"
			case !isIn && w.From == cid && w.Out == name:
				w.From, w.Out = id, "b"
			case !isIn && w.To == id:
				w.In = "a"
			}
		}
		nd.Type, nd.Label, nd.Settings = JunctionType, "", map[string]string{"bits": bits}
		inst, err := r.newInstance(nd)
		if err != nil {
			undo()
			return undo, err
		}
		old[id] = r.insts[id]
		r.insts[id] = inst
	}
	return undo, nil
}

// MoveTo moves nodes (all in the same place) into cluster parent ("" =
// the top level), at x, y each (pos; a node not in it keeps its x, y).
// Their wires stay direct wires: one that now crosses a cluster's edge is
// drawn as a dot on it. A wire that went through a port of a cluster the
// nodes leave or enter, to one of them, becomes the direct wire it stood
// for (a node inside a cluster isn't wired through that cluster's own
// port); an input port's value, when nothing outside fed it, goes to the
// input it fed, as in Ungroup.
func (r *Runtime) MoveTo(ids []string, parent string, pos map[string][2]float64) error {
	r.mu.Lock()
	err := r.moveToLocked(ids, parent, pos)
	r.mu.Unlock()
	if err == nil {
		r.emit(Event{Kind: "graph"})
	}
	return err
}

func (r *Runtime) moveToLocked(ids []string, parent string, pos map[string][2]float64) error {
	if len(ids) == 0 {
		return fmt.Errorf("no nodes to move")
	}
	d := r.doc.clone()
	if parent != "" {
		if c, _ := d.node(parent); c == nil || c.Type != ClusterType {
			return fmt.Errorf("%q is not a cluster", parent)
		}
	}
	moved := map[string]bool{}
	from := ""
	for k, id := range ids {
		nd, _ := d.node(id)
		if nd == nil {
			return fmt.Errorf("no node %q", id)
		}
		if nd.Type == CinType || nd.Type == CoutType {
			return fmt.Errorf("a cluster's input or output stays in its cluster")
		}
		if k == 0 {
			from = nd.Parent
		} else if nd.Parent != from {
			return fmt.Errorf("the nodes to move must be in the same place")
		}
		moved[id] = true
	}
	// chain: a place and every cluster around it.
	chain := func(c string) map[string]bool {
		m := map[string]bool{}
		for depth := 0; c != "" && depth < 64; depth++ {
			m[c] = true
			nd, _ := d.node(c)
			if nd == nil {
				break
			}
			c = nd.Parent
		}
		return m
	}
	to := chain(parent)
	for id := range moved {
		if to[id] {
			return fmt.Errorf("a cluster can't go inside itself")
		}
	}
	if parent == from {
		return nil
	}
	left, entered := map[string]bool{}, map[string]bool{}
	old := chain(from)
	for c := range old {
		if !to[c] {
			left[c] = true
		}
	}
	for c := range to {
		if !old[c] {
			entered[c] = true
		}
	}
	// within: a moved node or one inside a moved cluster.
	within := func(id string) bool {
		for depth := 0; id != "" && depth < 64; depth++ {
			if moved[id] {
				return true
			}
			nd, _ := d.node(id)
			if nd == nil || nd.Parent == from {
				return false
			}
			id = nd.Parent
		}
		return false
	}
	port := func(id, typ string) (cluster, name string) {
		if nd, _ := d.node(id); nd != nil && nd.Type == typ {
			return nd.Parent, portName(nd)
		}
		return "", ""
	}
	var setVals []func()
	type portKey struct {
		cluster, name string
		out           bool
	}
	touched := map[portKey]bool{} // ports a moved node stopped using
	// Each pass resolves one port on the way; a wire may pass several
	// (nested clusters), so repeat until nothing changes.
	for pass := 0; pass < 64; pass++ {
		changed := false
		var wires []Wire
		for _, w := range d.Wires {
			if c, name := port(w.From, CinType); c != "" && left[c] && within(w.To) {
				// cluster input → a node leaving: from what fed the input
				changed, touched[portKey{c, name, false}] = true, true
				fed := false
				for _, s := range d.Wires {
					if s.To == c && s.In == name {
						wires, fed = append(wires, Wire{From: s.From, Out: s.Out, To: w.To, In: w.In}), true
					}
				}
				if !fed {
					if a, ok := r.insts[c].params.lookup(name); ok {
						tid, in, v := w.To, w.In, a.Load()
						setVals = append(setVals, func() {
							if t := r.insts[tid]; t != nil {
								t.params.Get(in, v).Store(v)
								if td, _ := r.doc.node(tid); td != nil {
									if td.Params == nil {
										td.Params = map[string]float32{}
									}
									td.Params[in] = v
								}
							}
						})
					}
				}
				continue
			}
			if c, name := port(w.To, CoutType); c != "" && left[c] && within(w.From) {
				// a node leaving → cluster output: to what the output fed
				changed, touched[portKey{c, name, true}] = true, true
				for _, t := range d.Wires {
					if t.From == c && t.Out == name {
						wires = append(wires, Wire{From: w.From, Out: w.Out, To: t.To, In: t.In})
					}
				}
				continue
			}
			if entered[w.To] && within(w.From) {
				// a node entering → the cluster's input: to what the input feeds
				changed = true
				id := indexClusters(&d).cin[[2]string{w.To, w.In}]
				for _, t := range d.Wires {
					if id != "" && t.From == id {
						wires = append(wires, Wire{From: w.From, Out: w.Out, To: t.To, In: t.In})
					}
				}
				continue
			}
			if entered[w.From] && within(w.To) {
				// the cluster's output → a node entering: from what feeds the output
				changed = true
				id := indexClusters(&d).cout[[2]string{w.From, w.Out}]
				for _, s := range d.Wires {
					if id != "" && s.To == id {
						wires = append(wires, Wire{From: s.From, Out: s.Out, To: w.To, In: w.In})
					}
				}
				continue
			}
			wires = append(wires, w)
		}
		d.Wires = wires
		if !changed {
			break
		}
	}
	// A port left with nothing inside: its wires outside carry nothing
	// (the port itself stays: it's the cluster's interface).
	ix := indexClusters(&d)
	d.Wires = slices.DeleteFunc(d.Wires, func(w Wire) bool {
		for k := range touched {
			if !k.out && w.To == k.cluster && w.In == k.name {
				id := ix.cin[[2]string{k.cluster, k.name}]
				return !slices.ContainsFunc(d.Wires, func(x Wire) bool { return x.From == id })
			}
			if k.out && w.From == k.cluster && w.Out == k.name {
				id := ix.cout[[2]string{k.cluster, k.name}]
				return !slices.ContainsFunc(d.Wires, func(x Wire) bool { return x.To == id })
			}
		}
		return false
	})
	// No wire twice.
	seen := map[Wire]bool{}
	d.Wires = slices.DeleteFunc(d.Wires, func(w Wire) bool {
		if seen[w] {
			return true
		}
		seen[w] = true
		return false
	})
	for i := range d.Nodes {
		if nd := &d.Nodes[i]; moved[nd.ID] {
			nd.Parent = parent
			if p, ok := pos[nd.ID]; ok {
				nd.X, nd.Y = p[0], p[1]
			}
		}
	}
	if err := r.commit(d); err != nil {
		return err
	}
	for _, f := range setVals {
		f()
	}
	return nil
}

// Export returns a cluster and everything inside it as a patch of its
// own, for the cluster library. The cluster is its top-level node.
func (r *Runtime) Export(cid string) (Doc, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, _ := r.doc.node(cid)
	if c == nil || c.Type != ClusterType {
		return Doc{}, fmt.Errorf("%q is not a cluster", cid)
	}
	keep := map[string]bool{cid: true}
	for _, id := range descendants(&r.doc, cid) {
		keep[id] = true
	}
	d := r.doc.clone()
	out := Doc{Name: c.Label, Wires: []Wire{}}
	for _, nd := range d.Nodes {
		if keep[nd.ID] {
			if nd.ID == cid {
				nd.Parent, nd.X, nd.Y = "", 0, 0
			}
			out.Nodes = append(out.Nodes, nd)
		}
	}
	for _, w := range d.Wires {
		if keep[w.From] && keep[w.To] {
			out.Wires = append(out.Wires, w)
		}
	}
	return out, nil
}

// Duplicate copies nodes (all in the same place) with everything inside
// the clusters among them, nested ones too, and the wires between the
// copies (not wires from outside), dx, dy away. It returns the copies'
// ids, in the order of ids.
func (r *Runtime) Duplicate(ids []string, dx, dy float64) ([]string, error) {
	r.mu.Lock()
	if len(ids) == 0 {
		r.mu.Unlock()
		return nil, fmt.Errorf("nothing to duplicate")
	}
	keep := map[string]bool{}
	parent := ""
	for i, id := range ids {
		nd, _ := r.doc.node(id)
		if nd == nil {
			r.mu.Unlock()
			return nil, fmt.Errorf("no node %q", id)
		}
		if i == 0 {
			parent = nd.Parent
		} else if nd.Parent != parent {
			r.mu.Unlock()
			return nil, fmt.Errorf("the nodes must be in the same place")
		}
		if nd.Type == CinType || nd.Type == CoutType {
			r.mu.Unlock()
			return nil, fmt.Errorf("a group's port is part of the group: duplicate the group")
		}
		keep[id] = true
		for _, k := range descendants(&r.doc, id) {
			keep[k] = true
		}
	}
	d := r.doc.clone()
	src := Doc{Wires: []Wire{}}
	minX, minY := 1e18, 1e18
	for _, nd := range d.Nodes {
		if keep[nd.ID] {
			src.Nodes = append(src.Nodes, nd)
			if nd.Parent == parent {
				minX, minY = min(minX, nd.X), min(minY, nd.Y)
			}
		}
	}
	for _, w := range d.Wires {
		if keep[w.From] && keep[w.To] {
			src.Wires = append(src.Wires, w)
		}
	}
	first := r.nextID
	_, err := r.insertLocked(src, parent, minX+dx, minY+dy)
	r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	// insertLocked numbers the copies in src's order: map each id to its copy.
	copyOf := map[string]string{}
	for i, nd := range src.Nodes {
		copyOf[nd.ID] = "n" + strconv.Itoa(first+i)
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = copyOf[id]
	}
	r.emit(Event{Kind: "graph"})
	return out, nil
}

// Insert adds a saved piece of patch (e.g. a cluster from the library)
// into cluster parent ("" = top level) at x, y, with fresh node ids. It
// returns the ids its top-level nodes got.
func (r *Runtime) Insert(src Doc, parent string, x, y float64) ([]string, error) {
	r.mu.Lock()
	ids, err := r.insertLocked(src, parent, x, y)
	r.mu.Unlock()
	if err == nil {
		r.emit(Event{Kind: "graph"})
	}
	return ids, err
}

func (r *Runtime) insertLocked(src Doc, parent string, x, y float64) ([]string, error) {
	if parent != "" {
		if p, _ := r.doc.node(parent); p == nil || p.Type != ClusterType {
			return nil, fmt.Errorf("%q is not a cluster", parent)
		}
	}
	src = src.clone()
	newID := map[string]string{}
	for i := range src.Nodes {
		if _, dup := newID[src.Nodes[i].ID]; dup {
			return nil, fmt.Errorf("node id %q appears twice", src.Nodes[i].ID)
		}
		newID[src.Nodes[i].ID] = "n" + strconv.Itoa(r.nextID+i)
	}
	// Every node's chain of parents inside the piece ends (no loops), at
	// a cluster.
	parentOf := map[string]*NodeDoc{}
	for i := range src.Nodes {
		parentOf[src.Nodes[i].ID] = &src.Nodes[i]
	}
	for _, nd := range src.Nodes {
		for k, p := 0, nd.Parent; ; k++ {
			q := parentOf[p]
			if q == nil {
				break
			}
			if q.Type != ClusterType {
				return nil, fmt.Errorf("node %q is inside %q, which is not a group", nd.ID, p)
			}
			if k > len(src.Nodes) {
				return nil, fmt.Errorf("node %q is inside itself", nd.ID)
			}
			p = q.Parent
		}
	}
	// (A group's port only exists inside its group.)
	for _, nd := range src.Nodes {
		if _, in := newID[nd.Parent]; !in && (nd.Type == CinType || nd.Type == CoutType) {
			return nil, fmt.Errorf("a group's port is part of the group: copy the group")
		}
	}
	minX, minY := 1e18, 1e18
	for _, nd := range src.Nodes {
		if newID[nd.Parent] == "" {
			minX, minY = min(minX, nd.X), min(minY, nd.Y)
		}
	}
	d := r.doc.clone()
	var created, roots []string
	fail := func(err error) ([]string, error) {
		for _, id := range created {
			closeNode(r.insts[id].node)
			delete(r.insts, id)
		}
		return nil, err
	}
	for _, nd := range src.Nodes {
		nd.ID = newID[nd.ID]
		if p, ok := newID[nd.Parent]; ok {
			nd.Parent = p
		} else {
			nd.Parent = parent
			nd.X, nd.Y = x+nd.X-minX, y+nd.Y-minY
			roots = append(roots, nd.ID)
		}
		inst, err := r.newInstance(&nd)
		if err != nil {
			return fail(err)
		}
		r.insts[nd.ID] = inst
		created = append(created, nd.ID)
		d.Nodes = append(d.Nodes, nd)
	}
	for _, w := range src.Wires {
		f, t := newID[w.From], newID[w.To]
		if f != "" && t != "" {
			d.Wires = append(d.Wires, Wire{From: f, Out: w.Out, To: t, In: w.In})
		}
	}
	if err := r.commit(d); err != nil {
		return fail(err)
	}
	r.nextID += len(src.Nodes)
	return roots, nil
}

// renamePort follows a cluster input/output node's new label: wires to
// the cluster's port of the old name now use the new one. Caller holds
// mu; d is the doc being edited.
func renamePort(d *Doc, nd *NodeDoc, old, new string) error {
	if nd.Parent == "" || nd.Type != CinType && nd.Type != CoutType {
		return nil
	}
	for _, o := range d.Nodes {
		if o.ID != nd.ID && o.Parent == nd.Parent && o.Type == nd.Type && portName(&o) == new {
			return fmt.Errorf("this cluster already has a port called %q", new)
		}
	}
	for i := range d.Wires {
		w := &d.Wires[i]
		if nd.Type == CinType && w.To == nd.Parent && w.In == old {
			w.In = new
		}
		if nd.Type == CoutType && w.From == nd.Parent && w.Out == old {
			w.Out = new
		}
	}
	return nil
}

// newPortLabel names a new input/output node added to a cluster.
func newPortLabel(d *Doc, parent, typ string) string {
	taken := map[string]bool{}
	for i := range d.Nodes {
		if nd := &d.Nodes[i]; nd.Parent == parent && nd.Type == typ {
			taken[portName(nd)] = true
		}
	}
	base := "in"
	if typ == CoutType {
		base = "out"
	}
	return uniqueName(strings.TrimSpace(base), taken)
}

// PortEnd names one port of one node.
type PortEnd struct {
	Node string `json:"node"`
	Port string `json:"port"`
}

// AddPort gives cluster cid a new declared port, wired on one side, in
// one edit: the end of a wire dragged across the cluster's edge to an
// empty spot. Exactly one of inner (a port of a node inside) and outer
// (a port of a node outside) is set; dir is the port's direction, "in"
// (a Cluster input) or "out" (a Cluster output). The new input/output
// node sits at x, y inside the cluster; the port takes the name of the
// port it's wired to (made unique) and its kind. It returns the id of
// the new node.
func (r *Runtime) AddPort(cid, dir string, inner, outer *PortEnd, x, y float64) (string, error) {
	r.mu.Lock()
	id, err := r.addPortLocked(cid, dir, inner, outer, x, y)
	r.mu.Unlock()
	if err == nil {
		r.emit(Event{Kind: "graph"})
	}
	return id, err
}

func (r *Runtime) addPortLocked(cid, dir string, inner, outer *PortEnd, x, y float64) (string, error) {
	if (inner == nil) == (outer == nil) {
		return "", fmt.Errorf("a new port is wired on one side: inside or outside")
	}
	if dir != "in" && dir != "out" {
		return "", fmt.Errorf("a port is \"in\" or \"out\", not %q", dir)
	}
	if c, _ := r.doc.node(cid); c == nil || c.Type != ClusterType {
		return "", fmt.Errorf("%q is not a cluster", cid)
	} else if IsFrame(c) {
		return "", errFramePorts
	}
	pt := snapshotPorts(r.insts)
	// The port it's wired to: an inner node's input for a cluster input,
	// its output for a cluster output; outside the other way round.
	end, wantOut := inner, dir == "out"
	if outer != nil {
		end, wantOut = outer, dir == "in"
	}
	nd, _ := r.doc.node(end.Node)
	if nd == nil {
		return "", fmt.Errorf("no node %q", end.Node)
	}
	if inside := nd.Parent == cid; inside != (inner != nil) {
		return "", fmt.Errorf("node %s is not %s the cluster", end.Node, map[bool]string{true: "inside", false: "outside"}[inner != nil])
	}
	ps := pt[end.Node].in
	if wantOut {
		ps = pt[end.Node].out
	}
	i, ok := portRef(ps, end.Port)
	if !ok {
		return "", fmt.Errorf("node %s has no %s %q", end.Node, map[bool]string{true: "output", false: "input"}[wantOut], end.Port)
	}
	typ := CinType
	if dir == "out" {
		typ = CoutType
	}
	taken := map[string]bool{}
	for k := range r.doc.Nodes {
		if o := &r.doc.Nodes[k]; o.Parent == cid && o.Type == typ {
			taken[portName(o)] = true
		}
	}
	name := uniqueName(end.Port, taken)
	id := "n" + strconv.Itoa(r.nextID)
	pn := NodeDoc{ID: id, Type: typ, Label: name, Parent: cid, X: x, Y: y, Settings: map[string]string{"kind": ps[i].KindName()}}
	inst, err := r.newInstance(&pn)
	if err != nil {
		return "", err
	}
	var w Wire
	switch {
	case inner != nil && dir == "in":
		w = Wire{From: id, Out: "out", To: inner.Node, In: inner.Port}
	case inner != nil:
		w = Wire{From: inner.Node, Out: inner.Port, To: id, In: "in"}
	case dir == "in":
		w = Wire{From: outer.Node, Out: outer.Port, To: cid, In: name}
	default:
		w = Wire{From: cid, Out: name, To: outer.Node, In: outer.Port}
	}
	r.insts[id] = inst
	d := r.doc.clone()
	d.Nodes = append(d.Nodes, pn)
	d.Wires = append(d.Wires, w)
	if err := r.commit(d); err != nil {
		delete(r.insts, id)
		closeNode(inst.node)
		return "", err
	}
	r.nextID++
	return id, nil
}
