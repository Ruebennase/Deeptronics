package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"github.com/Ruebennase/Deeptronics/internal/ai"
	"github.com/Ruebennase/Deeptronics/internal/graph"
	_ "github.com/Ruebennase/Deeptronics/internal/parts"
)

type wsClient struct {
	t    *testing.T
	conn *websocket.Conn
	ctx  context.Context
}

func dial(t *testing.T) (*wsClient, *graph.Runtime, string) {
	t.Helper()
	rt := graph.NewRuntime(48000)
	t.Cleanup(rt.Close)
	patchDir := t.TempDir()
	web := fstest.MapFS{"index.html": {Data: []byte("<h1>hi</h1>")}}
	srv := New(rt, web, patchDir, "", func() any { return map[string]int{"Late": 0} })
	srv.SetClusterDir(t.TempDir())
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(hs.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	runDone := make(chan struct{})
	go func() { srv.Run(ctx); close(runDone) }() // views and autosave
	// Stop the loop (and its final autosave) before the temp folders go.
	t.Cleanup(func() { cancel(); <-runDone })
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(hs.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	conn.SetReadLimit(1 << 22) // hello carries the node catalog with all its help texts
	return &wsClient{t: t, conn: conn, ctx: ctx}, rt, patchDir
}

func (c *wsClient) send(msg map[string]any) {
	b, _ := json.Marshal(msg)
	if err := c.conn.Write(c.ctx, websocket.MessageText, b); err != nil {
		c.t.Fatal(err)
	}
}

// expect reads messages until one of the given type arrives.
func (c *wsClient) expect(typ string) map[string]any {
	c.t.Helper()
	for {
		_, b, err := c.conn.Read(c.ctx)
		if err != nil {
			c.t.Fatalf("waiting for %q: %v", typ, err)
		}
		var m map[string]any
		json.Unmarshal(b, &m)
		if m["type"] == typ {
			return m
		}
	}
}

func TestProtocol(t *testing.T) {
	c, rt, _ := dial(t)
	hello := c.expect("hello")
	if len(hello["catalog"].([]any)) == 0 {
		t.Fatal("empty catalog")
	}

	c.send(map[string]any{"op": "add", "type": "resistor", "x": 10, "y": 20})
	st := c.expect("state")["state"].(map[string]any)
	if n := len(st["nodes"].([]any)); n != 1 {
		t.Fatalf("%d nodes after add", n)
	}
	id := c.expect("added")["node"].(string)

	c.send(map[string]any{"op": "set", "node": id, "param": "ohms", "value": 330})
	p := c.expect("param")
	if p["param"] != "ohms" || p["value"].(float64) != 330 {
		t.Fatalf("param message: %v", p)
	}

	c.send(map[string]any{"op": "add", "type": "led"})
	c.expect("state")
	out := c.expect("added")["node"].(string)
	c.send(map[string]any{"op": "connect", "wire": map[string]string{"from": id, "out": "b", "to": out, "in": "a"}})
	if n := len(c.expect("state")["state"].(map[string]any)["wires"].([]any)); n != 1 {
		t.Fatalf("%d wires after connect", n)
	}
	if len(rt.Doc().Wires) != 1 {
		t.Fatal("engine has no wire")
	}

	// Errors go back to the sender.
	c.send(map[string]any{"op": "connect", "wire": map[string]string{"from": id, "out": "nope", "to": out, "in": "a"}})
	if msg := c.expect("error")["msg"].(string); !strings.Contains(msg, "nope") {
		t.Fatalf("error: %s", msg)
	}
}

func TestSaveAndLoadPatch(t *testing.T) {
	c, rt, _ := dial(t)
	c.expect("hello")
	c.send(map[string]any{"op": "add", "type": "lamp"})
	c.expect("added")
	c.send(map[string]any{"op": "save", "name": "test-patch"})
	if f := c.expect("files")["patches"].([]any); len(f) != 1 || f[0] != "test-patch" {
		t.Fatalf("patch list: %v", f)
	}
	c.expect("saved")
	c.send(map[string]any{"op": "clear"})
	c.expect("loaded")
	if len(rt.Doc().Nodes) != 0 {
		t.Fatal("clear left nodes")
	}
	c.send(map[string]any{"op": "load", "name": "test-patch"})
	c.expect("loaded")
	if d := rt.Doc(); len(d.Nodes) != 1 || d.Nodes[0].Type != "lamp" {
		t.Fatalf("loaded: %+v", d)
	}

	// Names that could escape the patches folder are refused.
	c.send(map[string]any{"op": "load", "name": "../secret"})
	c.expect("error")
}

func TestViewsAreStreamed(t *testing.T) {
	c, _, _ := dial(t)
	c.expect("hello")
	c.send(map[string]any{"op": "add", "type": "voltmeter"})
	id := c.expect("added")["node"].(string)
	v := c.expect("view")
	if v["master"] == nil || v["views"].(map[string]any)[id] == nil {
		t.Fatalf("view message: %v", v)
	}
}

// A page that says which nodes it shows live gets views for those only;
// "nodes": [] means none. The engine collects only what's watched.
func TestViewsOnlyForWatchedNodes(t *testing.T) {
	c, _, _ := dial(t)
	c.expect("hello")
	c.send(map[string]any{"op": "add", "type": "voltmeter"})
	a := c.expect("added")["node"].(string)
	c.send(map[string]any{"op": "add", "type": "voltmeter"})
	b := c.expect("added")["node"].(string)
	if v := c.expect("view")["views"].(map[string]any); v[a] == nil || v[b] == nil {
		t.Fatalf("before watching, all views: %v", v)
	}
	c.send(map[string]any{"op": "watch", "nodes": []string{a}})
	for i := 0; ; i++ {
		v := c.expect("view")["views"].(map[string]any)
		if v[b] == nil {
			if v[a] == nil {
				t.Fatal("the watched node's view is missing")
			}
			break
		}
		if i > 10 {
			t.Fatal("unwatched views keep coming")
		}
	}
	c.send(map[string]any{"op": "watch", "nodes": []string{}})
	for i := 0; ; i++ {
		if v := c.expect("view")["views"].(map[string]any); len(v) == 0 {
			break
		}
		if i > 10 {
			t.Fatal("views keep coming with nothing watched")
		}
	}
}

func TestAutosave(t *testing.T) {
	c, _, dir := dial(t)
	c.expect("hello")
	c.send(map[string]any{"op": "add", "type": "lamp"})
	c.expect("added")
	deadline := time.Now().Add(3 * time.Second)
	for {
		if d, err := graph.LoadDoc(dir + "/" + AutosaveName + ".json"); err == nil && len(d.Nodes) == 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no autosave after 3 s")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestClusterLibrary(t *testing.T) {
	c, rt, _ := dial(t)
	c.expect("hello")
	a, _ := rt.AddNode("capacitor", 0, 0)
	b, _ := rt.AddNode("capacitor", 300, 0)
	if err := rt.Connect(graph.Wire{From: a, Out: "b", To: b, In: "a"}); err != nil {
		t.Fatal(err)
	}
	// Only a: its wire to b crosses the cluster's edge, and saving gives it
	// a port (here and in the library copy).
	c.send(map[string]any{"op": "group", "nodes": []string{a}})
	cid := c.expect("added")["node"].(string)
	c.send(map[string]any{"op": "savecluster", "node": cid, "name": "Two parts"})
	if files := c.expect("files"); fmt.Sprint(files["clusters"]) != "[Two parts]" { // the library list, to every tab
		t.Fatalf("library: %v", files["clusters"])
	}
	c.expect("clustersaved")
	c.send(map[string]any{"op": "addcluster", "name": "Two parts", "parent": "", "x": 0, "y": 400})
	copyID := c.expect("added")["node"].(string)
	labels, inside := map[string]string{}, 0
	for _, n := range rt.State().Nodes {
		labels[n.ID] = n.Label
		if n.Parent == copyID {
			inside++
		}
	}
	if labels[cid] != "Two parts" || labels[copyID] != "Two parts" || inside != 2 {
		t.Fatalf("labels %v, %d nodes inside the copy (the gain and its output port)", labels, inside)
	}
	if !slices.Contains(rt.State().Wires, graph.Wire{From: cid, Out: "b", To: b, In: "a"}) {
		t.Fatalf("the wire leaving the cluster should go through its new port: %+v", rt.State().Wires)
	}
	c.send(map[string]any{"op": "addcluster", "name": "../patches/x", "parent": ""})
	if msg := c.expect("error"); !strings.Contains(fmt.Sprint(msg["msg"]), "invalid") {
		t.Fatalf("a path as cluster name: %v", msg)
	}
}

// dialSpeech is dial with spoken commands, transcribed by a fake OpenAI.
func dialSpeech(t *testing.T) (*wsClient, *graph.Runtime, *Server) {
	t.Helper()
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/audio/transcriptions" {
			if !strings.Contains(r.FormValue("prompt"), "Oscilloscope") {
				t.Errorf("the vocabulary hint should name the nodes: %q", r.FormValue("prompt"))
			}
			io.WriteString(w, `{"text":"add a sine"}`)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(fake.Close)
	rt := graph.NewRuntime(48000)
	t.Cleanup(rt.Close)
	srv := New(rt, fstest.MapFS{"index.html": {Data: []byte("hi")}}, t.TempDir(), "", func() any { return nil })
	srv.SetSpeech(ai.SpeechFromEnv(func(k string) string {
		return map[string]string{"OPENAI_API_KEY": "sk-test", "DEEPTRONICS_OPENAI_BASE_URL": fake.URL, "DEEPTRONICS_TRANSCRIBE_MODEL": "whisper-1"}[k]
	}, rt))
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(hs.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(hs.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	conn.SetReadLimit(1 << 22)
	// The "audio thread": blocks of mic input in real time.
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() {
		in, l, r := make([]float32, 128), make([]float32, 128), make([]float32, 128)
		for i := range in {
			in[i] = 0.2
		}
		for {
			select {
			case <-stop:
				return
			case <-time.After(2667 * time.Microsecond):
				rt.Process(in, l, r)
			}
		}
	}()
	return &wsClient{t: t, conn: conn, ctx: ctx}, rt, srv
}

func TestSpokenCommand(t *testing.T) {
	c, rt, _ := dialSpeech(t)
	if h := c.expect("hello"); h["speech"] != true {
		t.Fatal("hello should say speech is available")
	}
	c.send(map[string]any{"op": "ai_talk", "value": 1})
	c.expect("ai_talk")
	if !rt.Talking() {
		t.Fatal("holding the key should switch talk on")
	}
	time.Sleep(500 * time.Millisecond)
	c.send(map[string]any{"op": "ai_talk", "value": 0})
	if m := c.expect("ai_heard"); m["text"] != "add a sine" {
		t.Fatalf("heard %v", m)
	}
	if rt.Talking() {
		t.Fatal("released: the mic goes back to the patch")
	}
}

func TestClosingThePageWhileTalkingFreesTheMic(t *testing.T) {
	c, rt, _ := dialSpeech(t)
	c.expect("hello")
	c.send(map[string]any{"op": "ai_talk", "value": 1})
	c.expect("ai_talk")
	c.conn.CloseNow()
	deadline := time.Now().Add(2 * time.Second)
	for rt.Talking() {
		if time.Now().After(deadline) {
			t.Fatal("the mic stayed with the speech recorder after the page closed")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestTalkWithoutKeyExplains(t *testing.T) {
	c, _, _ := dial(t)
	c.send(map[string]any{"op": "ai_talk", "value": 1})
	if m := c.expect("error"); !strings.Contains(fmt.Sprint(m["msg"]), "OPENAI_API_KEY") {
		t.Fatalf("error %v", m)
	}
}

// peek shows a saved patch for a read-only browse window: its nodes and
// wires as the UI sees them, while the live patch stays as it is.
func TestPeekShowsAPatchWithoutRunningIt(t *testing.T) {
	c, rt, dir := dial(t)
	c.expect("hello")
	d := graph.Doc{Nodes: []graph.NodeDoc{
		{ID: "n1", Type: "resistor", X: 10, Y: 20, Params: map[string]float32{"ohms": 330}},
		{ID: "n2", Type: "capacitor", X: 300, Y: 20},
		{ID: "n3", Type: "cpu6502", X: 10, Y: 300},
		{ID: "n4", Type: "rom", X: 300, Y: 300, Settings: map[string]string{"text": "zz"}},
	}, Wires: []graph.Wire{{From: "n1", Out: "b", To: "n2", In: "a"}}}
	b, _ := json.Marshal(d)
	if err := os.WriteFile(filepath.Join(dir, "other.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	c.send(map[string]any{"op": "peek", "name": "other"})
	m := c.expect("peek")
	st := m["state"].(map[string]any)
	if m["name"] != "other" || len(st["nodes"].([]any)) != 4 || len(st["wires"].([]any)) != 1 {
		t.Fatalf("peek: %v", m)
	}
	n1 := st["nodes"].([]any)[0].(map[string]any)
	if n1["x"] != 10.0 || n1["inputs"].([]any)[1].(map[string]any)["value"] != 330.0 {
		t.Fatalf("the sine as shown: %v", n1)
	}
	if len(rt.Doc().Nodes) != 0 {
		t.Fatal("peeking changed the live patch")
	}
	c.send(map[string]any{"op": "peek", "name": "../secret"})
	c.expect("error")
}

func TestUndoRedoOverTheSocket(t *testing.T) {
	c, rt, _ := dial(t)
	c.expect("hello")
	c.send(map[string]any{"op": "add", "type": "resistor", "x": 10, "y": 20})
	sine := c.expect("added")["node"].(string)
	var freq0 float32 // the resistor's default, as its card shows it
	for _, in := range rt.State().Nodes[0].Inputs {
		if in.Name == "ohms" && in.Value != nil {
			freq0 = *in.Value
		}
	}
	if freq0 == 0 {
		t.Fatal("no freq value on the card")
	}
	for _, f := range []float64{300, 310, 330} { // one drag
		c.send(map[string]any{"op": "set", "node": sine, "param": "ohms", "value": f})
		c.expect("param")
	}
	c.send(map[string]any{"op": "add", "type": "capacitor", "x": 400, "y": 20})
	gain := c.expect("added")["node"].(string)
	c.send(map[string]any{"op": "connect", "wire": map[string]string{"from": sine, "out": "b", "to": gain, "in": "a"}})
	// The layout after it belongs to the wire.
	c.send(map[string]any{"op": "movemany", "moves": []map[string]any{{"node": gain, "x": 500, "y": 80}}})
	// Flipping a switch is playing, not editing: no step.
	c.send(map[string]any{"op": "add", "type": "switch"})
	clk := c.expect("added")["node"].(string)
	c.send(map[string]any{"op": "set", "node": clk, "param": "closed", "value": 1})
	c.expect("param")
	c.send(map[string]any{"op": "undo"})
	if m := c.expect("undone"); m["label"] != "add Switch" {
		t.Fatalf("first undo: %v", m)
	}
	c.send(map[string]any{"op": "undo"})
	if m := c.expect("undone"); m["label"] != "connect Resistor.b – Capacitor.a" {
		t.Fatalf("second undo: %v", m)
	}
	d := rt.Doc()
	if len(d.Wires) != 0 || len(d.Nodes) != 2 || d.Nodes[1].X != 400 {
		t.Fatalf("after undoing the wire (and its layout): %+v", d)
	}
	c.send(map[string]any{"op": "undo"})
	c.expect("undone")
	c.send(map[string]any{"op": "undo"})
	if m := c.expect("undone"); m["label"] != "change Resistor ohms" {
		t.Fatalf("the drag: %v", m)
	}
	if v := rt.Doc().Nodes[0].Params["ohms"]; v != freq0 {
		t.Fatalf("freq after undoing the drag %v, want %v", v, freq0)
	}
	st := rt.State()
	if st.Undo != "add Resistor" || st.Redo != "change Resistor ohms" {
		t.Fatalf("state names undo %q, redo %q", st.Undo, st.Redo)
	}
	for range 4 {
		c.send(map[string]any{"op": "redo"})
		c.expect("redone")
	}
	d = rt.Doc()
	if len(d.Nodes) != 3 || len(d.Wires) != 1 || d.Nodes[0].Params["ohms"] != 330 || d.Nodes[1].X != 500 {
		t.Fatalf("all redone: %+v", d)
	}
	c.send(map[string]any{"op": "redo"})
	if msg := c.expect("error")["msg"].(string); !strings.Contains(msg, "redo") {
		t.Fatalf("redo past the end: %s", msg)
	}
}

// Time and voltages: an LED lit by a battery, seen from the browser.
func TestLiveCircuit(t *testing.T) {
	c, rt, _ := dial(t)
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go rt.RunCircuit(done)
	c.expect("hello")
	add := func(typ string) string {
		c.send(map[string]any{"op": "add", "type": typ})
		return c.expect("added")["node"].(string)
	}
	bat, r := add("battery"), add("resistor")
	c.send(map[string]any{"op": "connect", "wire": map[string]string{"from": bat, "out": "+", "to": r, "in": "a"}})
	c.send(map[string]any{"op": "join", "inner": map[string]string{"node": bat, "port": "-"}, "outer": map[string]string{"node": add("ground"), "port": "0V"}})
	c.send(map[string]any{"op": "sim", "name": "speed", "num": 0.001})
	var v map[string]any
	for i := 0; i < 60; i++ {
		v = c.expect("view")
		w := v["wires"].(map[string]any)["v"].([]any)
		if len(w) == 3 && w[0].(float64) > 8.9 && v["sim"].(map[string]any)["speed"] == 0.001 {
			c.send(map[string]any{"op": "check"})
			if f := fmt.Sprint(c.expect("faults")["faults"]); !strings.Contains(f, r) {
				t.Errorf("the resistor hangs on one leg: %v", f)
			}
			c.send(map[string]any{"op": "sim", "name": "paused", "num": 1})
			c.send(map[string]any{"op": "simstep"})
			c.send(map[string]any{"op": "restart"})
			c.expect("state")
			return
		}
	}
	t.Fatalf("never saw 9 V: %v", v)
}
