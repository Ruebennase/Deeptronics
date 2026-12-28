package graph

import (
	"math"
	"sync/atomic"
	"time"

	"github.com/Ruebennase/Deeptronics/internal/circuit"
)

// netmap is a circuit built from a patch: the netlist for the simulation
// and the way back, from nets to the wires on the canvas.
type netmap struct {
	nl    circuit.Netlist
	wires []Wire // the active wires, as State lists them
	at    []int  // per wire: the first vertex (pin bit) of its From end
	bits  []int  // per wire: its width
	net   []int32
	parts map[string]*partMap
	// The currents: a tree over the pin bits of every net (see flows).
	verts []vert
	order []int32 // from the roots outwards
}

type partMap struct {
	wrong string // a mistake in its settings
	pins  []circuit.Pin
	first []int // per pin: its first vertex
}

// vert is one bit of one pin.
type vert struct {
	part   string // "" for a group's port
	pin    int32
	parent int32 // the vertex it hangs on (-1: a root)
	wire   int32 // the wire to the parent (-1: none, they are one point)
	along  bool  // the wire runs parent → this (From is the parent's end)
}

type edge struct {
	to, wire int32
	along    bool
}

// netlists counts the circuits built, to number them.
var netlists atomic.Uint64

// buildNetlist finds what is connected to what: wires, group ports,
// splitters, labels.
func buildNetlist(d *Doc, insts map[string]*instance) *netmap {
	nm := &netmap{parts: map[string]*partMap{}}
	nm.nl.ID = netlists.Add(1)
	nm.verts = make([]vert, 0, 4*len(d.Nodes))
	at := make(map[[2]string]int, 4*len(d.Nodes)) // {node, side+pin} → its first vertex
	width := make(map[int]int)
	addPin := func(node, name string, right bool, bits int, part string, pin int) int {
		v := len(nm.verts)
		for i := 0; i < bits; i++ {
			nm.verts = append(nm.verts, vert{part: part, pin: int32(pin), parent: -1, wire: -1})
		}
		key := name
		if right {
			key = "out:" + name
		}
		at[[2]string{node, key}] = v
		width[v] = bits
		return v
	}
	adj := map[int32][]edge{}
	join := func(a, b int, wire int32) {
		adj[int32(a)] = append(adj[int32(a)], edge{int32(b), wire, true})
		adj[int32(b)] = append(adj[int32(b)], edge{int32(a), wire, false})
	}
	type labelBit struct {
		name string
		bit  int
	}
	labels := map[labelBit]int{}
	var grounds []int
	type made struct {
		id string
		el circuit.Element
		pm *partMap
		in *instance
	}
	var parts []made
	for i := range d.Nodes {
		nd := &d.Nodes[i]
		inst := insts[nd.ID]
		if inst == nil {
			continue
		}
		if p, ok := inst.node.(*passNode); ok {
			a := addPin(nd.ID, "in", false, p.bits, "", 0)
			b := addPin(nd.ID, "out", true, p.bits, "", 0)
			for k := 0; k < p.bits; k++ {
				join(a+k, b+k, -1)
			}
			continue
		}
		c, ok := inst.node.(Component)
		if !ok {
			continue
		}
		el := c.Element()
		pm := &partMap{pins: el.Pins()}
		for k, pin := range pm.pins {
			pm.first = append(pm.first, addPin(nd.ID, pin.Name, pin.Right, pin.Width(), nd.ID, k))
		}
		if x, ok := inst.node.(interface{ Problem() string }); ok {
			pm.wrong = x.Problem()
		}
		nm.parts[nd.ID] = pm
		if l, ok := el.(circuit.Linker); ok {
			for _, x := range l.Links() {
				join(pm.first[x[0].Pin]+x[0].Bit, pm.first[x[1].Pin]+x[1].Bit, -1)
			}
		}
		if n, ok := el.(circuit.Namer); ok && n.NetName() != "" {
			for k := 0; k < pm.pins[0].Width(); k++ {
				key := labelBit{n.NetName(), k}
				if first, ok := labels[key]; ok {
					join(first, pm.first[0]+k, -1)
				} else {
					labels[key] = pm.first[0] + k
				}
			}
		}
		if _, ok := el.(circuit.Grounder); ok {
			grounds = append(grounds, pm.first[0])
		}
		parts = append(parts, made{nd.ID, el, pm, inst})
	}

	act, res := activeWiresIn(d, snapshotPorts(insts))
	nm.wires = act
	off := offPorts(d)
	for i, rw := range res {
		a, ok1 := at[[2]string{rw.From, "out:" + rw.Out}]
		b, ok2 := at[[2]string{rw.To, rw.In}]
		if !ok1 || !ok2 {
			nm.at, nm.bits = append(nm.at, -1), append(nm.bits, 0)
			continue
		}
		w := min(width[a], width[b])
		nm.at, nm.bits = append(nm.at, a), append(nm.bits, w)
		if wireOff(off, rw) {
			continue
		}
		for k := 0; k < w; k++ {
			join(a+k, b+k, int32(i))
		}
	}

	// One net per connected set of vertices, found from its root outwards;
	// grounds are roots, so the currents flow towards them.
	nm.net = make([]int32, len(nm.verts))
	for i := range nm.net {
		nm.net[i] = -1
	}
	grow := func(root int) int32 {
		n := int32(nm.nl.Nets)
		nm.nl.Nets++
		nm.net[root] = n
		start := len(nm.order)
		nm.order = append(nm.order, int32(root))
		for i := start; i < len(nm.order); i++ {
			v := nm.order[i]
			for _, e := range adj[v] {
				if nm.net[e.to] >= 0 {
					continue
				}
				nm.net[e.to] = n
				nm.verts[e.to].parent, nm.verts[e.to].wire, nm.verts[e.to].along = v, e.wire, e.along
				nm.order = append(nm.order, e.to)
			}
		}
		return n
	}
	for _, g := range grounds {
		if nm.net[g] < 0 {
			nm.nl.Ground = append(nm.nl.Ground, grow(g))
		}
	}
	for v := range nm.verts {
		if nm.net[v] < 0 {
			grow(v)
		}
	}
	for _, m := range parts {
		p := circuit.Part{ID: m.id, El: m.el}
		for k, pin := range m.pm.pins {
			p.Nets = append(p.Nets, nm.net[m.pm.first[k]:m.pm.first[k]+pin.Width()])
		}
		in, _ := m.in.node.Ports()
		for _, port := range in {
			if port.Kind == Val {
				p.Values = append(p.Values, m.in.params.Get(port.Name, port.Default))
			}
		}
		nm.nl.Parts = append(nm.nl.Parts, p)
	}
	return nm
}

// flows works out the current in every wire (A, in the wire's direction)
// from the currents into the pins: across a tree, each wire carries what
// all pins behind it take. (Where wires form a ring the last one closing
// it counts as carrying nothing: ideal wires don't say how they share.)
func (nm *netmap) flows(rd circuit.Reading) []float64 {
	out := make([]float64, len(nm.wires))
	sum := make([]float64, len(nm.verts))
	any := false
	for id, pm := range nm.parts {
		amps := rd.Amps(id)
		for k, a := range amps {
			if a != 0 {
				sum[pm.first[k]] += a
				any = true
			}
		}
	}
	if !any {
		return out
	}
	for i := len(nm.order) - 1; i >= 0; i-- {
		v := nm.order[i]
		vt := &nm.verts[v]
		if vt.parent < 0 || sum[v] == 0 {
			continue
		}
		sum[vt.parent] += sum[v]
		if vt.wire >= 0 && nm.bits[vt.wire] == 1 {
			if vt.along {
				out[vt.wire] += sum[v]
			} else {
				out[vt.wire] -= sum[v]
			}
		}
	}
	return out
}

// WireView is what a wire carries now.
type WireView struct {
	V float32 // volts; a bus: its number
	A float32 // amperes, in the wire's direction (from → to)
	S uint8   // 1: nothing drives it, 2: two outputs fight, 4: digital
}

// Live is a look at the running circuit.
type Live struct {
	Wires []WireView // as State.Wires
	Nodes map[string]any
}

// Look reads the wires and the nodes in ids (nil: all).
func (r *Runtime) Look(ids map[string]bool) Live {
	for {
		if l, ok := r.look(r.net.Load(), ids); ok {
			return l
		}
		r.settled()
	}
}

// settled waits until an edit that is just being put in is complete.
func (r *Runtime) settled() {
	r.mu.Lock()
	defer r.mu.Unlock()
}

// look reads the circuit nm belongs to; ok false: another one is running.
func (r *Runtime) look(nm *netmap, ids map[string]bool) (l Live, ok bool) {
	l = Live{Wires: make([]WireView, len(nm.wires)), Nodes: map[string]any{}}
	r.sim.Read(func(rd circuit.Reading) {
		if ok = rd.Of(nm.nl.ID); !ok {
			return
		}
		amps := nm.flows(rd)
		for i := range nm.wires {
			if nm.at[i] < 0 {
				continue
			}
			l.Wires[i] = nm.lookAt(rd, nm.at[i], nm.bits[i])
			l.Wires[i].A = float32(amps[i])
		}
		one := func(id string) {
			pm := nm.parts[id]
			if pm == nil {
				return
			}
			// The pins as the card has them: the left ones from the top, then
			// the right ones.
			v := make([]float32, 0, len(pm.pins))
			var i []float32
			a := rd.Amps(id)
			for _, right := range [2]bool{false, true} {
				for k, pin := range pm.pins {
					if pin.Right != right {
						continue
					}
					v = append(v, nm.lookAt(rd, pm.first[k], pin.Width()).V)
					if a != nil {
						i = append(i, float32(a[k]))
					}
				}
			}
			m := map[string]any{"v": v}
			if i != nil {
				m["i"] = i
			}
			if x := rd.View(id); x != nil {
				m["x"] = x
			}
			if pm.wrong != "" {
				m["warn"] = pm.wrong
			} else if w := rd.Trouble(id); w != "" {
				m["warn"] = w
			}
			l.Nodes[id] = m
		}
		if ids == nil {
			for id := range nm.parts {
				one(id)
			}
			return
		}
		for id := range ids {
			one(id)
		}
	})
	return l, ok
}

func (nm *netmap) lookAt(rd circuit.Reading, v, bits int) WireView {
	if bits == 1 {
		n := nm.net[v]
		volts, float, fight := rd.Volts(n)
		w := WireView{V: float32(volts)}
		if !rd.IsAnalog(n) {
			w.S = 4
		}
		if float {
			w.S |= 1
		}
		if fight {
			w.S |= 2
		}
		return w
	}
	var num uint32
	w := WireView{S: 4 | 1}
	for k := 0; k < bits; k++ {
		volts, float, fight := rd.Volts(nm.net[v+k])
		if volts > rd.Vdd()/2 {
			num |= 1 << k
		}
		if !float {
			w.S &^= 1
		}
		if fight {
			w.S |= 2
		}
	}
	w.V = float32(num)
	return w
}

// ---------------------------------------------------------------- time

// pace keeps simulated time in step with real time.
type pace struct {
	ratio AtomicFloat // simulated seconds per real second reached lately
}

// SimState is the simulation's state for the UI.
type SimState struct {
	T       float64 `json:"t"`     // simulated seconds since the start
	Speed   float64 `json:"speed"` // wanted
	Ratio   float32 `json:"ratio"` // reached
	Paused  bool    `json:"paused"`
	Vdd     float64 `json:"vdd"`
	Failing bool    `json:"failing,omitempty"`
}

// SimState returns it.
func (r *Runtime) SimState() SimState {
	st := r.sim.Stats()
	r.mu.Lock()
	sd := r.doc.Sim
	r.mu.Unlock()
	return SimState{T: st.Now, Speed: sd.speed(), Ratio: r.pace.ratio.Load(), Paused: sd.Paused, Vdd: sd.vdd(), Failing: st.Failing}
}

// SetSim changes how the circuit is run.
func (r *Runtime) SetSim(f func(*SimDoc)) {
	r.mu.Lock()
	f(&r.doc.Sim)
	s := &r.doc.Sim
	s.Speed = min(max(s.Speed, 0), 1000)
	if s.Speed > 0 {
		s.Speed = max(s.Speed, 1e-12)
	}
	s.Vdd = min(max(s.Vdd, 0), 30)
	r.sim.SetVdd(s.vdd())
	syncLogicSupply(&r.doc, r.insts)
	r.mu.Unlock()
	r.emit(Event{Kind: "graph"})
}

// StepOnce advances a paused circuit by one event.
func (r *Runtime) StepOnce() { r.sim.Step() }

// Sim is the simulation, for tests and measurements.
func (r *Runtime) Sim() *circuit.Sim { return r.sim }

// RunCircuit advances the circuit until done is closed: every few
// milliseconds by the time that has passed × speed, or as far as the
// computer gets.
func (r *Runtime) RunCircuit(done <-chan struct{}) {
	const tick = 8 * time.Millisecond
	t := time.NewTicker(tick)
	defer t.Stop()
	last := time.Now()
	var ran, real float64
	for {
		select {
		case <-done:
			return
		case <-t.C:
		}
		now := time.Now()
		dt := min(now.Sub(last), 4*tick)
		last = now
		r.mu.Lock()
		sd := r.doc.Sim
		r.mu.Unlock()
		if sd.Paused {
			r.sim.Settle()
			r.pace.ratio.Store(0)
			ran, real = 0, 0
			continue
		}
		speed := sd.speed()
		r.sim.SetAudio(speed, r.sr)
		got := r.sim.Run(circuit.FromSeconds(dt.Seconds()*speed), tick*3/2)
		ran, real = ran+got.Seconds(), real+dt.Seconds()
		if real > 0.3 {
			r.pace.ratio.Store(float32(ran / real))
			ran, real = 0, 0
		}
	}
}

// Probe is a pin to measure ("out:x" for one on the right side).
type Probe struct{ Node, Port string }

// Measure runs the circuit for d simulated seconds (as far as it gets in
// limit) and sums up the voltage at every pin. A bus gives the number on
// it at the end (Last and Mean).
func (r *Runtime) Measure(ps []Probe, d float64, limit time.Duration) ([]circuit.Result, float64, error) {
	r.mu.Lock()
	nm := r.net.Load() // (complete: edits hold the same lock)
	at, width := make([]int, len(ps)), make([]int, len(ps))
	nets := make([]int32, len(ps))
	for i, p := range ps {
		v, w, err := r.vertOf(nm, p)
		if err != nil {
			r.mu.Unlock()
			return nil, 0, err
		}
		at[i], width[i], nets[i] = v, w, nm.net[v]
	}
	r.mu.Unlock()
	res, ran, ok := r.sim.MeasureOf(nm.nl.ID, nets, circuit.FromSeconds(d), limit)
	if !ok { // edited just now: look up the pins again
		return r.Measure(ps, d, limit)
	}
	r.sim.Read(func(rd circuit.Reading) {
		for i := range res {
			if math.IsNaN(res[i].Mean) {
				res[i] = circuit.Result{}
			}
			if width[i] > 1 && rd.Of(nm.nl.ID) {
				n := float64(uint32(nm.lookAt(rd, at[i], width[i]).V))
				res[i] = circuit.Result{Last: n, Mean: n, Min: n, Max: n}
			}
		}
	})
	return res, ran.Seconds(), nil
}

// vertOf finds a pin's first bit and its width (a group's port: what is
// behind it).
func (r *Runtime) vertOf(nm *netmap, p Probe) (int, int, error) {
	name, right := splitSide(p.Port)
	id := p.Node
	if nd, _ := r.doc.node(id); nd == nil {
		return 0, 0, errNoNode(id)
	} else if nd.Type == ClusterType {
		ix := indexClusters(&r.doc)
		in, out := ix.cin[[2]string{id, name}], ix.cout[[2]string{id, name}]
		for i, w := range nm.wires { // any wire at that port shows its net
			if nm.at[i] >= 0 && (w.From == id && w.Out == name || w.To == id && w.In == name ||
				in != "" && w.From == in || out != "" && w.To == out) {
				return nm.at[i], nm.bits[i], nil
			}
		}
		return 0, 0, errNoPin(id, name)
	}
	pm := nm.parts[id]
	if pm == nil {
		return 0, 0, errNoPin(id, name)
	}
	best := -1
	for k, pin := range pm.pins {
		if pin.Name == name && (best < 0 || pin.Right == right) {
			best = k
		}
	}
	if best < 0 {
		return 0, 0, errNoPin(id, name)
	}
	return pm.first[best], pm.pins[best].Width(), nil
}
