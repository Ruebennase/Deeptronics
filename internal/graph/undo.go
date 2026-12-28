package graph

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"time"
)

// Undo and redo.
//
// The engine keeps the history, so every browser window and the copilot
// share it. A step is the whole patch as it was before an edit (patches
// are small next to the memory a Mac has; 200 steps of a big patch are a
// few MB). Undo puts that patch back without rebuilding the circuit: parts
// that are in both keep running (a counter keeps its count, a RAM its
// contents); only nodes added or removed since come and go.
//
// What makes a step is decided where the edit comes from: Checkpoint
// marks the start of one (the server, before a command from a browser;
// the copilot, before a request). Edits until the next checkpoint
// belong to it, so an automatic layout after an edit, sent without a
// checkpoint, is undone with the edit. Checkpoints with the same key
// close together are one step: a slider drag, typing into one text.
//
// Not undone (carried into every step instead): what a node keeps by
// itself (SaveSetting, and values it sets itself).

// MaxUndo is how many steps the history keeps.
const MaxUndo = 200

// mergeGap: checkpoints with the same key at most this far apart are
// one step (the messages of one drag come every few ms).
const mergeGap = 1500 * time.Millisecond

var errNothing = errors.New("nothing to undo")
var errNothingRedo = errors.New("nothing to redo")

type undoStep struct {
	doc   Doc
	label string
}

type history struct {
	undo, redo []undoStep
	base       Doc  // the patch as the open step found it
	baseSet    bool // (false: no step open yet)
	label, key string
	at         time.Time
	restored   int // bumped by every undo and redo (State.Restored)
	// fresh: an undo or redo, and no edit since. Changes that come
	// without a checkpoint now (the page laying the restored patch out)
	// belong to the restored patch, not to a new step: one would drop
	// what there is to redo.
	fresh bool
}

// each runs f on every patch the history keeps.
func (h *history) each(f func(d *Doc)) {
	if h.baseSet {
		f(&h.base)
	}
	for i := range h.undo {
		f(&h.undo[i].doc)
	}
	for i := range h.redo {
		f(&h.redo[i].doc)
	}
}

// carryParam: node id's value name is v in every kept patch that has the
// node (it is not undone). Caller holds mu.
func (h *history) carryParam(id, name string, v float32) {
	h.each(func(d *Doc) {
		if nd, _ := d.node(id); nd != nil {
			if nd.Params == nil {
				nd.Params = map[string]float32{}
			}
			nd.Params[name] = v
		}
	})
}

// fillParam: a value set for the first time had v before; kept patches
// that have the node but not the value get it, so undo can put it back.
func (h *history) fillParam(id, name string, v float32) {
	h.each(func(d *Doc) {
		if nd, _ := d.node(id); nd != nil {
			if _, ok := nd.Params[name]; !ok {
				if nd.Params == nil {
					nd.Params = map[string]float32{}
				}
				nd.Params[name] = v
			}
		}
	})
}

// carrySetting: node id's setting name is value in every kept patch
// that has the node.
func (h *history) carrySetting(id, name, value string) {
	h.each(func(d *Doc) {
		if nd, _ := d.node(id); nd != nil {
			if nd.Settings == nil {
				nd.Settings = map[string]string{}
			}
			nd.Settings[name] = value
		}
	})
}

// playing: a value that is played, not edited (a switch flipped, a
// button held): not undone.
func playing(inst *instance, name string) bool {
	in, _ := inst.node.Ports()
	i, ok := portRef(in, name)
	return ok && in[i].Play
}

// Checkpoint marks the start of an edit named label ("connect Sine →
// Filter"). Edits with the same non-empty key are one step while they
// come within mergeGap of each other; an empty key always starts a new
// step.
func (r *Runtime) Checkpoint(label, key string) {
	r.mu.Lock()
	r.checkpointLocked(label, key, time.Now())
	r.mu.Unlock()
}

// CheckpointRun is Checkpoint for one long piece of work (a copilot
// request): everything with its key is one step, however long it takes,
// unless other edits come in between.
func (r *Runtime) CheckpointRun(label, key string) {
	r.mu.Lock()
	h := &r.hist
	if key == "" || key != h.key || !h.baseSet {
		r.flushLocked()
		h.label, h.key = label, key
	}
	h.at = time.Now()
	r.mu.Unlock()
}

func (r *Runtime) checkpointLocked(label, key string, now time.Time) {
	h := &r.hist
	if key != "" && key == h.key && now.Sub(h.at) < mergeGap && h.baseSet {
		h.at = now
		return
	}
	r.flushLocked()
	h.label, h.key, h.at = label, key, now
}

// flushLocked closes the open step: if the patch changed since it
// opened, the patch before goes onto the undo list (and redo is gone:
// a new edit). It reports whether it did.
func (r *Runtime) flushLocked() bool {
	h := &r.hist
	if !h.baseSet || h.fresh {
		h.base, h.baseSet, h.fresh = r.doc.clone(), true, false
		return false
	}
	if sameDoc(&h.base, &r.doc) {
		return false
	}
	label := h.label
	if label == "" {
		label = "edit"
	}
	h.undo = append(h.undo, undoStep{doc: h.base, label: label})
	if len(h.undo) > MaxUndo {
		h.undo = h.undo[len(h.undo)-MaxUndo:]
	}
	h.redo = nil
	h.base = r.doc.clone()
	h.key = ""
	return true
}

// sameDoc: a and b are the same patch (nil and empty maps alike).
func sameDoc(a, b *Doc) bool {
	return a.Name == b.Name && a.Sim == b.Sim && len(a.Nodes) == len(b.Nodes) && slices.Equal(a.Wires, b.Wires) && sameNodes(a, b)
}

func sameNodes(a, b *Doc) bool {
	for i := range a.Nodes {
		x, y := a.Nodes[i], b.Nodes[i]
		if !maps.Equal(x.Params, y.Params) || !maps.Equal(x.Settings, y.Settings) || !slices.Equal(x.Off, y.Off) {
			return false
		}
		x.Params, y.Params, x.Settings, y.Settings, x.Off, y.Off = nil, nil, nil, nil, nil, nil
		if !reflect.DeepEqual(x, y) {
			return false
		}
	}
	return true
}

// Undo puts the patch back as it was before the last step and returns
// the step's name.
func (r *Runtime) Undo() (string, error) { return r.travel(true) }

// Redo makes the last undone step again and returns its name.
func (r *Runtime) Redo() (string, error) { return r.travel(false) }

func (r *Runtime) travel(back bool) (string, error) {
	r.mu.Lock()
	h := &r.hist
	r.flushLocked()
	from, to := &h.undo, &h.redo
	if !back {
		from, to = to, from
	}
	if len(*from) == 0 {
		r.mu.Unlock()
		if back {
			return "", errNothing
		}
		return "", errNothingRedo
	}
	s := (*from)[len(*from)-1]
	cur := r.doc.clone()
	gone, err := r.restoreLocked(s.doc)
	if err != nil {
		r.mu.Unlock()
		return "", err
	}
	*from = (*from)[:len(*from)-1]
	*to = append(*to, undoStep{doc: cur, label: s.label})
	h.base, h.key, h.label = r.doc.clone(), "", ""
	h.fresh = true
	h.restored++
	r.mu.Unlock()
	for _, in := range gone {
		closeNode(in.node)
	}
	r.emit(Event{Kind: "graph"})
	return s.label, nil
}

// restoreLocked makes d the live patch, keeping every node that is in
// both (its values and settings set to d's), making the ones only d has
// and returning the ones only the current patch has (to close, after
// the lock). The transport stays as it is. Caller holds mu.
func (r *Runtime) restoreLocked(d Doc) (map[string]*instance, error) {
	d = d.clone()
	added := map[string]*instance{}
	undoAdd := func() {
		for k, in := range added {
			delete(r.insts, k)
			closeNode(in.node)
		}
	}
	for i := range d.Nodes {
		nd := &d.Nodes[i]
		cur, _ := r.doc.node(nd.ID)
		if cur != nil {
			for k, v := range cur.Params {
				if in := r.insts[nd.ID]; in != nil && playing(in, k) {
					if nd.Params == nil {
						nd.Params = map[string]float32{}
					}
					nd.Params[k] = v
				}
			}
		}
		if _, ok := r.insts[nd.ID]; ok {
			continue
		}
		in, err := r.newInstance(nd)
		if err != nil {
			undoAdd()
			return nil, err
		}
		added[nd.ID] = in
		r.insts[nd.ID] = in
	}
	keep := make(map[string]bool, len(d.Nodes))
	for i := range d.Nodes {
		nd := &d.Nodes[i]
		keep[nd.ID] = true
		if added[nd.ID] != nil {
			continue
		}
		in, cur := r.insts[nd.ID], func() *NodeDoc { c, _ := r.doc.node(nd.ID); return c }()
		if cur == nil {
			continue
		}
		for k, v := range nd.Params {
			if old, ok := cur.Params[k]; !ok || old != v {
				in.params.Get(k, v).Store(v)
			}
		}
		if !maps.Equal(cur.Settings, nd.Settings) {
			if c, ok := in.node.(Configurable); ok {
				_ = c.Configure(nd.Settings)
			}
		}
	}
	gone := map[string]*instance{}
	for k, in := range r.insts {
		if !keep[k] {
			gone[k] = in
			delete(r.insts, k)
		}
	}
	if err := r.commit(d); err != nil {
		maps.Copy(r.insts, gone)
		undoAdd()
		return nil, err
	}
	return gone, nil
}

// UndoState names the steps undo and redo would take ("" none) and
// counts undos and redos (the UI doesn't lay out a restored patch again).
func (r *Runtime) UndoState() (undo, redo string, restored int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.undoStateLocked()
}

func (r *Runtime) undoStateLocked() (undo, redo string, restored int) {
	h := &r.hist
	if len(h.undo) > 0 {
		undo = h.undo[len(h.undo)-1].label
	}
	open := h.baseSet && !h.fresh && !sameDoc(&h.base, &r.doc) // an edit since the last step
	if open {
		undo = h.label
		if undo == "" {
			undo = "edit"
		}
	}
	if len(h.redo) > 0 && !open {
		redo = h.redo[len(h.redo)-1].label
	}
	return undo, redo, h.restored
}

// resetHistory forgets every step (another patch was loaded). Caller
// holds mu.
func (r *Runtime) resetHistoryLocked() {
	r.hist = history{restored: r.hist.restored}
}

// NodeName names node id for an undo step: its label, else its type's
// title.
func (r *Runtime) NodeName(id string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	nd, _ := r.doc.node(id)
	if nd == nil {
		return id
	}
	if nd.Label != "" {
		return nd.Label
	}
	if t, ok := Lookup(nd.Type); ok && t.Title != "" {
		return t.Title
	}
	return nd.Type
}
