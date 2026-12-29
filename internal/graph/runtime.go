package graph

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Ruebennase/Deeptronics/internal/circuit"
)

// Runtime owns the live patch. It is the single source of truth: the UI
// and the AI copilot edit it only through its methods.
//
//   - Edits (AddNode, Connect, …) run on ordinary goroutines under mu.
//     Each one that changes the circuit builds a new netlist and hands it
//     to the simulation (netlist.go), which keeps the state of every part
//     that stays: you can rewire a running circuit.
//   - RunCircuit advances the simulation in step with the wall clock.
//   - Process runs on the audio thread and only plays what loudspeakers
//     in the circuit have put into their queues.
type Runtime struct {
	sr float64

	mu        sync.Mutex
	doc       Doc
	insts     map[string]*instance
	nextID    int
	listeners []func(Event)

	sim  *circuit.Sim
	net  atomic.Pointer[netmap] // where the present circuit's wires and pins are
	taps atomic.Pointer[[]*circuit.Tap]
	pace pace

	outPeak AtomicFloat   // the loudest sample since ReadMaster
	inPeak  AtomicFloat   // the mic's (push-to-talk)
	clips   atomic.Uint64 // samples cut off at full scale

	talk talker // push-to-talk (talk.go)

	hist history // undo and redo (undo.go)

	browse bool // made by Peek: its nodes are only looked at (Ctx.Browse)
}

// Event tells listeners (the WebSocket server) what changed.
type Event struct {
	Kind  string // "graph": structure/layout/settings changed; "param": one value changed; "settings": a node saved its own state
	Node  string
	Param string
	Value float32
	Text  string // "crash": what went wrong
}

// NewRuntime creates an empty patch.
func NewRuntime(sampleRate float64) *Runtime {
	r := &Runtime{sr: sampleRate, insts: map[string]*instance{}, nextID: 1, sim: circuit.NewSim()}
	r.net.Store(&netmap{})
	r.taps.Store(&[]*circuit.Tap{})
	return r
}

// OnEvent registers a listener. Listeners run on the goroutine that made
// the change, after the lock is released.
func (r *Runtime) OnEvent(f func(Event)) {
	r.mu.Lock()
	r.listeners = append(r.listeners, f)
	r.mu.Unlock()
}

func (r *Runtime) emit(e Event) {
	r.mu.Lock()
	ls := slices.Clone(r.listeners)
	r.mu.Unlock()
	for _, f := range ls {
		f(e)
	}
}

// ---------------------------------------------------------------- audio

// Process mixes the circuit's loudspeakers. It is the audio.Processor
// for the engine: no locks, no allocation.
func (r *Runtime) Process(in, outL, outR []float32) {
	if r.talk.on.Load() {
		r.talk.ring.write(in)
	}
	clear(outL)
	for _, t := range *r.taps.Load() {
		t.Mix(outL)
	}
	var inPk, outPk float32
	var clips uint64
	for i := range outL {
		v := Finite(outL[i])
		if v > 1 || v < -1 {
			clips++
		}
		v = max(-1, min(1, v))
		outL[i], outR[i] = v, v
		outPk = max(outPk, abs(v))
	}
	for _, v := range in {
		inPk = max(inPk, abs(v))
	}
	if inPk > r.inPeak.Load() {
		r.inPeak.Store(inPk)
	}
	if outPk > r.outPeak.Load() {
		r.outPeak.Store(outPk)
	}
	if clips > 0 {
		r.clips.Add(clips)
	}
}

func abs(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}

// Master holds the sound meter's readings.
type Master struct {
	InPeak  float32 `json:"inPeak"`
	OutPeak float32 `json:"outPeak"`
	Clips   uint64  `json:"clips"` // total since start
}

// ReadMaster returns the peaks since the last call and resets them.
func (r *Runtime) ReadMaster() Master {
	m := Master{InPeak: r.inPeak.Load(), OutPeak: r.outPeak.Load(), Clips: r.clips.Load()}
	r.inPeak.Store(0)
	r.outPeak.Store(0)
	return m
}

// ---------------------------------------------------------------- edits

// commit makes d the live patch: checks the group ports, builds the
// netlist and hands it to the simulation. Caller holds mu.
func (r *Runtime) commit(d Doc) (err error) {
	// Callers hold the lock: a panic here must become an error, or the
	// lock stays held and the whole program freezes.
	defer func() {
		if x := recover(); x != nil {
			err = fmt.Errorf("internal error building the circuit: %v", x)
		}
	}()
	portKinds(&d, r.insts)
	syncLogicSupply(&d, r.insts)
	syncClusters(&d, r.insts)
	if !r.browse {
		nm := buildNetlist(&d, r.insts)
		r.sim.Load(nm.nl)
		r.net.Store(nm)
		taps := r.sim.Taps()
		r.taps.Store(&taps)
	}
	r.doc = d
	r.sim.SetVdd(d.Sim.vdd())
	return nil
}

// newInstance constructs a node from its patch entry. Caller holds mu.
func (r *Runtime) newInstance(nd *NodeDoc) (*instance, error) {
	info, ok := Lookup(nd.Type)
	if !ok {
		return nil, fmt.Errorf("unknown node type %q", nd.Type)
	}
	params := newParams()
	for _, ps := range info.Params {
		params.Get(ps.Name, ps.Default)
	}
	for k, v := range nd.Params {
		params.Get(k, v).Store(v)
	}
	// (While it is being made nobody has asked for its ports yet: a rebuild
	// then would only fall into the circuit's start, at a random moment.)
	var made atomic.Bool
	defer made.Store(true)
	ctx := &Ctx{Params: params, Browse: r.browse, PortsChanged: func() {
		if made.Load() {
			go r.portsChanged()
		}
	}}
	node, err := info.New(ctx)
	if err != nil {
		return nil, fmt.Errorf("create %s: %w", nd.Type, err)
	}
	if c, ok := node.(Configurable); ok && len(nd.Settings) > 0 {
		// A bad setting (e.g. a missing script file) is shown by the node
		// itself; the node still gets created so the patch stays intact.
		_ = c.Configure(nd.Settings)
	}
	for k, v := range nd.Params {
		if w := withinVolts(node, k, v); w != v {
			nd.Params[k] = w
			params.Get(k, w).Store(w)
		}
	}
	return &instance{info: info, node: node, params: params}, nil
}

func closeNode(n Node) {
	if c, ok := n.(Closer); ok {
		c.Close()
	}
}

// AddNode creates a node of the given type at a canvas position and
// returns its id.
func (r *Runtime) AddNode(typ string, x, y float64) (string, error) {
	return r.AddNodeIn(typ, "", x, y)
}

// AddNodeIn creates a node inside cluster parent ("" = top level). A new
// cluster input or output gets a port name of its own.
func (r *Runtime) AddNodeIn(typ, parent string, x, y float64) (string, error) {
	return r.AddNodeWith(typ, parent, x, y, nil)
}

// AddNodeWith is AddNodeIn with settings of its own (over the type's
// defaults), in the same edit: a new group port arrives with its kind
// and fixed, never shown for a moment as a plain one.
func (r *Runtime) AddNodeWith(typ, parent string, x, y float64, settings map[string]string) (string, error) {
	r.mu.Lock()
	if parent != "" {
		if p, _ := r.doc.node(parent); p == nil || p.Type != ClusterType {
			r.mu.Unlock()
			return "", fmt.Errorf("%q is not a cluster", parent)
		}
	}
	id := "n" + strconv.Itoa(r.nextID)
	nd := NodeDoc{ID: id, Type: typ, X: x, Y: y, Parent: parent, Settings: maps.Clone(settings)}
	withDefaults(&nd)
	if parent != "" && (typ == CinType || typ == CoutType) {
		nd.Label = newPortLabel(&r.doc, parent, typ)
	}
	inst, err := r.newInstance(&nd)
	if err == nil && len(settings) > 0 {
		// (settings asked for are checked: newInstance lets a saved
		// patch's odd ones pass)
		if c, ok := inst.node.(Configurable); ok {
			if err = c.Configure(nd.Settings); err != nil {
				closeNode(inst.node)
			}
		}
	}
	if err != nil {
		r.mu.Unlock()
		return "", err
	}
	r.insts[id] = inst
	d := r.doc.clone()
	d.Nodes = append(d.Nodes, nd)
	if err := r.commit(d); err != nil {
		delete(r.insts, id)
		r.mu.Unlock()
		closeNode(inst.node)
		return "", err
	}
	r.nextID++
	r.mu.Unlock()
	r.emit(Event{Kind: "graph"})
	return id, nil
}

// RemoveNode deletes a node and every wire touching it. Removing a
// cluster removes everything inside it.
func (r *Runtime) RemoveNode(id string) error {
	r.mu.Lock()
	if _, ok := r.insts[id]; !ok {
		r.mu.Unlock()
		return fmt.Errorf("no node %q", id)
	}
	gone := map[string]bool{id: true}
	for _, k := range descendants(&r.doc, id) {
		gone[k] = true
	}
	d := r.doc.clone()
	d.Nodes = slices.DeleteFunc(d.Nodes, func(n NodeDoc) bool { return gone[n.ID] })
	d.Wires = slices.DeleteFunc(d.Wires, func(w Wire) bool { return gone[w.From] || gone[w.To] })
	old := map[string]*instance{}
	for k := range gone {
		old[k] = r.insts[k]
		delete(r.insts, k)
	}
	if err := r.commit(d); err != nil { // can't really fail: removing can't create a loop
		for k, in := range old {
			r.insts[k] = in
		}
		r.mu.Unlock()
		return err
	}
	r.mu.Unlock()
	for _, in := range old {
		closeNode(in.node)
	}
	r.emit(Event{Kind: "graph"})
	return nil
}

// Connect joins two pins with a wire.
func (r *Runtime) Connect(w Wire) error {
	r.mu.Lock()
	err := r.connectLocked(w)
	r.mu.Unlock()
	if err == nil {
		r.emit(Event{Kind: "graph"})
	}
	return err
}

func (r *Runtime) connectLocked(w Wire) error {
	if slices.Contains(r.doc.Wires, w) {
		return nil
	}
	if err := checkWire(w, r.insts); err != nil {
		return err
	}
	d := r.doc.clone()
	d.Wires = append(d.Wires, w)
	return r.commit(d)
}

// Join connects two pins that sit on the same side of their cards (Port
// "x" on the left, "out:x" on the right; different sides are an ordinary
// wire). Wires run from a right pin to a left pin, so two pins of a side
// meet at a third: one of them may already be wired to a pin across; else
// a junction dot is put between them.
func (r *Runtime) Join(a, b PortEnd) error {
	r.mu.Lock()
	err := r.joinLocked(a, b)
	r.mu.Unlock()
	if err == nil {
		r.emit(Event{Kind: "graph"})
	}
	return err
}

func (r *Runtime) joinLocked(a, b PortEnd) error {
	an, ar := splitSide(a.Port)
	bn, br := splitSide(b.Port)
	if ar != br {
		if br {
			a, an, b, bn = b, bn, a, an
		}
		return r.connectLocked(Wire{From: a.Node, Out: an, To: b.Node, In: bn})
	}
	if a.Node == b.Node && (a == b || r.isJunction(a.Node)) {
		return fmt.Errorf("that is the same pin")
	}
	// A junction is one point: a wire may leave it on either side.
	for _, e := range []*PortEnd{&a, &b} {
		if !r.isJunction(e.Node) {
			continue
		}
		if e.Port = "out:b"; ar {
			e.Port = "a"
		}
		return r.joinLocked(a, b)
	}
	pin := func(e PortEnd, name string) (Port, error) {
		in := r.insts[e.Node]
		if in == nil {
			return Port{}, fmt.Errorf("no node %q", e.Node)
		}
		ps, outs := in.node.Ports()
		if ar {
			ps = outs
		}
		i, ok := portRef(ps, name)
		if !ok || ps[i].Kind != Pin {
			return Port{}, fmt.Errorf("node %s has no pin %q", e.Node, name)
		}
		return ps[i], nil
	}
	pa, err := pin(a, an)
	if err != nil {
		return err
	}
	pb, err := pin(b, bn)
	if err != nil {
		return err
	}
	if !pa.Blank && !pb.Blank && pa.Width() != pb.Width() {
		return fmt.Errorf("%s has %d bit(s) but %s has %d: use a splitter or a joiner between them", an, pa.Width(), bn, pb.Width())
	}
	for _, w := range r.doc.Wires { // one of them already leads across
		switch {
		case ar && w.From == a.Node && w.Out == an:
			return r.connectLocked(Wire{From: b.Node, Out: bn, To: w.To, In: w.In})
		case ar && w.From == b.Node && w.Out == bn:
			return r.connectLocked(Wire{From: a.Node, Out: an, To: w.To, In: w.In})
		case !ar && w.To == a.Node && w.In == an:
			return r.connectLocked(Wire{From: w.From, Out: w.Out, To: b.Node, In: bn})
		case !ar && w.To == b.Node && w.In == bn:
			return r.connectLocked(Wire{From: w.From, Out: w.Out, To: a.Node, In: an})
		}
	}
	na, _ := r.doc.node(a.Node)
	nb, _ := r.doc.node(b.Node)
	x, y := na.X-120, (na.Y+nb.Y)/2
	if na.Parent != nb.Parent {
		y = na.Y
	}
	if ar {
		x = na.X + 260
	}
	nd := NodeDoc{ID: "n" + strconv.Itoa(r.nextID), Type: JunctionType, Parent: na.Parent, X: x, Y: y,
		Settings: map[string]string{"bits": strconv.Itoa(max(pa.Width(), pb.Width()))}}
	withDefaults(&nd)
	inst, err := r.newInstance(&nd)
	if err != nil {
		return err
	}
	r.insts[nd.ID] = inst
	d := r.doc.clone()
	d.Nodes = append(d.Nodes, nd)
	if ar {
		d.Wires = append(d.Wires, Wire{From: a.Node, Out: an, To: nd.ID, In: "a"}, Wire{From: b.Node, Out: bn, To: nd.ID, In: "a"})
	} else {
		d.Wires = append(d.Wires, Wire{From: nd.ID, Out: "b", To: a.Node, In: an}, Wire{From: nd.ID, Out: "b", To: b.Node, In: bn})
	}
	if err := r.commit(d); err != nil {
		delete(r.insts, nd.ID)
		return err
	}
	r.nextID++
	return nil
}

// JunctionType is the registry name of the junction dot.
const JunctionType = "junction"

func (r *Runtime) isJunction(id string) bool {
	nd, _ := r.doc.node(id)
	return nd != nil && nd.Type == JunctionType
}

// RemoveLone removes those of the nodes that are junctions without a
// wire: a layout would move them to where nobody finds them.
func (r *Runtime) RemoveLone(ids []string) error {
	for _, id := range ids {
		r.mu.Lock()
		lone := r.isJunction(id) && !slices.ContainsFunc(r.doc.Wires, func(w Wire) bool { return w.From == id || w.To == id })
		r.mu.Unlock()
		if !lone {
			continue
		}
		if err := r.RemoveNode(id); err != nil {
			return err
		}
	}
	return nil
}

// withinVolts keeps a voltage in its range, whoever sets it (the page, the
// tutor, a file): Deeptronics is for low voltages. (Other values may go
// beyond their useful range.)
func withinVolts(n Node, name string, v float32) float32 {
	in, _ := n.Ports()
	if i, ok := portRef(in, name); ok && in[i].Unit == "V" && in[i].Max > in[i].Min {
		return min(max(v, in[i].Min), in[i].Max)
	}
	return v
}

// Event passes a press that is no lasting value (a key typed on a
// terminal) to a part.
func (r *Runtime) Event(id, name string, args map[string]float64) error {
	return r.sim.Event(id, name, args)
}

// Disconnect removes a wire.
func (r *Runtime) Disconnect(w Wire) error {
	r.mu.Lock()
	d := r.doc.clone()
	n := len(d.Wires)
	d.Wires = slices.DeleteFunc(d.Wires, func(x Wire) bool { return x == w })
	if len(d.Wires) == n {
		r.mu.Unlock()
		return fmt.Errorf("no such wire")
	}
	err := r.commit(d)
	r.mu.Unlock()
	if err == nil {
		r.emit(Event{Kind: "graph"})
	}
	return err
}

// SetParam changes a live value (a slider position, an unconnected
// input's default). No recompile: the audio thread just reads the new
// value on its next block.
func (r *Runtime) SetParam(id, name string, v float32) error { return r.setParam(id, name, v, false) }

// setParam: own is true for a value the node sets itself (Ctx.SetParam:
// learned or played, not undone).
func (r *Runtime) setParam(id, name string, v float32, own bool) error {
	r.mu.Lock()
	inst, ok := r.insts[id]
	if !ok {
		r.mu.Unlock()
		return fmt.Errorf("no node %q", id)
	}
	a, ok := inst.params.lookup(name)
	if !ok {
		r.mu.Unlock()
		return fmt.Errorf("node %s has no parameter %q", id, name)
	}
	v = withinVolts(inst.node, name, Finite(v))
	nd, _ := r.doc.node(id)
	if _, had := nd.Params[name]; !had {
		r.hist.fillParam(id, name, a.Load()) // (undo puts the old value back)
	}
	a.Store(v)
	if nd.Params == nil {
		nd.Params = map[string]float32{}
	}
	nd.Params[name] = v
	if own || playing(inst, name) {
		r.hist.carryParam(id, name, v)
	}
	r.mu.Unlock()
	r.emit(Event{Kind: "param", Node: id, Param: name, Value: v})
	return nil
}

// Configure changes a node's text settings (e.g. which script file it runs).
func (r *Runtime) Configure(id string, settings map[string]string) error {
	r.mu.Lock()
	inst, ok := r.insts[id]
	if !ok {
		r.mu.Unlock()
		return fmt.Errorf("no node %q", id)
	}
	c, ok := inst.node.(Configurable)
	if !ok {
		r.mu.Unlock()
		return fmt.Errorf("node %s has no settings", id)
	}
	nd, _ := r.doc.node(id)
	// A cluster's settings are switches (opaque, frame, tint): a refused
	// one is not kept. (Other nodes keep a refused text, so you can fix
	// the typo where you made it.)
	if nd.Type == ClusterType {
		next := maps.Clone(nd.Settings)
		if next == nil {
			next = map[string]string{}
		}
		maps.Copy(next, settings)
		if err := c.Configure(next); err != nil {
			r.mu.Unlock()
			return err
		}
	}
	if nd.Settings == nil {
		nd.Settings = map[string]string{}
	}
	for k, v := range settings {
		nd.Settings[k] = v
	}
	err := c.Configure(nd.Settings)
	r.mu.Unlock()
	r.emit(Event{Kind: "graph"})
	return err
}

// Move sets a node's canvas position. Moving a cluster input or output
// can change the order of the cluster's ports.
func (r *Runtime) Move(id string, x, y float64) error {
	return r.editPort(id, func(nd *NodeDoc, _ *Doc) error { nd.X, nd.Y = x, y; return nil })
}

// MoveMany sets several positions at once (a layout), as one change.
func (r *Runtime) MoveMany(pos map[string][2]float64) error {
	r.mu.Lock()
	err := r.moveLocked(pos, nil)
	r.mu.Unlock()
	if err == nil {
		r.emit(Event{Kind: "graph"})
	}
	return err
}

// moveLocked sets positions, and applies also (if not nil) to the same
// new patch. Caller holds mu.
func (r *Runtime) moveLocked(pos map[string][2]float64, also func(*Doc)) error {
	d := r.doc.clone()
	ports := false
	for id, p := range pos {
		nd, _ := d.node(id)
		if nd == nil {
			return fmt.Errorf("no node %q", id)
		}
		nd.X, nd.Y = p[0], p[1]
		ports = ports || nd.Type == CinType || nd.Type == CoutType
	}
	if also != nil {
		also(&d)
	}
	if ports {
		return r.commit(d) // cluster port order follows the input/output nodes
	}
	r.doc = d
	return nil
}

// SetLabel names a node (shown instead of its type, e.g. "Volume"). For a
// cluster input or output the label is the port's name: wires to the
// port follow the rename.
func (r *Runtime) SetLabel(id, label string) error {
	return r.editPort(id, func(nd *NodeDoc, d *Doc) error {
		old := portName(nd)
		nd.Label = strings.TrimSpace(label)
		return renamePort(d, nd, old, portName(nd))
	})
}

// MaxNote caps a card's note.
const MaxNote = 4000

// SetNote sets the text written on a node's card ("" removes it).
// Display only: no recompile.
func (r *Runtime) SetNote(id, note string) error {
	note = strings.TrimRight(note, " \n\t")
	if len(note) > MaxNote {
		return fmt.Errorf("a note is at most %d characters", MaxNote)
	}
	r.mu.Lock()
	nd, _ := r.doc.node(id)
	if nd == nil {
		r.mu.Unlock()
		return fmt.Errorf("no node %q", id)
	}
	nd.Note = note
	r.mu.Unlock()
	r.emit(Event{Kind: "graph"})
	return nil
}

// SetPortOff switches a port off (off true) or on again (NodeDoc.Off):
// its wires stay but carry nothing. port is an input's name, or
// "out:" + an output's name; a group's port is switched on its input or
// output node inside.
func (r *Runtime) SetPortOff(id, port string, off bool) error {
	r.mu.Lock()
	d := r.doc.clone()
	nd, _ := d.node(id)
	if nd == nil {
		r.mu.Unlock()
		return fmt.Errorf("no node %q", id)
	}
	in, out := r.insts[id].node.Ports()
	name, isOut := strings.CutPrefix(port, "out:")
	has := func(ps []Port) bool { return slices.ContainsFunc(ps, func(p Port) bool { return p.Name == name }) }
	if (isOut && !has(out)) || (!isOut && !has(in)) {
		r.mu.Unlock()
		return fmt.Errorf("%s has no port %q", id, port)
	}
	if nd.Type == ClusterType {
		ix := indexClusters(&d)
		m, key := ix.cin, "in"
		if isOut {
			m, key = ix.cout, "out:out"
		}
		pid, ok := m[[2]string{id, name}]
		if !ok {
			r.mu.Unlock()
			return fmt.Errorf("group %s: no node behind port %q", id, name)
		}
		nd, _ = d.node(pid)
		port = key
	}
	nd.Off = slices.DeleteFunc(slices.Clone(nd.Off), func(k string) bool { return k == port })
	if off {
		nd.Off = append(nd.Off, port)
	}
	if len(nd.Off) == 0 {
		nd.Off = nil
	}
	err := r.commit(d)
	r.mu.Unlock()
	if err == nil {
		r.emit(Event{Kind: "graph"})
	}
	return err
}

// SetOnCard shows a node's widget on its group's folded card too, or not
// (Doc.OnCard). Display only: no recompile.
func (r *Runtime) SetOnCard(id string, on bool) error {
	r.mu.Lock()
	nd, _ := r.doc.node(id)
	if nd == nil {
		r.mu.Unlock()
		return fmt.Errorf("no node %q", id)
	}
	nd.OnCard = on
	r.mu.Unlock()
	r.emit(Event{Kind: "graph"})
	return nil
}

// SetUnfolded draws a cluster open in place or folded, with the layout
// that goes with it (pos, as in MoveMany), as one change: the UI never
// sees the fold without its layout. Display only: no recompile unless a
// cluster input/output moved (their order is the ports' order).
func (r *Runtime) SetUnfolded(id string, unfolded bool, pos map[string][2]float64) error {
	r.mu.Lock()
	if nd, _ := r.doc.node(id); nd == nil || nd.Type != ClusterType {
		r.mu.Unlock()
		return fmt.Errorf("%q is not a cluster", id)
	} else if IsFrame(nd) && !unfolded {
		r.mu.Unlock()
		return fmt.Errorf("a frame is always open")
	}
	err := r.moveLocked(pos, func(d *Doc) {
		nd, _ := d.node(id)
		nd.Unfolded = unfolded
	})
	r.mu.Unlock()
	if err == nil {
		r.emit(Event{Kind: "graph"})
	}
	return err
}

// SetCardSize sizes a folded cluster's miniature by hand (0, 0 = the
// default size). Display only: no recompile.
func (r *Runtime) SetCardSize(id string, w, h float64) error {
	if w < 0 || h < 0 || w > 4000 || h > 4000 {
		return fmt.Errorf("card size %v × %v out of range", w, h)
	}
	r.mu.Lock()
	nd, _ := r.doc.node(id)
	if nd == nil || nd.Type != ClusterType {
		r.mu.Unlock()
		return fmt.Errorf("%q is not a cluster", id)
	}
	nd.CardW, nd.CardH = w, h
	r.mu.Unlock()
	r.emit(Event{Kind: "graph"})
	return nil
}

// editPort edits a node; for cluster inputs/outputs it recompiles, as
// the cluster's ports change.
func (r *Runtime) editPort(id string, f func(*NodeDoc, *Doc) error) error {
	r.mu.Lock()
	nd, _ := r.doc.node(id)
	if nd == nil {
		r.mu.Unlock()
		return fmt.Errorf("no node %q", id)
	}
	if nd.Type != CinType && nd.Type != CoutType || nd.Parent == "" {
		err := f(nd, &r.doc)
		r.mu.Unlock()
		if err == nil {
			r.emit(Event{Kind: "graph"})
		}
		return err
	}
	d := r.doc.clone()
	nd, _ = d.node(id)
	err := f(nd, &d)
	if err == nil {
		err = r.commit(d)
	}
	r.mu.Unlock()
	if err == nil {
		r.emit(Event{Kind: "graph"})
	}
	return err
}

func (r *Runtime) editDoc(id string, f func(*NodeDoc)) error {
	r.mu.Lock()
	nd, _ := r.doc.node(id)
	if nd == nil {
		r.mu.Unlock()
		return fmt.Errorf("no node %q", id)
	}
	f(nd)
	r.mu.Unlock()
	r.emit(Event{Kind: "graph"})
	return nil
}

// withDefaults fills in the settings a node's type gives every new node
// (TypeInfo.Defaults) where the node has none of its own.
func withDefaults(nd *NodeDoc) {
	t := registry[nd.Type]
	if t == nil {
		return
	}
	for k, v := range t.Defaults {
		if _, ok := nd.Settings[k]; ok {
			continue
		}
		if nd.Settings == nil {
			nd.Settings = map[string]string{}
		}
		nd.Settings[k] = v
	}
}

// Load replaces the whole graph with a patch. If the patch is invalid the
// current graph keeps running unchanged.
func (r *Runtime) Load(d Doc) error {
	r.mu.Lock()
	d = d.clone()
	insts := make(map[string]*instance, len(d.Nodes))
	fail := func(err error) error {
		r.mu.Unlock()
		for _, in := range insts {
			closeNode(in.node)
		}
		return err
	}
	next := 1
	for i := range d.Nodes {
		nd := &d.Nodes[i]
		if _, dup := insts[nd.ID]; dup || nd.ID == "" {
			return fail(fmt.Errorf("missing or duplicate node id %q", nd.ID))
		}
		withDefaults(nd) // a patch from before a setting had a default
		inst, err := r.newInstance(nd)
		if err != nil {
			return fail(err)
		}
		insts[nd.ID] = inst
		if n, err := strconv.Atoi(strings.TrimPrefix(nd.ID, "n")); err == nil && n >= next {
			next = n + 1
		}
	}
	// A node whose cluster is missing (or that is its own ancestor) moves
	// to the top level rather than vanish.
	for i := range d.Nodes {
		nd := &d.Nodes[i]
		if p, _ := d.node(nd.Parent); nd.Parent != "" && (p == nil || p.Type != ClusterType || depth(&d, nd.ID) >= 64) {
			nd.Parent = ""
		}
	}
	// Wires to nodes that don't exist are garbage; wires to ports that
	// don't exist (yet) are kept, see activeWires.
	d.Wires = slices.DeleteFunc(d.Wires, func(w Wire) bool { return insts[w.From] == nil || insts[w.To] == nil })
	old, oldNext := r.insts, r.nextID
	r.insts, r.nextID = insts, next
	r.sim.Reset() // (another circuit: its time starts at 0)
	if err := r.commit(d); err != nil {
		r.insts, r.nextID = old, oldNext
		return fail(err)
	}
	r.resetHistoryLocked() // another patch: its own history
	r.mu.Unlock()
	for _, in := range old {
		closeNode(in.node)
	}
	r.emit(Event{Kind: "graph"})
	return nil
}

// Peek shows a saved patch as the UI would (its nodes, their ports and
// values, the wires), for a read-only browse window: its nodes are made
// with Ctx.Browse (nothing outside them is touched), never run, and
// stopped again before it returns.
func Peek(d Doc) (State, error) {
	r := NewRuntime(48000)
	r.browse = true
	defer r.Close()
	if err := r.Load(d); err != nil {
		return State{}, err
	}
	return r.State(), nil
}

// Close stops every node (script goroutines and so on).
func (r *Runtime) Close() {
	r.mu.Lock()
	insts := r.insts
	r.insts = map[string]*instance{}
	r.doc = Doc{}
	r.sim.Load(circuit.Netlist{})
	r.net.Store(&netmap{})
	r.taps.Store(&[]*circuit.Tap{})
	r.mu.Unlock()
	for _, in := range insts {
		closeNode(in.node)
	}
}

// portsChanged recompiles after a node changed its ports (a script was
// edited). Wires to ports that vanished go dormant; wires to ports that
// (re)appeared come back to life.
func (r *Runtime) portsChanged() {
	r.mu.Lock()
	err := r.commit(r.doc.clone())
	r.mu.Unlock()
	if err == nil {
		r.emit(Event{Kind: "graph"})
	}
}

// ---------------------------------------------------------------- reads

// Doc returns a copy of the current patch, with live param values.
func (r *Runtime) Doc() Doc {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.doc.clone()
}

// PortState is a port as the UI sees it.
type PortState struct {
	Name      string   `json:"name"`
	Kind      Kind     `json:"kind"`
	Connected bool     `json:"connected"`
	Value     *float32 `json:"value,omitempty"` // unconnected control input: its editable default
	Min       float32  `json:"min"`
	Max       float32  `json:"max"`
	Log       bool     `json:"log,omitempty"`
	Unit      string   `json:"unit,omitempty"`
	Bits      int      `json:"bits,omitempty"` // a bus: its width
	Options   []string `json:"options,omitempty"`
	Group     string   `json:"group,omitempty"`
	Blank     bool     `json:"blank,omitempty"` // a cluster port without a kind yet (any wire fits)
	Off       bool     `json:"off,omitempty"`   // switched off by hand: its wires carry nothing
}

// NodeState is a node as the UI sees it.
type NodeState struct {
	ID         string             `json:"id"`
	Parent     string             `json:"parent,omitempty"`
	Unfolded   bool               `json:"unfolded,omitempty"`
	CardW      float64            `json:"cardw,omitempty"`
	CardH      float64            `json:"cardh,omitempty"`
	Type       string             `json:"type"`
	Title      string             `json:"title"`
	Label      string             `json:"label,omitempty"`
	Note       string             `json:"note,omitempty"`
	OnCard     bool               `json:"oncard,omitempty"`
	UI         string             `json:"ui,omitempty"`
	X          float64            `json:"x"`
	Y          float64            `json:"y"`
	Inputs     []PortState        `json:"inputs"`
	Outputs    []PortState        `json:"outputs"`
	Params     map[string]float32 `json:"params"`
	ParamSpecs []ParamSpec        `json:"paramSpecs"`
	Settings   map[string]string  `json:"settings"`
	// Stored: the values set on it, as the patch file keeps them (wired
	// inputs' too), for copying it exactly (⌘C).
	Stored map[string]float32 `json:"stored,omitempty"`
	// Closed: what a group opened by "Look inside" was before.
	Closed *ClosedPart `json:"closed,omitempty"`
}

// State is the whole graph as the UI sees it.
type State struct {
	Nodes []NodeState `json:"nodes"`
	Sim   SimDoc      `json:"sim"`
	Wires []Wire      `json:"wires"`
	// Off: those of Wires that carry nothing (a port they end at is off).
	Off []Wire `json:"off,omitempty"`
	// Dead: wires in the patch that are not in Wires, and why (a port
	// renamed or removed since): the UI shows them so they can be deleted.
	Dead []DeadWire `json:"dead,omitempty"`
	// Undo and Redo name the steps ⌘Z and ⇧⌘Z would take ("" none);
	// Restored counts undos and redos, so the UI shows a restored patch
	// as it was, without laying it out again.
	Undo     string `json:"undo,omitempty"`
	Redo     string `json:"redo,omitempty"`
	Restored int    `json:"restored"`
}

// State returns a snapshot for the UI.
func (r *Runtime) State() State {
	r.mu.Lock()
	defer r.mu.Unlock()
	active := activeWires(&r.doc, r.insts)
	s := State{Sim: r.doc.Sim, Nodes: []NodeState{}, Wires: active, Off: offWires(&r.doc, active), Dead: deadWires(&r.doc, r.insts)}
	s.Undo, s.Redo, s.Restored = r.undoStateLocked()
	if s.Wires == nil {
		s.Wires = []Wire{}
	}
	ix, offp := indexClusters(&r.doc), offPorts(&r.doc)
	// portOff: a port as the UI shows it is off (a group's: on its node
	// inside).
	portOff := func(nd *NodeDoc, key string) bool {
		if nd.Type == ClusterType {
			name, isOut := strings.CutPrefix(key, "out:")
			if isOut {
				return offp[[2]string{ix.cout[[2]string{nd.ID, name}], "out:out"}]
			}
			return offp[[2]string{ix.cin[[2]string{nd.ID, name}], "in"}]
		}
		return offp[[2]string{nd.ID, key}]
	}
	connected := map[[2]string]bool{}
	for _, w := range active {
		connected[[2]string{w.To, w.In}] = true
		connected[[2]string{w.From, "out:" + w.Out}] = true
	}
	for _, nd := range r.doc.Nodes {
		inst := r.insts[nd.ID]
		in, out := inst.node.Ports()
		title := inst.info.Title
		if IsFrame(&nd) {
			title = "Frame"
		}
		ns := NodeState{
			ID: nd.ID, Parent: nd.Parent, Unfolded: nd.Unfolded, CardW: nd.CardW, CardH: nd.CardH, Type: nd.Type, Title: title, Label: nd.Label, Note: nd.Note, OnCard: nd.OnCard, UI: inst.info.UI,
			X: nd.X, Y: nd.Y, Params: map[string]float32{}, ParamSpecs: inst.info.Params,
			Settings: cloneMap(nd.Settings), Stored: maps.Clone(nd.Params), Closed: nd.Closed.clone(),
			// Empty lists, not nil: JSON encodes nil as null, which the
			// browser would have to special-case everywhere.
			Inputs: []PortState{}, Outputs: []PortState{},
		}
		if ns.ParamSpecs == nil {
			ns.ParamSpecs = []ParamSpec{}
		}
		if ns.Settings == nil {
			ns.Settings = map[string]string{}
		}
		for _, p := range in {
			ps := PortState{Name: p.Name, Kind: p.Kind, Min: p.Min, Max: p.Max, Log: p.Log, Unit: p.Unit, Bits: p.Bits, Options: p.Options, Group: p.Group,
				Blank: p.Blank, Connected: connected[[2]string{nd.ID, p.Name}], Off: portOff(&nd, p.Name)}
			if p.Kind == Val {
				v := inst.params.Get(p.Name, p.Default).Load()
				ps.Value = &v
			}
			ns.Inputs = append(ns.Inputs, ps)
		}
		for _, p := range out {
			ns.Outputs = append(ns.Outputs, PortState{Name: p.Name, Kind: p.Kind, Bits: p.Bits, Blank: p.Blank,
				Connected: connected[[2]string{nd.ID, "out:" + p.Name}], Off: portOff(&nd, "out:"+p.Name)})
		}
		for _, ps := range inst.info.Params {
			ns.Params[ps.Name] = inst.params.Get(ps.Name, ps.Default).Load()
		}
		s.Nodes = append(s.Nodes, ns)
	}
	return s
}

// TypeSummary is a node type as the add-node menu sees it.
type TypeSummary struct {
	Name     string    `json:"name"`
	Title    string    `json:"title"`
	Category string    `json:"category"`
	Doc      string    `json:"doc"`
	Choices  []Choice  `json:"choices,omitempty"` // settings that are menus on the card
	Opens    bool      `json:"opens,omitempty"`   // "Look inside" has a plan for it
	Help     *TypeHelp `json:"help,omitempty"`    // explanations for tooltips (see ParseHelp)
}

// Catalog lists the registered node types for the UI.
func Catalog() []TypeSummary {
	var c []TypeSummary
	for _, t := range Types() {
		ts := TypeSummary{Name: t.Name, Title: t.Title, Category: t.Category, Doc: t.Doc, Choices: t.Choices, Opens: canOpen[t.Name]}
		if h, ok := HelpFor(t.Name); ok {
			ts.Help = &h
		}
		c = append(c, ts)
	}
	return c
}
