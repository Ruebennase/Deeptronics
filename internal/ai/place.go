package ai

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/Ruebennase/Deeptronics/internal/graph"
)

// What the tutor knows about the user's side of the screen: where they
// are, what is selected, what changed since its last answer; and its
// ways to point at something there.

// Place is where the user is when they ask, as the browser tells it.
type Place struct {
	Selected []string    // parts
	Wire     *graph.Wire // or a wire
	Inside   string      // the group that fills the window ("" = the top level)
	Seen     []string    // the cards in the window
}

// Shelf is the folder of saved circuits (the server).
type Shelf interface {
	Circuits() []string
	CircuitDoc(name string) (graph.Doc, error)
	CurrentCircuit() string // its name, "" when never saved
}

// SetShelf gives the copilot the saved circuits.
func (c *Copilot) SetShelf(s Shelf) { c.shelf = s }

func (c *Copilot) circuitName() string {
	if c.shelf == nil {
		return ""
	}
	return c.shelf.CurrentCircuit()
}

// snapshot is the circuit as the tutor last knew it.
type snapshot struct {
	doc  graph.Doc
	name string
}

func (c *Copilot) remember() {
	s := &snapshot{c.rt.Doc(), c.circuitName()}
	c.mu.Lock()
	if !c.dropped {
		c.last = s
	}
	c.mu.Unlock()
}

// placeText is put before the user's words.
func (c *Copilot) placeText(p Place) string {
	d := c.rt.Doc()
	at := map[string]graph.NodeDoc{}
	for _, n := range d.Nodes {
		at[n.ID] = n
	}
	names := func(ids []string, most int) string {
		var s []string
		for _, id := range ids {
			if n, ok := at[id]; ok {
				t := nameOf(n)
				if n.Parent != p.Inside && n.Parent != "" {
					t += " in the group " + nameOf(at[n.Parent])
				}
				s = append(s, t)
			}
		}
		if len(s) > most {
			s = append(s[:most], fmt.Sprintf("and %d more", len(s)-most))
		}
		return strings.Join(s, ", ")
	}
	var b strings.Builder
	line := func(what, s string) {
		if s != "" {
			fmt.Fprintf(&b, "\n- %s: %s", what, s)
		}
	}
	if n := c.circuitName(); n != "" {
		line("open circuit", n)
	}
	var in []string
	for id, k := p.Inside, 0; id != "" && k < 64; k++ {
		n, ok := at[id]
		if !ok {
			break
		}
		in = append(in, nameOf(n))
		id = n.Parent
	}
	line("zoomed into the group", strings.Join(in, ", which is in "))
	line("cards in the window", names(p.Seen, 25))
	line("selected", names(p.Selected, 40))
	if w := p.Wire; w != nil && slices.Contains(d.Wires, *w) {
		line("selected wire", wireText(*w)+" (measure either pin)")
	}
	c.mu.Lock()
	last := c.last
	c.mu.Unlock()
	if last != nil {
		ch := changes(last.doc, d)
		switch now := c.circuitName(); {
		case len(ch) == 0:
		case now != last.name || len(ch) > 25:
			line("changed since your last answer", "very much, or another circuit was opened: what you read before no longer holds, call get_patch again")
		default:
			line("changed since your last answer", strings.Join(ch, "; "))
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "[From the program, not typed by the user:" + b.String() + "]\n\n"
}

func nameOf(n graph.NodeDoc) string {
	if n.Label != "" {
		return fmt.Sprintf("%s (%s %q)", n.ID, n.Type, clip(n.Label, 40))
	}
	return fmt.Sprintf("%s (%s)", n.ID, n.Type)
}

func wireText(w graph.Wire) string { return w.From + "." + w.Out + " – " + w.To + "." + w.In }

// changes says what differs between two states of the circuit, apart from
// where things lie on the canvas.
func changes(a, b graph.Doc) []string {
	var out []string
	add := func(f string, x ...any) { out = append(out, fmt.Sprintf(f, x...)) }
	old := map[string]graph.NodeDoc{}
	for _, n := range a.Nodes {
		old[n.ID] = n
	}
	for _, n := range b.Nodes {
		o, had := old[n.ID]
		delete(old, n.ID)
		if !had {
			add("new %s", nameOf(n))
			continue
		}
		if o.Type != n.Type {
			add("%s was a %s", nameOf(n), o.Type)
			continue
		}
		if o.Label != n.Label {
			add("%s was called %q", nameOf(n), clip(o.Label, 40))
		}
		if o.Note != n.Note {
			add("note of %s", nameOf(n))
		}
		if o.Parent != n.Parent {
			add("%s moved into or out of a group", nameOf(n))
		}
		for _, k := range keysOf(o.Params, n.Params) {
			x, hx := o.Params[k]
			y, hy := n.Params[k]
			switch {
			case hx && hy && x != y:
				add("%s %s %g → %g", nameOf(n), k, x, y)
			case hx != hy:
				add("%s %s set to %s", nameOf(n), k, orDefault(y, hy))
			}
		}
		for _, k := range keysOf(o.Settings, n.Settings) {
			if o.Settings[k] != n.Settings[k] {
				add("%s %s: %q → %q", nameOf(n), k, clip(o.Settings[k], 30), clip(n.Settings[k], 30))
			}
		}
		if len(o.Off)+len(n.Off) > 0 && !reflect.DeepEqual(o.Off, n.Off) {
			add("%s: pins switched on or off", nameOf(n))
		}
	}
	for _, id := range slices.Sorted(maps.Keys(old)) {
		add("removed %s", nameOf(old[id]))
	}
	was := map[graph.Wire]bool{}
	for _, w := range a.Wires {
		was[w] = true
	}
	for _, w := range b.Wires {
		if !was[w] {
			add("new wire %s", wireText(w))
		}
		delete(was, w)
	}
	for _, w := range a.Wires {
		if was[w] {
			add("removed wire %s", wireText(w))
		}
	}
	if a.Sim != b.Sim {
		add("simulation: speed %g, logic voltage %g, paused %v", b.Sim.Speed, b.Sim.Vdd, b.Sim.Paused)
	}
	return out
}

func keysOf[V any](a, b map[string]V) []string {
	all := map[string]bool{}
	for k := range a {
		all[k] = true
	}
	for k := range b {
		all[k] = true
	}
	return slices.Sorted(maps.Keys(all))
}

func orDefault(v float32, has bool) string {
	if !has {
		return "its default"
	}
	return fmt.Sprintf("%g", v)
}

// ------------------------------------------------------------ the tools

var placeTools = []Tool{
	{Name: "read_help", Description: "The full explanations the user gets as tooltips: what a part is for, each of its pins and values. Topic \"app\" explains Deeptronics itself (its buttons, menus and controls). Read it before explaining a part's pins or values in detail or saying how something is done in the program.",
		Schema: obj(map[string]any{"topics": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "part types from list_parts or get_patch, or \"app\"; at most 8"}}, "topics")},
	{Name: "point_at", Description: "Show the user parts on the canvas: the view goes there (into groups too) and the parts light up for some seconds; a link to it stays in the chat. All of them must be in the same group (or all at the top level).",
		Schema: obj(map[string]any{"nodes": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "part ids, at most 12"}}, "nodes")},
	{Name: "list_circuits", Description: "The saved circuits: the examples that come with Deeptronics (in the order of a course: a = basics, b = logic, c = chaos, d = counters and the watch, e = computers, f = analog computing) and the user's own, with what their note says.",
		Schema: obj(nil)},
	{Name: "offer_circuit", Description: "Put a button into the chat that opens a saved circuit. It opens only when the user presses it, since it takes the place of what is on the canvas: so it is not open yet when this returns.",
		Schema: obj(map[string]any{"name": str("its name, from list_circuits")}, "name")},
}

func init() { tools = append(tools, placeTools...) }

func readHelp(topics []string) (string, error) {
	if len(topics) == 0 || len(topics) > 8 {
		return "", errors.New("name 1 to 8 topics")
	}
	out := map[string]any{}
	text := func(m map[string]graph.Help) map[string]string {
		s := map[string]string{}
		for k, h := range m {
			s[k] = strings.TrimSpace(h.Short + "\n" + h.Long)
		}
		return s
	}
	for _, t := range topics {
		h, ok := graph.HelpFor(t)
		if !ok {
			out[t] = "no such part"
			continue
		}
		e := map[string]any{}
		if h.Long != "" {
			e["about"] = h.Long
		}
		for k, m := range map[string]map[string]graph.Help{"left_pins_and_values": h.In, "right_pins": h.Out, "controls": h.UI} {
			if len(m) > 0 {
				e[k] = text(m)
			}
		}
		out[t] = e
	}
	return toJSON(out), nil
}

func (c *Copilot) pointAt(ids []string) (string, error) {
	if len(ids) == 0 || len(ids) > 12 {
		return "", errors.New("name 1 to 12 parts")
	}
	at := map[string]graph.NodeDoc{}
	for _, n := range c.rt.Doc().Nodes {
		at[n.ID] = n
	}
	var names []string
	for _, id := range ids {
		n, ok := at[id]
		if !ok {
			return "", fmt.Errorf("no node %q", id)
		}
		if n.Type == graph.CinType || n.Type == graph.CoutType {
			return "", fmt.Errorf("%s is a pin of a group: point at the group", id)
		}
		if n.Parent != at[ids[0]].Parent {
			return "", errors.New("these parts are not in the same group: point at them one after the other, in separate answers")
		}
		if n.Label != "" {
			names = append(names, clip(n.Label, 30))
		} else {
			names = append(names, n.Type)
		}
	}
	c.show(map[string]any{"kind": "point", "nodes": ids, "text": strings.Join(names, ", ")})
	return "shown", nil
}

func (c *Copilot) listCircuits() (string, error) {
	if c.shelf == nil {
		return "", errors.New("no saved circuits here")
	}
	list := []map[string]any{}
	for _, name := range c.shelf.Circuits() {
		e := map[string]any{"name": name}
		if name == c.shelf.CurrentCircuit() {
			e["open"] = true
		}
		if d, err := c.shelf.CircuitDoc(name); err == nil {
			e["parts"] = len(d.Nodes)
			for _, n := range d.Nodes {
				if n.Type == "note" && n.Parent == "" && n.Note != "" {
					e["about"] = clip(n.Note, 260)
					break
				}
			}
		}
		list = append(list, e)
	}
	return toJSON(list), nil
}

func (c *Copilot) offerCircuit(name string) (string, error) {
	if c.shelf == nil || !slices.Contains(c.shelf.Circuits(), name) {
		return "", fmt.Errorf("no saved circuit %q (see list_circuits)", name)
	}
	c.show(map[string]any{"kind": "offer", "name": name})
	return "The button is in the chat. The circuit is not open yet: end your answer here, saying what they will see; you will be told when it is open.", nil
}
