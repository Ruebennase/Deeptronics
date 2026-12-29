// Package server serves the browser UI and speaks a small JSON protocol
// over a WebSocket.
//
// Browser → engine: commands such as {"op":"connect","wire":{...}}.
// Engine → browser:
//
//	hello  once on connect: node catalog, graph state, file lists
//	state  the whole graph, after any structural change
//	param  one value changed (cheap, sent while sliders move)
//	view   ~30×/s: volts and amperes of every wire, what the parts show, time
//	files  the circuits or parts folder changed
//	error  a command failed (sent only to the client that sent it)
//	ai     the copilot: chat lines, tool steps, busy
//
// The engine owns the truth; the browser only displays it and asks for
// changes.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/Ruebennase/Deeptronics/internal/ai"
	"github.com/Ruebennase/Deeptronics/internal/graph"
	"github.com/Ruebennase/Deeptronics/internal/inside"
)

// AutosaveName is the patch written a second after every change and
// loaded at startup, so you never lose work.
const AutosaveName = "_autosave"

// Server connects browsers to a graph Runtime.
type Server struct {
	rt       *graph.Runtime
	web      fs.FS
	patchDir string
	stats    func() any // engine health, shown in the header

	mu      sync.Mutex
	clients map[*client]bool
	dirty   bool // patch changed since the last autosave
	current string
	copilot *ai.Copilot

	clusterDir string    // the cluster library ("" = none)
	undoSent   [2]string // the undo and redo names last sent with a value change (mu)
	unmute     func()    // the audio engine's Unmute (nil in tests)

	speech *ai.Speech // spoken commands (nil without an OpenAI key)
	talker *client    // the page holding the talk key, under mu

	keys        *ai.Keys // the API keys (nil in tests)
	keysChanged func()
	host        string // the name from -addr
}

// SetSpeech enables spoken commands (push-to-talk → text in the AI box).
func (s *Server) SetSpeech(sp *ai.Speech) {
	s.mu.Lock()
	old := s.speech
	s.speech = sp
	talking := s.talker != nil
	s.talker = nil
	s.mu.Unlock()
	if talking && old != nil {
		old.Cancel()
	}
}

func (s *Server) spoken() *ai.Speech {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.speech
}

// SetKeys lets the page enter API keys; changed is called after one was.
// Call before serving.
func (s *Server) SetKeys(k *ai.Keys, changed func()) { s.keys, s.keysChanged = k, changed }

// aiInfo is what the page knows about the tutor.
func (s *Server) aiInfo() map[string]any {
	m := s.copilot.Info()
	if s.keys != nil {
		m["keys"] = s.keys.Info()
	}
	return m
}

// SetClusterDir sets the folder of saved clusters (the library). Call
// before serving.
func (s *Server) SetClusterDir(dir string) { s.clusterDir = dir }

// SetUnmute sets what the "unmute" op calls: the audio engine's Unmute,
// after a device change silenced the output.
func (s *Server) SetUnmute(f func()) { s.unmute = f }

// SetCopilot enables the AI copilot ops. Call before serving.
func (s *Server) SetCopilot(c *ai.Copilot) { s.copilot = c }

// AIEmit is the copilot's way to reach every browser.
func (s *Server) AIEmit(msg map[string]any) { s.broadcast(msg) }

type client struct {
	send chan []byte
	conn *websocket.Conn
	// watch: the nodes this browser shows live (op "watch"); nil until
	// it says, which means all of them. Guarded by Server.mu.
	watch map[string]bool
	here  bool // on this computer, not over the network
}

// New creates a server. web holds index.html and friends.
func New(rt *graph.Runtime, web fs.FS, patchDir, current string, stats func() any) *Server {
	s := &Server{rt: rt, web: web, patchDir: patchDir, stats: stats, current: current, clients: map[*client]bool{}}
	rt.OnEvent(func(e graph.Event) {
		s.mu.Lock()
		s.dirty = true
		s.mu.Unlock()
		switch e.Kind {
		case "param":
			s.broadcast(map[string]any{"type": "param", "node": e.Node, "param": e.Param, "value": e.Value})
			// A value is an undo step too; the full state that names it
			// comes only with the next structural change.
			u, r, n := rt.UndoState()
			s.mu.Lock()
			changed := s.undoSent != [2]string{u, r}
			s.undoSent = [2]string{u, r}
			s.mu.Unlock()
			if changed {
				s.broadcast(map[string]any{"type": "undo", "undo": u, "redo": r, "restored": n})
			}
		default:
			s.broadcast(map[string]any{"type": "state", "state": rt.State()})
		}
	})
	return s
}

// FilesChanged tells browsers to refresh their lists of patches and groups.
func (s *Server) FilesChanged() {
	s.broadcast(map[string]any{"type": "files", "patches": s.patches(), "clusters": s.clusters()})
}

// Handler returns the HTTP handler: static files at /, WebSocket at /ws.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServerFS(s.web))
	mux.HandleFunc("/ws", s.serveWS)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.ownName(r.Host) {
			http.Error(w, "Open Deeptronics as http://localhost, by this computer's IP number, or by the name you gave with -addr.", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// Run sends live views to browsers and autosaves until ctx ends.
func (s *Server) Run(ctx context.Context) {
	view := time.NewTicker(time.Second / 30)
	save := time.NewTicker(time.Second)
	defer view.Stop()
	defer save.Stop()
	files := func() string { return strings.Join(s.patches(), "/") + "//" + strings.Join(s.clusters(), "/") }
	was := files()
	for {
		select {
		case <-ctx.Done():
			s.Autosave()
			return
		case <-view.C:
			s.sendViews()
		case <-save.C:
			s.Autosave()
			// Files put into the folders, renamed or deleted there show at once.
			if now := files(); now != was {
				was = now
				s.FilesChanged()
			}
		}
	}
}

// packWires writes what the wires carry as three short lists (in the
// order of the state's wires): v volts (a bus: its number), a amperes,
// s the bits of graph.WireView.S. Four figures are plenty for the eye.
func packWires(ws []graph.WireView) map[string]any {
	v, a, st := make([]float32, len(ws)), make([]float32, len(ws)), make([]int, len(ws))
	for i, w := range ws {
		v[i], a[i], st[i] = short(w.V), short(w.A), int(w.S)
	}
	return map[string]any{"v": v, "a": a, "s": st}
}

func short(x float32) float32 {
	if x == 0 || x != x || x > 1e30 || x < -1e30 {
		return 0
	}
	if x == float32(int64(x)) {
		return x // (a bus's number: exactly)
	}
	m := math.Pow(10, 3-math.Floor(math.Log10(math.Abs(float64(x)))))
	return float32(math.Round(float64(x)*m) / m)
}

// sendViews sends each browser the live views of the nodes it watches.
// The views are collected once, for all the watched nodes together.
func (s *Server) sendViews() {
	s.mu.Lock()
	if len(s.clients) == 0 {
		s.mu.Unlock()
		return
	}
	var union map[string]bool
	all := false
	for c := range s.clients {
		if c.watch == nil {
			all = true
			break
		}
		if union == nil {
			union = map[string]bool{}
		}
		for id := range c.watch {
			union[id] = true
		}
	}
	s.mu.Unlock()
	if all {
		union = nil
	}
	live := s.rt.Look(union)
	views := live.Nodes
	common := map[string]any{"type": "view", "master": s.rt.ReadMaster(), "engine": s.stats(), "sim": s.rt.SimState()}
	common["wires"] = packWires(live.Wires)
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.clients {
		if len(c.send) > cap(c.send)/2 {
			continue // (a busy tab: readings can be skipped, edits can't)
		}
		mine := views
		if c.watch != nil {
			mine = map[string]any{}
			for id := range c.watch {
				if v, ok := views[id]; ok {
					mine[id] = v
				}
			}
		}
		common["views"] = mine
		b, err := json.Marshal(common)
		if err != nil {
			log.Printf("encode: %v", err)
			return
		}
		select {
		case c.send <- b:
		default:
			c.conn.CloseNow()
		}
	}
}

// Autosave writes the patch if it changed.
func (s *Server) Autosave() {
	s.mu.Lock()
	dirty := s.dirty
	s.dirty = false
	s.mu.Unlock()
	if !dirty {
		return
	}
	d := s.rt.Doc()
	s.mu.Lock()
	d.Name = s.current
	s.mu.Unlock()
	if err := graph.SaveDoc(s.patchPath(AutosaveName), d); err != nil {
		log.Printf("autosave: %v", err)
	}
}

func loopback(addr string) bool {
	a, err := netip.ParseAddrPort(addr)
	return err == nil && a.Addr().Unmap().IsLoopback()
}

// SetHost: the name from -addr, under which the page opens too.
func (s *Server) SetHost(name string) { s.host = strings.ToLower(name) }

// ownName says whether the page was opened under an address of this
// computer: localhost, an IP number, or the name given with -addr.
// (Another website can have its own name lead here, on the local network
// also one ending in .local; then "the same origin" proves nothing. An IP
// number can't be made to lead elsewhere.)
func (s *Server) ownName(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	_, err := netip.ParseAddr(host)
	return err == nil || host == "localhost" || (s.host != "" && host == s.host)
}

func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	// Accept checks that the page asking is our own page (same origin),
	// so another website open in your browser can't drive the engine
	// (Handler has checked the name it was opened under).
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(1 << 20)
	c := &client{send: make(chan []byte, 256), conn: conn, here: loopback(r.RemoteAddr)}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Writer: one goroutine per browser, so a slow tab never blocks others.
	go func() {
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case b := <-c.send:
				wctx, wcancel := context.WithTimeout(ctx, 5*time.Second)
				err := conn.Write(wctx, websocket.MessageText, b)
				wcancel()
				if err != nil {
					return
				}
			}
		}
	}()

	s.mu.Lock()
	current := s.current
	s.clients[c] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.clients, c)
		talking := s.talker == c
		if talking {
			s.talker = nil
		}
		s.mu.Unlock()
		if talking {
			s.spoken().Cancel() // the page went away mid-sentence: give the mic back to the patch
		}
		conn.CloseNow()
	}()

	hello := map[string]any{
		"type": "hello", "catalog": graph.Catalog(), "state": s.rt.State(),
		"patches": s.patches(), "clusters": s.clusters(), "patch": current,
	}
	if s.copilot != nil {
		hello["ai"] = s.aiInfo()
	}
	hello["speech"] = s.spoken() != nil
	if h, ok := graph.HelpFor("app"); ok {
		hello["appHelp"] = h // explanations for the header and panels
	}
	s.sendTo(c, hello)

	for {
		_, b, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var cmd command
		if err := json.Unmarshal(b, &cmd); err != nil {
			s.sendTo(c, map[string]any{"type": "error", "msg": "bad message: " + err.Error()})
			continue
		}
		if cmd.Op == "watch" { // {op, nodes}: the nodes this page shows live
			w := make(map[string]bool, len(cmd.Nodes))
			for _, id := range cmd.Nodes {
				w[id] = true
			}
			s.mu.Lock()
			c.watch = w
			s.mu.Unlock()
			continue
		}
		if cmd.Op == "ai_talk" {
			s.talk(ctx, c, cmd.Value >= 0.5)
			continue
		}
		if strings.HasPrefix(cmd.Op, "ai_") {
			// Copilot ops may wait on the network: never in the read loop.
			go func() {
				if reply, err := s.applyAI(ctx, c, cmd); err != nil {
					s.sendTo(c, map[string]any{"type": "error", "op": cmd.Op, "msg": err.Error()})
				} else if reply != nil {
					s.sendTo(c, reply)
				}
			}()
			continue
		}
		if label, key, ok := s.undoStep(cmd); ok {
			s.rt.Checkpoint(label, key)
		}
		if reply, err := s.apply(cmd); err != nil {
			s.sendTo(c, map[string]any{"type": "error", "op": cmd.Op, "msg": err.Error()})
		} else if reply != nil {
			s.sendTo(c, reply)
		}
	}
}

// command is one request from the browser. Which fields matter depends on Op.
// maxPaste: the most nodes one paste may add (a sanity limit: the
// clipboard may hold anything).
const maxPaste = 5000

type command struct {
	Op       string             `json:"op"`
	Type     string             `json:"type"`
	Node     string             `json:"node"`
	X        float64            `json:"x"`
	Y        float64            `json:"y"`
	Wire     graph.Wire         `json:"wire"`
	Param    string             `json:"param"`
	Value    float32            `json:"value"`
	Num      float64            `json:"num"` // sim: the new value
	Settings map[string]string  `json:"settings"`
	Label    string             `json:"label"`
	Name     string             `json:"name"`
	Args     map[string]float64 `json:"args"`
	Parent   string             `json:"parent"` // the cluster being edited ("" = top level)
	Nodes    []string           `json:"nodes"`
	W        float64            `json:"w"`
	Dir      string             `json:"dir"`   // addport: "in" or "out"
	Port     string             `json:"port"`  // portoff: an input's name, or "out:" + an output's
	Inner    *graph.PortEnd     `json:"inner"` // addport: the port inside it's wired to
	Outer    *graph.PortEnd     `json:"outer"` // addport: … or the one outside
	H        float64            `json:"h"`
	Crossing *graph.Crossing    `json:"crossing"` // declareport: which wires, the port's name and settings
	Piece    *graph.Doc         `json:"piece"`    // paste: nodes and their wires, copied (⌘C) from this or another patch
	Moves    []struct {
		Node string  `json:"node"`
		X    float64 `json:"x"`
		Y    float64 `json:"y"`
	} `json:"moves"`
	// Copilot.
	Provider string   `json:"provider"`
	Model    string   `json:"model"`
	Text     string   `json:"text"`
	ID       int      `json:"id"`
	Seen     []string `json:"seen"` // ai_ask: the cards in the window (parent: the group it shows)
	// Step: movemany: the name of an undo step of its own (a layout you
	// asked for, "tidy up"); without it a layout belongs to the edit
	// before it.
	Step string `json:"step"`
}

// undoStep says how a command counts in the undo history: the name of
// the step it starts and its key (commands with the same key close
// together are one step: a drag, typing), or ok false: its changes
// belong to the step before (an automatic layout). A command that
// changes nothing makes no step (graph.Runtime.Checkpoint).
func (s *Server) undoStep(c command) (label, key string, ok bool) {
	n := s.rt.NodeName
	switch c.Op {
	case "add":
		title := c.Type
		if t, found := graph.Lookup(c.Type); found && t.Title != "" {
			title = t.Title
		}
		return "add " + title, "", true
	case "remove":
		return "delete " + n(c.Node), "", true
	case "connect", "disconnect":
		return fmt.Sprintf("%s %s.%s – %s.%s", c.Op, n(c.Wire.From), c.Wire.Out, n(c.Wire.To), c.Wire.In), "", true
	case "join":
		return "connect", "", c.Inner != nil && c.Outer != nil
	case "sim":
		return "simulation", "sim", true
	case "set":
		return fmt.Sprintf("change %s %s", n(c.Node), c.Param), "set:" + c.Node + ":" + c.Param, true
	case "configure":
		return "change " + n(c.Node), "cfg:" + c.Node, true
	case "label":
		return "rename " + n(c.Node), "label:" + c.Node, true
	case "note":
		return "note on " + n(c.Node), "note:" + c.Node, true
	case "move":
		return "move", "move", true
	case "cardsize":
		return "size " + n(c.Node), "size:" + c.Node, true
	case "movemany":
		return c.Step, "", c.Step != ""
	case "group", "frame", "duplicate", "paste":
		return c.Op, "", true
	case "ungroup":
		return "ungroup " + n(c.Node), "", true
	case "lookinside":
		return "look inside " + n(c.Node), "", true
	case "closeagain":
		return "close " + n(c.Node) + " again", "", true
	case "fold":
		if c.Value >= 0.5 {
			return "open " + n(c.Node), "", true
		}
		return "fold " + n(c.Node), "", true
	case "moveto":
		return "move into a group", "", true
	case "declareport", "addport", "removeport", "savecluster":
		return map[string]string{"declareport": "name a port", "addport": "add a port", "removeport": "remove a port", "savecluster": "save to the library"}[c.Op], "", true
	case "addcluster":
		return "insert " + c.Name, "", true
	case "portoff":
		return "switch a port of " + n(c.Node), "", true
	case "oncard":
		return "show on card", "", true
	}
	return "", "", false
}

// talk handles the talk key: pressed starts recording, released stops it
// and sends the transcription back to that page ("ai_heard"), which puts
// it into the copilot's box.
func (s *Server) talk(ctx context.Context, c *client, on bool) {
	speech := s.spoken()
	if speech == nil {
		s.sendTo(c, map[string]any{"type": "error", "op": "ai_talk", "msg": "spoken commands need an OpenAI key: enter it with 🔑 in the tutor panel (or set OPENAI_API_KEY)"})
		return
	}
	s.mu.Lock()
	if on {
		if s.talker != nil && s.talker != c {
			s.mu.Unlock()
			s.sendTo(c, map[string]any{"type": "error", "op": "ai_talk", "msg": "another window is listening"})
			return
		}
		s.talker = c
		s.mu.Unlock()
		speech.Start()
		s.sendTo(c, map[string]any{"type": "ai_talk", "on": true})
		return
	}
	if s.talker != c {
		s.mu.Unlock()
		return
	}
	s.talker = nil
	s.mu.Unlock()
	s.sendTo(c, map[string]any{"type": "ai_talk", "on": false})
	prompt := s.speechPrompt()
	go func() {
		tctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		text, err := speech.Stop(tctx, prompt)
		if err != nil {
			s.sendTo(c, map[string]any{"type": "error", "op": "ai_talk", "msg": err.Error()})
			return
		}
		s.sendTo(c, map[string]any{"type": "ai_heard", "text": text})
	}()
}

// speechPrompt is the vocabulary hint for the transcription: the parts'
// names, and the labels in this patch.
func (s *Server) speechPrompt() string {
	var b strings.Builder
	b.WriteString("Requests to Deeptronics, an electronics simulator. Parts: ")
	for i, t := range graph.Types() {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(t.Title)
	}
	b.WriteString(". Words: ohm, kilohm, microfarad, nanofarad, millihenry, volt, milliampere, hertz, anode, cathode, 6502.")
	seen := map[string]bool{}
	for _, n := range s.rt.State().Nodes {
		if n.Label != "" && !seen[n.Label] && b.Len() < 900 {
			if len(seen) == 0 {
				b.WriteString(" In this patch: ")
			} else {
				b.WriteString(", ")
			}
			seen[n.Label] = true
			b.WriteString(n.Label)
		}
	}
	return b.String()
}

// applyAI runs the copilot ops.
func (s *Server) applyAI(ctx context.Context, from *client, c command) (map[string]any, error) {
	if s.copilot == nil {
		return nil, errors.New("the copilot is not running")
	}
	switch c.Op {
	case "ai_ask":
		at := ai.Place{Selected: c.Nodes, Inside: c.Parent, Seen: c.Seen}
		if c.Wire != (graph.Wire{}) {
			at.Wire = &c.Wire
		}
		return nil, s.copilot.Ask(c.Provider, c.Model, c.Text, at)
	case "ai_stop":
		s.copilot.Stop()
		return nil, nil
	case "ai_reset":
		s.copilot.Reset()
		return nil, nil
	case "ai_key": // {op, provider, text: the key, "" to forget it}
		if s.keys == nil {
			return nil, errors.New("no keys can be entered here")
		}
		if !from.here {
			return nil, errors.New("not taken: a key would travel unencrypted; enter it on the computer Deeptronics runs on")
		}
		if err := s.keys.Set(ctx, c.Provider, c.Text); err != nil {
			return nil, err
		}
		s.keysChanged()
		s.broadcast(map[string]any{"type": "ai_info", "ai": s.aiInfo(), "speech": s.spoken() != nil})
		return map[string]any{"type": "ai_key", "provider": c.Provider, "removed": c.Text == ""}, nil
	case "ai_models":
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		ms, err := s.copilot.Models(ctx, c.Provider)
		if err != nil {
			return nil, fmt.Errorf("model list: %w", err)
		}
		return map[string]any{"type": "ai_models", "provider": c.Provider, "models": ms}, nil
	}
	return nil, fmt.Errorf("unknown op %q", c.Op)
}

var (
	// A name is the file's name, whatever the language: only what a file
	// system can't take is refused (and a dot in front, which hides it).
	validPatch   = regexp.MustCompile(`^[^./\\:*?"<>|\x00-\x1f][^/\\:*?"<>|\x00-\x1f]{0,99}$`)
	validCluster = validPatch
)

func (s *Server) apply(c command) (map[string]any, error) {
	switch c.Op {
	case "add":
		id, err := s.rt.AddNodeWith(c.Type, c.Parent, c.X, c.Y, c.Settings) // (settings: optional)
		return map[string]any{"type": "added", "node": id}, err
	case "group":
		id, err := s.rt.Group(c.Nodes)
		return map[string]any{"type": "added", "node": id}, err
	case "frame": // {op, nodes}: put them into a frame (see graph.IsFrame)
		id, err := s.rt.Frame(c.Nodes)
		return map[string]any{"type": "added", "node": id}, err
	case "ungroup":
		return nil, s.rt.Ungroup(c.Node)
	case "lookinside": // {op, node: a part}: a group that does the same takes its place
		id, err := inside.Look(s.rt, c.Node)
		return map[string]any{"type": "opened", "node": id}, err
	case "closeagain":
		id, err := inside.Close(s.rt, c.Node)
		return map[string]any{"type": "added", "node": id}, err
	case "declareport": // {op, node: the cluster, crossing: {dir, from, out, name, settings, y}}
		if c.Crossing == nil {
			return nil, errors.New("which wires?")
		}
		_, err := s.rt.DeclarePort(c.Node, *c.Crossing)
		return nil, err
	case "removeport": // {op, node: the cluster input or output node}
		return nil, s.rt.RemovePort(c.Node)
	case "moveto": // {op, nodes, parent: a cluster or "" (top), moves: where they go in it}
		pos := map[string][2]float64{}
		for _, m := range c.Moves {
			pos[m.Node] = [2]float64{m.X, m.Y}
		}
		return nil, s.rt.MoveTo(c.Nodes, c.Parent, pos)
	case "savecluster":
		name, err := s.SaveCluster(c.Node, c.Name)
		if err != nil {
			return nil, err
		}
		return map[string]any{"type": "clustersaved", "name": name}, nil
	case "paste": // {op, piece, parent, x, y}: a copied piece, with fresh ids, its top-left at x, y
		if c.Piece == nil || len(c.Piece.Nodes) == 0 {
			return nil, errors.New("nothing to paste")
		}
		if len(c.Piece.Nodes) > maxPaste {
			return nil, fmt.Errorf("too much to paste at once (%d nodes, at most %d)", len(c.Piece.Nodes), maxPaste)
		}
		ids, err := s.rt.Insert(*c.Piece, c.Parent, c.X, c.Y)
		return map[string]any{"type": "duplicated", "nodes": ids}, err
	case "addcluster":
		ids, err := s.InsertCluster(c.Name, c.Parent, c.X, c.Y)
		if err != nil {
			return nil, err
		}
		if len(ids) == 1 {
			return map[string]any{"type": "added", "node": ids[0]}, nil
		}
		return nil, nil
	case "undo":
		label, err := s.rt.Undo()
		return map[string]any{"type": "undone", "label": label}, err
	case "redo":
		label, err := s.rt.Redo()
		return map[string]any{"type": "redone", "label": label}, err
	case "remove":
		return nil, s.rt.RemoveNode(c.Node)
	case "connect":
		return nil, s.rt.Connect(c.Wire)
	case "join": // {op, inner, outer: two pins on the same side of their cards ("out:x": right)}
		if c.Inner == nil || c.Outer == nil {
			return nil, errors.New("which pins?")
		}
		return nil, s.rt.Join(*c.Inner, *c.Outer)
	case "disconnect":
		return nil, s.rt.Disconnect(c.Wire)
	case "sim": // {op, name: speed | paused | vdd, value64}
		s.rt.SetSim(func(d *graph.SimDoc) {
			switch c.Name {
			case "speed":
				d.Speed = c.Num
			case "vdd":
				d.Vdd = c.Num
			case "paused":
				d.Paused = c.Num != 0
			}
		})
		return nil, nil
	case "simstep":
		s.rt.StepOnce()
		return nil, nil
	case "restart":
		return nil, s.rt.Restart()
	case "check":
		return map[string]any{"type": "faults", "faults": s.rt.Check()}, nil
	case "unmute": // after a device change muted the output
		if s.unmute != nil {
			s.unmute()
		}
		return nil, nil
	case "set":
		return nil, s.rt.SetParam(c.Node, c.Param, c.Value)
	case "event": // e.g. a tap: {op: "event", node, name: "tap", args: {t, vel}}
		return nil, s.rt.Event(c.Node, c.Name, c.Args)
	case "configure":
		return nil, s.rt.Configure(c.Node, c.Settings)
	case "move":
		return nil, s.rt.Move(c.Node, c.X, c.Y)
	case "movemany": // a layout: {op, moves: [{node, x, y}, …], nodes: junctions without a wire, which go}
		if err := s.rt.RemoveLone(c.Nodes); err != nil {
			return nil, err
		}
		pos := map[string][2]float64{}
		for _, m := range c.Moves {
			pos[m.Node] = [2]float64{m.X, m.Y}
		}
		return nil, s.rt.MoveMany(pos)
	case "label":
		return nil, s.rt.SetLabel(c.Node, c.Label)
	case "portoff": // {op, node, port: an input's name or "out:" + an output's, value: 1 off, 0 on}
		return nil, s.rt.SetPortOff(c.Node, c.Port, c.Value >= 0.5)
	case "oncard": // {op, node, value: 1 shows its widget on its group's folded card, 0 not}
		return nil, s.rt.SetOnCard(c.Node, c.Value >= 0.5)
	case "note": // {op, node, label: the text}
		return nil, s.rt.SetNote(c.Node, c.Label)
	case "duplicate": // {op, nodes}: copies 40 px down and right
		ids, err := s.rt.Duplicate(c.Nodes, 40, 40)
		return map[string]any{"type": "duplicated", "nodes": ids}, err
	case "fold": // {op, node, value: 1 unfold / 0 fold, moves: the layout that goes with it}
		pos := map[string][2]float64{}
		for _, m := range c.Moves {
			pos[m.Node] = [2]float64{m.X, m.Y}
		}
		return nil, s.rt.SetUnfolded(c.Node, c.Value >= 0.5, pos)
	case "addport": // {op, node: cluster, dir, inner | outer, x, y}: a wire dragged across the edge
		_, err := s.rt.AddPort(c.Node, c.Dir, c.Inner, c.Outer, c.X, c.Y)
		return nil, err
	case "cardsize": // {op, node, w, h}: a folded cluster's card, sized by hand
		return nil, s.rt.SetCardSize(c.Node, c.W, c.H)
	case "save":
		c.Name = strings.TrimSpace(c.Name)
		if !validPatch.MatchString(c.Name) || c.Name == AutosaveName {
			return nil, fmt.Errorf("not saved: a file can't be called %q", c.Name)
		}
		d := s.rt.Doc()
		d.Name = c.Name
		if err := graph.SaveDoc(s.patchPath(c.Name), d); err != nil {
			return nil, err
		}
		s.setCurrent(c.Name)
		s.FilesChanged()
		path := s.patchPath(c.Name)
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		return map[string]any{"type": "saved", "name": c.Name, "path": path}, nil
	case "load":
		if !validPatch.MatchString(c.Name) {
			return nil, errors.New("invalid patch name")
		}
		d, err := graph.LoadDoc(s.patchPath(c.Name))
		if err != nil {
			return nil, err
		}
		if err := s.rt.Load(d); err != nil {
			return nil, fmt.Errorf("patch %s: %w", c.Name, err)
		}
		s.setCurrent(c.Name)
		return map[string]any{"type": "loaded", "name": c.Name}, nil
	case "peek": // {op, name}: a saved patch as the UI sees it, for a read-only browse window; nothing of it runs, the live patch is untouched
		if !validPatch.MatchString(c.Name) {
			return nil, errors.New("invalid patch name")
		}
		d, err := graph.LoadDoc(s.patchPath(c.Name))
		if err != nil {
			return nil, err
		}
		st, err := graph.Peek(d)
		if err != nil {
			return nil, fmt.Errorf("patch %s: %w", c.Name, err)
		}
		return map[string]any{"type": "peek", "name": c.Name, "state": st}, nil
	case "clear":
		s.setCurrent("")
		return map[string]any{"type": "loaded", "name": ""}, s.rt.Load(graph.Doc{})
	}
	return nil, fmt.Errorf("unknown op %q", c.Op)
}

func (s *Server) setCurrent(name string) {
	s.mu.Lock()
	s.current = name
	s.mu.Unlock()
}

func (s *Server) patchPath(name string) string { return filepath.Join(s.patchDir, name+".json") }

// The saved circuits, for the copilot (ai.Shelf).
func (s *Server) Circuits() []string { return s.patches() }
func (s *Server) CircuitDoc(name string) (graph.Doc, error) {
	if !validPatch.MatchString(name) {
		return graph.Doc{}, errors.New("invalid patch name")
	}
	return graph.LoadDoc(s.patchPath(name))
}
func (s *Server) CurrentCircuit() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}

// patches lists saved patches (without the autosave).
func (s *Server) patches() []string {
	ents, _ := os.ReadDir(s.patchDir)
	var ps []string
	for _, e := range ents {
		n, ok := strings.CutSuffix(e.Name(), ".json")
		if ok && n != AutosaveName && validPatch.MatchString(n) {
			ps = append(ps, n)
		}
	}
	sort.Strings(ps)
	return ps
}

// SaveCluster saves cluster node to the library as name (trimmed) and
// returns the name. A saved cluster can't keep wires to nodes outside
// it: each wire crossing its edge gets a port first (here too, so the
// patch and the library copy are the same; the circuit doesn't change).
// An unnamed cluster takes the library name, here and in the copy.
func (s *Server) SaveCluster(node, name string) (string, error) {
	name = strings.TrimSpace(name)
	if !validCluster.MatchString(name) || s.clusterDir == "" {
		return "", errors.New("a file can't have this name")
	}
	if _, err := s.rt.DeclarePorts(node); err != nil {
		return "", err
	}
	d, err := s.rt.Export(node)
	if err != nil {
		return "", err
	}
	d.Name = name
	for i := range d.Nodes {
		if d.Nodes[i].ID == node && d.Nodes[i].Label == "" {
			d.Nodes[i].Label = name
			_ = s.rt.SetLabel(node, name)
		}
	}
	if err := graph.SaveDoc(filepath.Join(s.clusterDir, name+".json"), d); err != nil {
		return "", err
	}
	s.FilesChanged()
	return name, nil
}

// InsertCluster puts a copy of the library's cluster name into parent
// ("" = the top level) at x, y, with fresh ids, and returns them.
func (s *Server) InsertCluster(name, parent string, x, y float64) ([]string, error) {
	d, err := s.LibraryDoc(name)
	if err != nil {
		return nil, err
	}
	ids, err := s.rt.Insert(d, parent, x, y)
	if err != nil {
		return nil, fmt.Errorf("cluster %s: %w", name, err)
	}
	return ids, nil
}

// LibraryDoc reads the library's cluster name.
func (s *Server) LibraryDoc(name string) (graph.Doc, error) {
	if !validCluster.MatchString(name) || s.clusterDir == "" {
		return graph.Doc{}, fmt.Errorf("invalid cluster name %q", name)
	}
	return graph.LoadDoc(filepath.Join(s.clusterDir, name+".json"))
}

// Clusters lists the library's clusters by name.
func (s *Server) Clusters() []string { return s.clusters() }

// clusters lists the saved clusters.
func (s *Server) clusters() []string {
	cs := []string{}
	if s.clusterDir == "" {
		return cs
	}
	ents, _ := os.ReadDir(s.clusterDir)
	for _, e := range ents {
		n, ok := strings.CutSuffix(e.Name(), ".json")
		if ok && validCluster.MatchString(n) {
			cs = append(cs, n)
		}
	}
	sort.Strings(cs)
	return cs
}

func (s *Server) sendTo(c *client, msg any) {
	b, err := json.Marshal(msg)
	if err != nil {
		log.Printf("encode: %v", err)
		return
	}
	select {
	case c.send <- b:
	default:
		c.conn.CloseNow() // this browser can't keep up; it will reconnect
	}
}

func (s *Server) broadcast(msg any) {
	b, err := json.Marshal(msg)
	if err != nil {
		log.Printf("encode: %v", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.clients {
		select {
		case c.send <- b:
		default:
			c.conn.CloseNow()
		}
	}
}
