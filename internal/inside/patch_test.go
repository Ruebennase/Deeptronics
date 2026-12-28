package inside

import (
	"testing"

	"github.com/Ruebennase/Deeptronics/internal/graph"
)

// In a patch: wires, switched-off pins and the logic voltage carry over;
// undo and redo go both ways; a copy of an opened part can be closed too.
func TestLookInAPatch(t *testing.T) {
	r := graph.NewRuntime(48000)
	defer r.Close()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	add := func(typ string) string {
		id, err := r.AddNode(typ, 0, 0)
		ok(err)
		return id
	}
	in, g, show := add("input"), add("nand"), add("hexdisplay")
	ok(r.SetLabel(g, "mine"))
	ok(r.Configure(show, set{"bits": "1"}))
	ok(r.Connect(graph.Wire{From: in, Out: "y", To: g, In: "a"}))
	ok(r.Connect(graph.Wire{From: g, Out: "y", To: show, In: "a"}))
	ok(r.SetPortOff(g, "a", true))
	r.Checkpoint("look inside", "")
	o, err := Look(r, g)
	ok(err)
	find := func(id string) *graph.NodeState {
		for _, n := range r.State().Nodes {
			if n.ID == id {
				return &n
			}
		}
		return nil
	}
	n := find(o)
	if n == nil || n.Label != "mine" || len(n.Inputs) != 2 || !n.Inputs[0].Off || n.Inputs[1].Off || !n.Inputs[0].Connected || !n.Outputs[0].Connected || n.Closed.Type != "nand" {
		t.Fatalf("opened: %+v", n)
	}
	volts := func() (v float32) {
		for _, n := range r.State().Nodes {
			if n.Type == "supply" {
				v = n.Stored["volts"]
			}
		}
		return
	}
	if volts() != 5 {
		t.Errorf("supply %g V", volts())
	}
	r.SetSim(func(s *graph.SimDoc) { s.Vdd = 3 })
	if volts() != 3 {
		t.Errorf("supply %g V, the logic has 3", volts())
	}
	if _, err := Look(r, o); err == nil {
		t.Error("opened a group")
	}
	_, err = r.Undo()
	ok(err)
	if find(o) != nil || find(g) == nil {
		t.Error("undo")
	}
	_, err = r.Redo()
	ok(err)
	if find(o) == nil || find(g) != nil {
		t.Error("redo")
	}
	copies, err := r.Duplicate([]string{o}, 0, 500)
	ok(err)
	c, err := Close(r, copies[0])
	ok(err)
	if n := find(c); n.Type != "nand" || n.Label != "mine" {
		t.Errorf("the copy closed: %+v", n)
	}
	c, err = Close(r, o)
	ok(err)
	if n := find(c); n.Type != "nand" || !n.Inputs[0].Off || !n.Inputs[0].Connected || !n.Outputs[0].Connected {
		t.Errorf("closed: %+v", n)
	}
	if _, err := Close(r, in); err == nil {
		t.Error("closed something that never was open")
	}
	_, err = Look(r, add("ram")) // (a large one: into two halves)
	ok(err)
	m := add("multiplier")
	ok(r.SetParam(m, "unit", 1000))
	if _, err := Look(r, m); err == nil || find(m) == nil {
		t.Error("a multiplier its inside can't be built for must refuse, and stay")
	}
}
