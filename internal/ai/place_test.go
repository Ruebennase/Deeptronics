package ai

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Ruebennase/Deeptronics/internal/graph"
)

type fakeShelf struct {
	docs map[string]graph.Doc
	open string
}

func (f *fakeShelf) Circuits() []string { return keysOf(f.docs, nil) }
func (f *fakeShelf) CircuitDoc(n string) (graph.Doc, error) {
	if d, ok := f.docs[n]; ok {
		return d, nil
	}
	return graph.Doc{}, errors.New("none")
}
func (f *fakeShelf) CurrentCircuit() string { return f.open }

func answer(s string) Message { return Message{Role: "assistant", Text: s} }

// asked is what the model got as the user's last message.
func (f *fakeModel) asked() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	ms := f.seen[len(f.seen)-1]
	for i := len(ms) - 1; i >= 0; i-- {
		if ms[i].Role == "user" {
			return ms[i].Text
		}
	}
	return ""
}

func TestTutorKnowsThePlace(t *testing.T) {
	f := &fakeModel{turns: []Message{answer("1"), answer("2"), answer("3"), answer("4"), answer("5")}}
	g := newRig(t, f)
	shelf := &fakeShelf{open: "mine"}
	g.c.SetShelf(shelf)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	box, err := g.rt.AddNode(graph.ClusterType, 0, 0)
	must(err)
	g.rt.SetLabel(box, "divider")
	r, err := g.rt.AddNodeIn("resistor", box, 0, 0)
	must(err)
	l, err := g.rt.AddNodeIn("led", box, 0, 0)
	must(err)
	w := graph.Wire{From: r, Out: "b", To: l, In: "a"}
	must(g.rt.Connect(w))
	has := func(want ...string) {
		t.Helper()
		for _, s := range want {
			if !strings.Contains(f.asked(), s) {
				t.Errorf("the model wasn't told %q:\n%s", s, f.asked())
			}
		}
	}

	g.at = Place{Selected: []string{r, "gone"}, Inside: box, Seen: []string{r, l}}
	g.ask(t, "what is this?")
	has("open circuit: mine", `zoomed into the group: `+box+` (cluster "divider")`, "cards in the window: "+r+" (resistor), "+l+" (led)", "selected: "+r+" (resistor)]", "what is this?")
	if strings.Contains(f.asked(), "changed") || strings.Contains(f.asked(), "gone") {
		t.Error("too much:", f.asked())
	}

	g.at = Place{Selected: []string{r}}
	g.ask(t, "from outside")
	has("selected: " + r + " (resistor) in the group " + box)

	must(g.rt.SetParam(r, "ohms", 47))
	must(g.rt.Disconnect(w))
	g.at = Place{Wire: &w}
	g.ask(t, "and now?")
	has("ohms", "47", "removed wire "+r+".b – "+l+".a")
	if strings.Contains(f.asked(), "selected wire") {
		t.Error("a wire that is gone:", f.asked())
	}
	must(g.rt.Connect(w))
	g.ask(t, "why 3 V?")
	has("selected wire: "+r+".b – "+l+".a", "new wire")

	shelf.open = "other"
	must(g.rt.Load(graph.Doc{Nodes: []graph.NodeDoc{{ID: "n1", Type: "resistor"}}}))
	g.at = Place{}
	g.ask(t, "what is it?")
	has("open circuit: other", "get_patch again")
}

func TestTutorPointsReadsAndOffers(t *testing.T) {
	f := &fakeModel{}
	g := newRig(t, f)
	g.c.SetShelf(&fakeShelf{docs: map[string]graph.Doc{"a1": {Nodes: []graph.NodeDoc{{ID: "n1", Type: "note", Note: "FIRST LIGHT"}}}}})
	r, _ := g.rt.AddNode("resistor", 0, 0)
	box, _ := g.rt.AddNode(graph.ClusterType, 0, 0)
	l, _ := g.rt.AddNodeIn("led", box, 0, 0)
	f.turns = []Message{{Role: "assistant", Calls: []ToolCall{
		call("1", "point_at", `{"nodes":["`+r+`"]}`),
		call("2", "point_at", `{"nodes":["`+r+`","`+l+`"]}`),
		call("3", "point_at", `{"nodes":["n99"]}`),
		call("4", "read_help", `{"topics":["resistor","app","nonsense"]}`),
		call("5", "list_circuits", `{}`),
		call("6", "offer_circuit", `{"name":"a1"}`),
		call("7", "offer_circuit", `{"name":"../a1"}`),
	}}, answer("there")}
	before := len(g.rt.Doc().Nodes)
	g.ask(t, "show me")
	res := map[string]string{}
	for _, m := range f.seen[len(f.seen)-1] {
		if m.Role == "tool" {
			res[m.CallID] = m.Text
		}
	}
	for id, want := range map[string]string{"1": "shown", "2": "not in the same group", "3": "no node", "5": "FIRST LIGHT", "6": "not open yet", "7": "no saved circuit"} {
		if !strings.Contains(res[id], want) {
			t.Errorf("call %s: %q, want %q", id, res[id], want)
		}
	}
	for _, want := range []string{"ohms", "newchat", "no such part"} {
		if !strings.Contains(res["4"], want) {
			t.Errorf("read_help lacks %q", want)
		}
	}
	if len(g.rt.Doc().Nodes) != before {
		t.Error("offering a circuit changed the one on the canvas")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, k := range []string{"point", "offer"} {
		n := 0
		for _, m := range g.msgs {
			if m["kind"] == k {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%d %s messages for the browser, want 1", n, k)
		}
	}
	if !slices.ContainsFunc(tools, func(t Tool) bool { return t.Name == "point_at" }) {
		t.Error("the model isn't told of point_at")
	}
}

// The tutor writes a program, holds a key and sees the picture.
func TestTutorSeesThePicture(t *testing.T) {
	f := &fakeModel{}
	g := newRig(t, f)
	data, err := os.ReadFile("../../circuits/e5_computer_6502_video.json")
	if err != nil {
		t.Fatal(err)
	}
	var d graph.Doc
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(json.Unmarshal(data, &d))
	must(g.rt.Load(d))
	id := map[string]string{}
	for _, n := range d.Nodes {
		id[n.Type] = n.ID
	}
	prog := `start: LDA $8000\n STA $4001\n LDA #14\n STA $4040\n JMP start\n tick: RTI\n .org $FFFA\n .word tick`
	f.turns = []Message{{Role: "assistant", Calls: []ToolCall{
		call("1", "configure", `{"node":"`+id["rom"]+`","settings":{"text":"`+prog+`"}}`),
		call("2", "set_param", `{"node":"`+id["gamepad"]+`","param":"value","value":2}`),
		call("3", "set_sim", `{"restart":true}`),
		call("4", "measure", `{"pins":["`+id["video"]+`.frame"],"seconds":0.1}`),
		call("5", "read_display", `{"node":"`+id["video"]+`"}`),
		call("6", "read_display", `{"node":"`+id["cpu6502"]+`"}`),
		call("7", "read_display", `{"node":"nope"}`),
	}}, answer("there")}
	g.ask(t, "a pixel please")
	res := map[string]string{}
	for _, m := range f.seen[len(f.seen)-1] {
		if m.Role == "tool" {
			res[m.CallID] = m.Text
		}
	}
	for id, want := range map[string]string{"5": "first:\n.2" + strings.Repeat(".", 62) + "\ne" + strings.Repeat(".", 63) + "\n", "6": `"cycles"`, "7": "shows nothing"} {
		if !strings.Contains(res[id], want) {
			t.Errorf("call %s: %.200q, want %q", id, res[id], want)
		}
	}
}

// The tutor types a BASIC program on the home computer and reads the answer.
func TestTutorTypes(t *testing.T) {
	f := &fakeModel{}
	g := newRig(t, f)
	data, err := os.ReadFile("../../circuits/e6_home_computer_1977.json")
	if err != nil {
		t.Fatal(err)
	}
	var d graph.Doc
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	if err := g.rt.Load(d); err != nil {
		t.Fatal(err)
	}
	id := map[string]string{}
	for _, n := range d.Nodes {
		id[n.Type] = n.ID
	}
	cone := id["tff"] + ".q"
	f.turns = []Message{{Role: "assistant", Calls: []ToolCall{
		call("1", "set_sim", `{"speed":0.0001,"restart":true}`), // (only "measure" runs it)
		call("2", "measure", `{"pins":["`+cone+`"],"seconds":0.7}`),
		call("3", "type_text", `{"node":"`+id["keyboard"]+`","text":"10 PRINT \"SUM\";2+3\nrun\n"}`),
		call("4", "measure", `{"pins":["`+cone+`"],"seconds":0.6}`),
		call("5", "read_display", `{"node":"`+id["picture"]+`"}`),
		call("6", "type_text", `{"node":"`+id["picture"]+`","text":"A"}`),
		call("7", "type_text", `{"node":"`+id["keyboard"]+`","text":"é"}`),
		call("8", "get_patch", `{}`),
	}}, answer("there")}
	g.ask(t, "add two numbers")
	for _, m := range f.seen[len(f.seen)-1] {
		if m.Role != "tool" {
			continue
		}
		want := map[string]string{"5": "SUM 5", "6": "type on a keyboard", "7": "no such key"}[m.CallID]
		if !strings.Contains(m.Text, want) {
			t.Errorf("call %s: %.900q, want %q", m.CallID, m.Text, want)
		}
		if len(m.Text) > 60000 {
			t.Errorf("call %s: %d characters for the model", m.CallID, len(m.Text))
		}
	}
}
