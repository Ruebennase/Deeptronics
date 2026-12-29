package ai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ruebennase/Deeptronics/internal/graph"
	_ "github.com/Ruebennase/Deeptronics/internal/parts"
)

// fakeModel plays back scripted turns and records what it was sent.
type fakeModel struct {
	mu    sync.Mutex
	turns []Message
	seen  [][]Message
}

func (f *fakeModel) ID() string                               { return "fake" }
func (f *fakeModel) Title() string                            { return "Fake" }
func (f *fakeModel) DefaultModel() string                     { return "fake-1" }
func (f *fakeModel) Models(context.Context) ([]string, error) { return []string{"fake-1"}, nil }
func (f *fakeModel) Chat(_ context.Context, _, _ string, msgs []Message, _ []Tool, _ func(Progress)) (Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, append([]Message(nil), msgs...))
	if len(f.turns) == 0 {
		return Message{Role: "assistant", Text: "(out of script)"}, nil
	}
	m := f.turns[0]
	f.turns = f.turns[1:]
	if m.Role == "error" {
		return Message{}, errors.New(m.Text)
	}
	return m, nil
}

func call(id, name, args string) ToolCall {
	return ToolCall{ID: id, Name: name, Args: json.RawMessage(args)}
}

type rig struct {
	c    *Copilot
	rt   *graph.Runtime
	mu   sync.Mutex
	msgs []map[string]any
	at   Place // where the user is
}

func newRig(t *testing.T, f *fakeModel) *rig {
	t.Helper()
	g := &rig{rt: graph.NewRuntime(48000)}
	t.Cleanup(g.rt.Close)
	g.c = New(g.rt, []Provider{f}, func(m map[string]any) {
		g.mu.Lock()
		g.msgs = append(g.msgs, m)
		g.mu.Unlock()
	})
	done := make(chan struct{})
	go g.rt.RunCircuit(done)
	t.Cleanup(func() { close(done) })
	return g
}

// ask sends a request and waits until the copilot is idle again.
func (g *rig) ask(t *testing.T, text string) {
	t.Helper()
	if err := g.c.Ask("fake", "", text, g.at); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		g.c.mu.Lock()
		busy := g.c.busy
		g.c.mu.Unlock()
		if !busy {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("copilot never finished")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (g *rig) kinds() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var k []string
	for _, m := range g.msgs {
		if m["kind"] != "busy" {
			k = append(k, m["kind"].(string))
		}
	}
	return strings.Join(k, ",")
}

func TestCopilotToolErrorsGoBackToTheModel(t *testing.T) {
	f := &fakeModel{turns: []Message{
		{Role: "assistant", Calls: []ToolCall{call("1", "add_node", `{"type":"no-such-node"}`)}},
		{Role: "assistant", Text: "Sorry, that type doesn't exist."},
	}}
	g := newRig(t, f)
	g.ask(t, "add a thing")
	res := f.seen[1][len(f.seen[1])-1]
	if res.Role != "tool" || !strings.Contains(res.Text, "unknown node type") {
		t.Fatalf("tool result %+v", res)
	}
}

func TestCopilotStopsRunawayLoops(t *testing.T) {
	f := &fakeModel{}
	for range maxRounds + 5 {
		f.turns = append(f.turns, Message{Role: "assistant", Calls: []ToolCall{call("x", "get_patch", "{}")}})
	}
	g := newRig(t, f)
	g.ask(t, "loop")
	if !strings.HasSuffix(g.kinds(), "error") {
		t.Fatalf("log %s: should end with an error", g.kinds())
	}
	if len(f.seen) != maxRounds {
		t.Fatalf("%d model calls, want %d", len(f.seen), maxRounds)
	}
}

func TestNoProvidersExplainsWhatToDo(t *testing.T) {
	c := New(graph.NewRuntime(48000), nil, func(map[string]any) {})
	err := c.Ask("openai", "", "hi", Place{})
	if err == nil || !strings.Contains(err.Error(), "OPENAI_API_KEY") {
		t.Fatalf("error %v", err)
	}
	if ps := ProvidersFromEnv(func(k string) string {
		return map[string]string{"OPENAI_API_KEY": "sk-x"}[k]
	}); len(ps) != 1 || ps[0].ID() != "openai" {
		t.Fatalf("providers %v", ps)
	}
}

// An API error mid-task (after tool results) must leave a history that
// the next request can send: no lost results, no repeated user text.
func TestCopilotAPIErrorKeepsHistoryValid(t *testing.T) {
	f := &fakeModel{turns: []Message{
		{Role: "assistant", Calls: []ToolCall{call("1", "get_patch", "{}")}},
		{Role: "error", Text: "overloaded"},
		{Role: "assistant", Text: "ok"},
	}}
	g := newRig(t, f)
	g.ask(t, "first")
	g.ask(t, "second")
	var roles []string
	for _, m := range f.seen[len(f.seen)-1] {
		roles = append(roles, m.Role+":"+m.Text)
	}
	got := strings.Join(roles, "|")
	if got != "user:first|assistant:|tool:"+f.seen[1][2].Text+"|assistant:(failed: overloaded)|user:second" {
		t.Fatalf("history %s", got)
	}
}

func TestCopilotGroupsFoldsAndUngroups(t *testing.T) {
	f := &fakeModel{turns: []Message{
		{Role: "assistant", Calls: []ToolCall{call("1", "add_node", `{"type":"resistor"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("2", "add_node", `{"type":"resistor"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("3", "add_node", `{"type":"resistor"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("4", "connect", `{"node":"n1","pin":"b","to":"n2","to_pin":"a"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("5", "connect", `{"node":"n2","pin":"b","to":"n3","to_pin":"a"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("6", "group", `{"nodes":["n1","n2"],"label":"wobble"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("7", "fold", `{"node":"n4","open":true}`)}},
		{Role: "assistant", Calls: []ToolCall{call("8", "move", `{"nodes":["n3"],"into":"n4"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("9", "move", `{"nodes":["n3"],"into":""}`)}},
		{Role: "assistant", Calls: []ToolCall{call("10", "ungroup", `{"node":"n4"}`)}},
		{Role: "assistant", Text: "Done."},
	}}
	g := newRig(t, f)
	var mu sync.Mutex // listeners run on several goroutines
	unfolded, label, movedIn := false, "", false
	g.rt.OnEvent(func(graph.Event) {
		for _, n := range g.rt.Doc().Nodes {
			mu.Lock()
			if n.ID == "n4" {
				unfolded, label = unfolded || n.Unfolded, n.Label
			}
			if n.ID == "n3" && n.Parent == "n4" {
				movedIn = true
			}
			mu.Unlock()
		}
	})
	g.ask(t, "group the modulation")
	res := f.seen[6][len(f.seen[6])-1].Text
	if !strings.Contains(res, `"id":"n4"`) {
		t.Fatalf("group result %q", res)
	}
	mu.Lock()
	defer mu.Unlock()
	if !unfolded || label != "wobble" || !movedIn {
		t.Errorf("the cluster: opened %v, label %q, n3 moved in %v", unfolded, label, movedIn)
	}
	for _, n := range g.rt.Doc().Nodes {
		if n.Type == graph.ClusterType || n.Type == graph.CinType || n.Type == graph.CoutType || n.Parent != "" {
			t.Fatalf("after ungroup: %+v", n)
		}
	}
	if len(g.rt.Doc().Wires) != 2 {
		t.Fatalf("wires after ungroup: %+v", g.rt.Doc().Wires)
	}
}

func TestCopilotFrames(t *testing.T) {
	f := &fakeModel{turns: []Message{
		{Role: "assistant", Calls: []ToolCall{call("1", "add_node", `{"type":"resistor"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("2", "add_node", `{"type":"resistor"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("3", "frame", `{"nodes":["n1","n2"],"label":"mods","value":2}`)}},
		{Role: "assistant", Text: "Done."},
	}}
	g := newRig(t, f)
	g.ask(t, "frame the modulation")
	if res := f.seen[3][len(f.seen[3])-1].Text; !strings.Contains(res, `"id":"n3"`) {
		t.Fatalf("frame result %q", res)
	}
	doc := g.rt.Doc()
	var fr *graph.NodeDoc
	for i := range doc.Nodes {
		if doc.Nodes[i].ID == "n3" {
			fr = &doc.Nodes[i]
		}
	}
	if !graph.IsFrame(fr) || fr.Label != "mods" || fr.Settings["tint"] != "2" || !fr.Unfolded {
		t.Fatalf("the frame: %+v", fr)
	}
}

func TestCopilotRenamesACard(t *testing.T) {
	f := &fakeModel{turns: []Message{
		{Role: "assistant", Calls: []ToolCall{call("1", "add_node", `{"type":"resistor","label":"slow wobble for the pad filter"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("2", "set_label", `{"node":"n1","label":" wobble "}`)}},
		{Role: "assistant", Calls: []ToolCall{call("3", "set_note", `{"node":"n1","text":"Slow wobble for the pad filter."}`)}},
		{Role: "assistant", Text: "Done."},
	}}
	g := newRig(t, f)
	g.ask(t, "shorter names, explanations in notes")
	if res := f.seen[2][len(f.seen[2])-1].Text; res != "ok" {
		t.Fatalf("set_label result %q", res)
	}
	doc := g.rt.Doc()
	if len(doc.Nodes) != 1 || doc.Nodes[0].Label != "wobble" || doc.Nodes[0].Note != "Slow wobble for the pad filter." {
		t.Fatalf("the card: %+v", doc.Nodes)
	}
}

// memLibrary is a cluster library in memory, saving as the server does
// (ports first, then the cluster's copy).
type memLibrary struct {
	rt   *graph.Runtime
	docs map[string]graph.Doc
}

func (l *memLibrary) Clusters() []string {
	var ns []string
	for n := range l.docs {
		ns = append(ns, n)
	}
	return ns
}
func (l *memLibrary) LibraryDoc(name string) (graph.Doc, error) {
	d, ok := l.docs[name]
	if !ok {
		return graph.Doc{}, errors.New("no such cluster")
	}
	return d, nil
}
func (l *memLibrary) SaveCluster(node, name string) (string, error) {
	if _, err := l.rt.DeclarePorts(node); err != nil {
		return "", err
	}
	d, err := l.rt.Export(node)
	if err != nil {
		return "", err
	}
	l.docs[name] = d
	return name, nil
}
func (l *memLibrary) InsertCluster(name, parent string, x, y float64) ([]string, error) {
	d, err := l.LibraryDoc(name)
	if err != nil {
		return nil, err
	}
	return l.rt.Insert(d, parent, x, y)
}

func TestCopilotBuildsGroupsWithPortsCardsAndTheLibrary(t *testing.T) {
	f := &fakeModel{turns: []Message{
		{Role: "assistant", Calls: []ToolCall{call("1", "add_node", `{"type":"resistor"}`)}},                                              // n1
		{Role: "assistant", Calls: []ToolCall{call("2", "group", `{"nodes":["n1"],"label":"wobble"}`)}},                                   // n2
		{Role: "assistant", Calls: []ToolCall{call("3", "add_node", `{"type":"switch","inside":"n2","label":"speed"}`)}},                  // n3
		{Role: "assistant", Calls: []ToolCall{call("4", "connect", `{"node":"n3","pin":"b","to":"n1","to_pin":"a"}`)}},                    //
		{Role: "assistant", Calls: []ToolCall{call("5", "show_on_card", `{"node":"n3","on":true}`)}},                                      //
		{Role: "assistant", Calls: []ToolCall{call("6", "show_on_card", `{"node":"n1","on":true}`)}},                                      // refused: no widget
		{Role: "assistant", Calls: []ToolCall{call("7", "add_port", `{"cluster":"n2","dir":"out","node":"n1","port":"b","name":"lfo"}`)}}, // n4
		{Role: "assistant", Calls: []ToolCall{call("8", "add_port", `{"cluster":"n2","dir":"in","name":"depth","kind":"pin8"}`)}},         // n5
		{Role: "assistant", Calls: []ToolCall{call("9", "add_port", `{"cluster":"n2","dir":"in","name":"sync"}`)}},                        // n6
		{Role: "assistant", Calls: []ToolCall{call("10", "save_to_library", `{"node":"n2","name":"Wobbler"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("11", "list_library", `{}`)}},
		{Role: "assistant", Calls: []ToolCall{call("12", "insert_from_library", `{"name":"Wobbler"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("13", "remove_port", `{"node":"n6"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("14", "remove_port", `{"node":"n1"}`)}}, // refused: not a port
		{Role: "assistant", Text: "Done."},
	}}
	g := newRig(t, f)
	g.c.SetLibrary(&memLibrary{rt: g.rt, docs: map[string]graph.Doc{}})
	g.ask(t, "build a wobble group for the library")
	result := func(turn int) string { m := f.seen[turn][len(f.seen[turn])-1]; return m.Text }
	for turn, want := range map[int]string{
		6: "error: ", 7: `"name":"lfo"`, 8: `"name":"depth"`, 9: `"name":"sync"`,
		10: `"name":"Wobbler"`, 11: `"outputs":["lfo (pin)"]`, 12: `"id":"n`, 14: "error: ",
	} {
		if r := result(turn); !strings.Contains(r, want) {
			t.Errorf("tool %d: result %q, want %q in it", turn, r, want)
		}
	}
	if r := result(11); !strings.Contains(r, `"inputs":["depth (pin8)","sync"]`) {
		t.Errorf("library inputs, top to bottom: %s", r)
	}
	byID := map[string]graph.NodeDoc{}
	for _, n := range g.rt.Doc().Nodes {
		byID[n.ID] = n
	}
	if n := byID["n3"]; n.Parent != "n2" || !n.OnCard {
		t.Errorf("the slider: inside %q, on the card %v", n.Parent, n.OnCard)
	}
	if n := byID["n1"]; n.OnCard {
		t.Error("the LFO went on the card")
	}
	out, in := byID["n4"], byID["n5"]
	if out.Type != graph.CoutType || out.Parent != "n2" || out.Settings["pinned"] != "1" {
		t.Errorf("the output port: %+v", out)
	}
	if in.Type != graph.CinType || in.Parent != "n2" || in.Settings["pinned"] != "1" || in.Settings["kind"] != "pin8" || in.Label != "depth" {
		t.Errorf("the input port: %+v", in)
	}
	if s := byID["n6"]; s.ID != "" {
		t.Errorf("the removed port is still there: %+v", s)
	}
	wired := false
	for _, w := range g.rt.Doc().Wires {
		wired = wired || (w.From == "n1" && w.Out == "b" && w.To == "n4")
	}
	if !wired {
		t.Errorf("the output port is not wired inside: %+v", g.rt.Doc().Wires)
	}
	// The copy: a cluster at the top level with the same ports.
	copies := 0
	for _, n := range g.rt.Doc().Nodes {
		if n.Type == graph.ClusterType && n.ID != "n2" && n.Parent == "" && n.Label == "wobble" {
			copies++
		}
	}
	if copies != 1 {
		t.Errorf("%d copies inserted from the library", copies)
	}
}

func TestOneCopilotRequestIsOneUndoStep(t *testing.T) {
	f := &fakeModel{turns: []Message{
		{Role: "assistant", Calls: []ToolCall{call("1", "add_node", `{"type":"resistor"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("2", "add_node", `{"type":"resistor"}`), call("3", "connect", `{"node":"n1","pin":"b","to":"n2","to_pin":"a"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("4", "group", `{"nodes":["n1","n2"]}`)}},
		{Role: "assistant", Text: "Done."},
		{Role: "assistant", Calls: []ToolCall{call("5", "set_label", `{"node":"n3","label":"wobble"}`)}},
		{Role: "assistant", Text: "Renamed."},
	}}
	g := newRig(t, f)
	g.rt.Checkpoint("", "")
	g.ask(t, "make two   LFOs\nand group them, please, with a long request text")
	g.ask(t, "name it")
	if u, _, _ := g.rt.UndoState(); u != "AI: name it" {
		t.Fatalf("undo would take %q", u)
	}
	if _, err := g.rt.Undo(); err != nil {
		t.Fatal(err)
	}
	label, err := g.rt.Undo()
	if err != nil || label != "AI: make two LFOs and group them, please, w…" {
		t.Fatalf("second undo %q %v", label, err)
	}
	if d := g.rt.Doc(); len(d.Nodes) != 0 {
		t.Fatalf("one undo should take the whole request back: %+v", d.Nodes)
	}
}

// The tutor builds an LED circuit in one call, measures it, breaks it and
// finds the fault.
func TestTutorBuildsMeasuresAndFindsFaults(t *testing.T) {
	f := &fakeModel{turns: []Message{
		{Role: "assistant", Calls: []ToolCall{call("1", "list_parts", `{}`)}},
		{Role: "assistant", Calls: []ToolCall{call("2", "build", `{"parts":[
			{"name":"bat","type":"battery","values":{"volts":5}},
			{"name":"r","type":"resistor","label":"limit","values":{"ohms":330},"note":"Keeps the current at 10 mA."},
			{"name":"led","type":"led"},{"name":"g","type":"ground"},
			{"name":"in","type":"input","settings":{"bits":"8"},"values":{"value":165}},{"name":"out","type":"hexdisplay","settings":{"bits":"8"}}],
			"wires":[["bat.+","r.a"],["r.b","led.a"],["led.k","g.0V"],["bat.-","g.0V"],["in.y","out.a"],["r.x","g.0V"]]}`)}},
		{Role: "assistant", Calls: []ToolCall{call("3", "measure", `{"pins":["n3.a","n1.+","n6.a"],"seconds":0.01}`)}},
		{Role: "assistant", Calls: []ToolCall{call("4", "set_param", `{"node":"n2","param":"ohms","value":10}`)}},
		{Role: "assistant", Calls: []ToolCall{call("5", "check_circuit", `{}`)}},
		{Role: "assistant", Calls: []ToolCall{call("6", "set_sim", `{"speed":0.01,"vdd":3.3}`)}},
		{Role: "assistant", Text: "The resistor is too small."},
	}}
	g := newRig(t, f)
	g.ask(t, "build an LED circuit")
	result := func(turn int) string { return f.seen[turn][len(f.seen[turn])-1].Text }
	if r := result(1); !strings.Contains(r, `"cpu6502"`) || len(r) > 40000 {
		t.Errorf("the parts list: %d characters", len(r))
	}
	if r := result(2); strings.Count(r, "wire r.x") != 1 || !strings.Contains(r, "it has: a, b") || !strings.Contains(r, `"check":[]`) {
		t.Errorf("build: %s", r)
	}
	var m struct {
		Volts map[string]struct{ Now, Mean float64 }
		Parts map[string]struct{ V, I []float64 } `json:"parts_now"`
	}
	if err := json.Unmarshal([]byte(result(3)), &m); err != nil {
		t.Fatal(err)
	}
	if v := m.Volts["n3.a"].Mean; v < 1.7 || v > 1.9 {
		t.Errorf("LED at %v V: %s", v, result(3))
	}
	if v := m.Volts["n6.a"].Now; v != 165 {
		t.Errorf("the bus carries %v", v)
	}
	if i := m.Parts["n3"].I; len(i) != 2 || i[0] < 0.009 || i[0] > 0.011 {
		t.Errorf("LED current %v", i)
	}
	if r := result(5); !strings.Contains(r, "burn out this LED") {
		t.Errorf("check: %s", r)
	}
	if st := g.rt.SimState(); st.Speed != 0.01 || st.Vdd != 3.3 {
		t.Errorf("sim: %+v", st)
	}
}

func TestCopilotLooksInside(t *testing.T) {
	f := &fakeModel{turns: []Message{
		{Role: "assistant", Calls: []ToolCall{call("1", "add_node", `{"type":"dff"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("2", "look_inside", `{"node":"n1"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("3", "compare_with_part", `{"node":"n2"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("4", "compare_with_part", `{"node":"n2","type":"tff"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("5", "compare_with_part", `{"node":"n2","type":"dlatch"}`)}},
		{Role: "assistant", Calls: []ToolCall{call("6", "close_again", `{"node":"n2"}`)}},
		{Role: "assistant", Text: "Done."},
	}}
	g := newRig(t, f)
	g.ask(t, "what is in a flip-flop?")
	for i, want := range map[int]string{2: `"id":"n2"`, 3: "the same in 300", 4: "no pin t", 5: "no pin en"} {
		if res := f.seen[i][len(f.seen[i])-1].Text; !strings.Contains(res, want) {
			t.Errorf("answer %d: %q, want %q", i, res, want)
		}
	}
	if ns := g.rt.Doc().Nodes; len(ns) != 1 || ns[0].Type != "dff" {
		t.Errorf("closed again: %+v", ns)
	}
}
