package graph

import (
	"encoding/json"
	"os"
	"slices"
)

// Doc is a patch: the serializable description of a graph. It is what
// gets saved to patches/*.json. Running state (a capacitor's charge, a
// counter's number) lives in the parts, not here.
type Doc struct {
	// Name is the patch this was saved as. The runtime ignores it; the
	// autosave uses it to remember which patch you were editing.
	Name  string    `json:"name,omitempty"`
	Sim   SimDoc    `json:"sim"`
	Nodes []NodeDoc `json:"nodes"`
	Wires []Wire    `json:"wires"`
}

// SimDoc says how the patch's circuit is run.
type SimDoc struct {
	Speed  float64 `json:"speed,omitempty"`  // simulated seconds per real second (0: 1)
	Vdd    float64 `json:"vdd,omitempty"`    // the digital parts' supply (0: 5 V)
	Paused bool    `json:"paused,omitempty"` // time stands still
}

func (s SimDoc) speed() float64 {
	if s.Speed <= 0 {
		return 1
	}
	return s.Speed
}
func (s SimDoc) vdd() float64 {
	if s.Vdd <= 0 {
		return 5
	}
	return min(s.Vdd, 30)
}

// NodeDoc is one node in a patch.
type NodeDoc struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Label string `json:"label,omitempty"`
	// Note: a few lines of text on the card, documentation for people
	// (and the copilot). The whole content of a Note card.
	Note   string `json:"note,omitempty"`
	Parent string `json:"parent,omitempty"` // the cluster it is inside, "" = top level
	// Unfolded: a cluster drawn open in place (its contents at full size)
	// rather than as a card with a miniature. Display only.
	Unfolded bool `json:"unfolded,omitempty"`
	// OnCard: a node inside a group (a Slider, a Toggle, a Scope …) that
	// also shows its widget on the group's folded card ("show on card"),
	// so the group plays like a card of its own. Display only.
	OnCard bool `json:"oncard,omitempty"`
	// Off: its ports switched off by hand ("name" an input, "out:name" an
	// output). A wire at a port that is off stays in the patch but carries
	// nothing: the input plays its own value as if unwired, the output's
	// wires feed nothing. A group's port is off on its input or output
	// node inside ("in" or "out:out").
	Off []string `json:"off,omitempty"`
	// CardW, CardH: a folded cluster's miniature, sized by hand (0 = the
	// default size). A bigger card shows its contents bigger, so they
	// come alive at a lower zoom. Display only.
	CardW float64 `json:"cardw,omitempty"`
	CardH float64 `json:"cardh,omitempty"`
	// Closed: the part this group stood in for before "Look inside"
	// opened it (see inside.go); "Close again" makes it from this.
	Closed   *ClosedPart        `json:"closed,omitempty"`
	X        float64            `json:"x"`
	Y        float64            `json:"y"`
	Params   map[string]float32 `json:"params,omitempty"`
	Settings map[string]string  `json:"settings,omitempty"`
}

// Wire connects output port Out of node From to input port In of node To.
type Wire struct {
	From string `json:"from"`
	Out  string `json:"out"`
	To   string `json:"to"`
	In   string `json:"in"`
}

func (d *Doc) node(id string) (*NodeDoc, int) {
	for i := range d.Nodes {
		if d.Nodes[i].ID == id {
			return &d.Nodes[i], i
		}
	}
	return nil, -1
}

func (d *Doc) clone() Doc {
	c := Doc{Name: d.Name, Sim: d.Sim, Nodes: make([]NodeDoc, len(d.Nodes)), Wires: slices.Clone(d.Wires)}
	for i, n := range d.Nodes {
		n.Params = cloneMap(n.Params)
		n.Settings = cloneMap(n.Settings)
		n.Off = slices.Clone(n.Off)
		n.Closed = n.Closed.clone()
		c.Nodes[i] = n
	}
	return c
}

func cloneMap[V any](m map[string]V) map[string]V {
	if m == nil {
		return nil
	}
	c := make(map[string]V, len(m))
	for k, v := range m {
		c[k] = v
	}
	return c
}

// LoadDoc reads a patch file.
func LoadDoc(path string) (Doc, error) {
	var d Doc
	b, err := os.ReadFile(path)
	if err != nil {
		return d, err
	}
	err = json.Unmarshal(b, &d)
	return d, err
}

// SaveDoc writes a patch file atomically (write a temp file, then rename),
// so a crash mid-save never leaves a half-written patch.
func SaveDoc(path string, d Doc) error {
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
