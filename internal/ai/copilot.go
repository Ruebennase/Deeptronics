package ai

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ruebennase/Deeptronics/internal/graph"
	"github.com/Ruebennase/Deeptronics/internal/inside"
)

// maxRounds caps how many tool-using turns one request may take, so a
// confused model can't loop forever (and spend your money).
const maxRounds = 30

// Copilot runs conversations against one of the configured providers.
type Copilot struct {
	rt        *graph.Runtime
	providers []Provider
	emit      func(msg map[string]any) // sends to every browser

	mu      sync.Mutex
	history []Message
	log     []map[string]any // what browsers have been shown, replayed to new ones
	busy    bool
	dropped bool      // New chat was pressed while it worked: the rest is not wanted
	warned  bool      // that the conversation is long
	since   time.Time // when the running request was asked
	cancel  context.CancelFunc
	types   string    // cached list_node_types result
	lib     Library   // the cluster library (nil: none)
	shelf   Shelf     // the saved circuits (nil: none)
	last    *snapshot // the circuit after the last answer (see place.go)
	// One request is one undo step (graph.Runtime.CheckpointRun).
	asked          int
	step, stepName string
}

// clip shortens s to n runes, with … when cut.
func clip(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}

// Library is the cluster library (the clusters/ folder), served by the
// server, which also offers it to the browser.
type Library interface {
	Clusters() []string
	LibraryDoc(name string) (graph.Doc, error)
	SaveCluster(node, name string) (string, error)
	InsertCluster(name, parent string, x, y float64) ([]string, error)
}

// SetLibrary gives the copilot the cluster library.
func (c *Copilot) SetLibrary(l Library) { c.lib = l }

// New creates a copilot. Providers without a key should not be passed.
func New(rt *graph.Runtime, providers []Provider, emit func(map[string]any)) *Copilot {
	return &Copilot{rt: rt, providers: providers, emit: emit}
}

// SetProviders replaces the providers (a key was entered or removed). A
// request already running goes on with the one it has.
func (c *Copilot) SetProviders(ps []Provider) {
	c.mu.Lock()
	c.providers = ps
	c.mu.Unlock()
}

func (c *Copilot) available() []Provider {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.providers
}

// ProvidersFromEnv returns the providers whose API keys are set:
// ANTHROPIC_API_KEY / OPENAI_API_KEY. Optional: default models
// (DEEPTRONICS_CLAUDE_MODEL / DEEPTRONICS_OPENAI_MODEL) and API addresses for
// proxies, compatible services or tests (DEEPTRONICS_ANTHROPIC_BASE_URL /
// DEEPTRONICS_OPENAI_BASE_URL).
func ProvidersFromEnv(getenv func(string) string) []Provider {
	var ps []Provider
	if k := getenv("ANTHROPIC_API_KEY"); k != "" {
		ps = append(ps, &Anthropic{Key: Secret(k), Model: getenv("DEEPTRONICS_CLAUDE_MODEL"), BaseURL: getenv("DEEPTRONICS_ANTHROPIC_BASE_URL")})
	}
	if k := getenv("OPENAI_API_KEY"); k != "" {
		ps = append(ps, &OpenAI{Key: Secret(k), Model: getenv("DEEPTRONICS_OPENAI_MODEL"), BaseURL: getenv("DEEPTRONICS_OPENAI_BASE_URL")})
	}
	return ps
}

// Info describes the copilot for the UI.
func (c *Copilot) Info() map[string]any {
	var ps []map[string]any
	for _, p := range c.available() {
		ps = append(ps, map[string]any{"id": p.ID(), "title": p.Title(), "model": p.DefaultModel()})
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return map[string]any{"providers": ps, "log": c.log, "busy": c.busy, "seconds": c.seconds()}
}

// seconds: how long the running request has taken (c.mu is held).
func (c *Copilot) seconds() float64 {
	if !c.busy {
		return 0
	}
	return time.Since(c.since).Seconds()
}

func (c *Copilot) provider(id string) (Provider, error) {
	ps := c.available()
	for _, p := range ps {
		if p.ID() == id {
			return p, nil
		}
	}
	if len(ps) == 0 {
		return nil, errors.New("no AI yet: enter an API key with 🔑 in the tutor panel (or set OPENAI_API_KEY or ANTHROPIC_API_KEY)")
	}
	return nil, fmt.Errorf("no API key for %q", id)
}

// Models lists a provider's models.
func (c *Copilot) Models(ctx context.Context, providerID string) ([]string, error) {
	p, err := c.provider(providerID)
	if err != nil {
		return nil, err
	}
	return p.Models(ctx)
}

// show sends a message to the browsers and remembers it for new ones.
func (c *Copilot) show(msg map[string]any) {
	msg["type"] = "ai"
	c.mu.Lock()
	if c.dropped {
		c.mu.Unlock()
		return
	}
	c.log = append(c.log, msg)
	if len(c.log) > 500 {
		c.log = c.log[len(c.log)-500:]
	}
	c.mu.Unlock()
	c.emit(msg)
}

// Ask starts working on a request in the background. at: where the user is
// and what is selected ("this" in the request means it).
func (c *Copilot) Ask(providerID, model, text string, at Place) error {
	p, err := c.provider(providerID)
	if err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	c.mu.Lock()
	if c.busy {
		c.mu.Unlock()
		return errors.New("still working on the last request (press Stop to cancel it)")
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.busy, c.cancel, c.since, c.dropped = true, cancel, time.Now(), false
	c.mu.Unlock()

	c.mu.Lock()
	c.asked++
	c.step = fmt.Sprintf("ai:%d", c.asked)
	c.stepName = "AI: " + clip(text, 40)
	c.mu.Unlock()
	c.show(map[string]any{"kind": "user", "text": text})
	c.emit(map[string]any{"type": "ai", "kind": "busy", "busy": true})
	text = c.placeText(at) + text
	go func() {
		defer cancel()
		used, steps, err := c.run(ctx, p, model, text)
		c.remember()
		if err != nil {
			msg := err.Error()
			if errors.Is(err, context.Canceled) {
				msg = "stopped"
			}
			c.show(map[string]any{"kind": "error", "text": msg})
		}
		c.showUsage(used, steps)
		c.mu.Lock()
		c.busy, c.cancel = false, nil
		c.mu.Unlock()
		c.emit(map[string]any{"type": "ai", "kind": "busy", "busy": false})
	}()
	return nil
}

// Stop cancels the running request.
func (c *Copilot) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		c.cancel()
	}
}

// Reset forgets the conversation, also what a running request would add.
func (c *Copilot) Reset() {
	c.Stop()
	c.mu.Lock()
	c.history, c.log, c.last, c.warned = nil, nil, nil, false
	c.dropped = c.busy
	c.mu.Unlock()
	c.emit(map[string]any{"type": "ai", "kind": "reset"})
}

func (c *Copilot) run(ctx context.Context, p Provider, model, text string) (used Usage, steps int, err error) {
	c.mu.Lock()
	hist := append([]Message(nil), c.history...)
	c.mu.Unlock()
	hist = append(hist, Message{Role: "user", Text: text})
	// Whatever happens, keep the conversation consistent for next time:
	// every tool call must have its result.
	defer func() {
		c.mu.Lock()
		if !c.dropped {
			c.history = hist
		}
		c.mu.Unlock()
	}()

	for range maxRounds {
		reply, err := p.Chat(ctx, model, systemPrompt, hist, tools, c.teller())
		if reply.Usage.In > 0 {
			used.add(reply.Usage)
			steps++
		}
		if reply.Usage.Short {
			c.show(map[string]any{"kind": "shortened"})
		}
		if err != nil {
			// Close the turn (after the user's text or the last tool
			// results), so the next request starts from a valid history.
			if reply.Text != "" { // what there was of the answer
				c.show(map[string]any{"kind": "assistant", "text": reply.Text})
				reply.Text += "\n"
			}
			hist = append(hist, Message{Role: "assistant", Text: reply.Text + "(failed: " + err.Error() + ")"})
			return used, steps, err
		}
		hist = append(hist, reply)
		if reply.Text != "" {
			c.show(map[string]any{"kind": "assistant", "text": reply.Text})
		}
		if len(reply.Calls) == 0 {
			return used, steps, nil
		}
		for _, call := range reply.Calls {
			c.mu.Lock()
			key, name := c.step, c.stepName
			c.mu.Unlock()
			c.rt.CheckpointRun(name, key)
			result, summary, err := c.exec(call)
			msg := map[string]any{"kind": "tool", "name": call.Name, "summary": summary}
			if err != nil {
				result = "error: " + err.Error()
				msg["error"] = err.Error()
			}
			c.show(msg)
			hist = append(hist, Message{Role: "tool", CallID: call.ID, Text: result})
		}
		if ctx.Err() != nil {
			hist = append(hist, Message{Role: "assistant", Text: "(stopped by the user)"})
			return used, steps, ctx.Err()
		}
	}
	hist = append(hist, Message{Role: "assistant", Text: "(stopped: too many steps)"})
	return used, steps, fmt.Errorf("stopped after %d steps", maxRounds)
}

// longTalk: from this size on (in tokens) a new conversation is suggested.
// The instructions and tools alone are some 8,000.
const longTalk = 30000

// showUsage tells what a request took, and warns once when the
// conversation has become long.
func (c *Copilot) showUsage(u Usage, steps int) {
	if steps == 0 {
		return // (the API doesn't say)
	}
	c.mu.Lock()
	long := u.Size >= longTalk
	warn := long && !c.warned
	c.warned = long && !c.dropped
	c.mu.Unlock()
	c.show(map[string]any{"kind": "usage", "steps": steps, "in": u.In, "cached": u.Cached, "out": u.Out, "size": u.Size, "long": warn})
}

// teller passes the model's progress on to the browsers: when it turns to
// something else, and twice a second how far it is. (Not kept in the log.)
func (c *Copilot) teller() func(Progress) {
	var last Progress
	var at time.Time
	return func(p Progress) {
		if p == last || p.Doing == last.Doing && p.Tool == last.Tool && time.Since(at) < 500*time.Millisecond {
			return
		}
		last, at = p, time.Now()
		c.emit(map[string]any{"type": "ai", "kind": "progress", "doing": p.Doing, "tool": p.Tool, "chars": p.Chars})
	}
}

// ----------------------------------------------------------- tools

var tools = []Tool{
	{Name: "list_parts", Description: "List every kind of part with its pins, values (unit, default, range) and menus. Call this once before building something.",
		Schema: obj(nil)},
	{Name: "get_patch", Description: "The current patch: parts with their values, pins, settings, notes, and the wires.",
		Schema: obj(nil)},
	{Name: "build", Description: "Build a whole circuit (or an addition to one) in a single call: parts and the wires between them. Prefer this to many add_node and connect calls. Pins are written \"name.pin\"; name is the name you give here, or the id of a part already in the patch. A wire joins any two pins, whatever side they are drawn on; several wires at a pin are one electrical node. Returns the ids and any errors, then the result of check_circuit.",
		Schema: obj(map[string]any{
			"parts": map[string]any{"type": "array", "items": obj(map[string]any{
				"name":     str("your name for it in this call, e.g. \"r1\""),
				"type":     str("part type, from list_parts"),
				"label":    str("optional short name on the card, 1-3 words"),
				"note":     str("optional: what it does here and why (a sentence or two; good for teaching)"),
				"values":   map[string]any{"type": "object", "description": "value name → number in its base unit: {\"ohms\": 4700}, {\"farads\": 1e-7}", "additionalProperties": map[string]any{"type": "number"}},
				"settings": map[string]any{"type": "object", "description": "menu or text settings: {\"bits\": \"8\"}, {\"name\": \"clk\"}", "additionalProperties": map[string]any{"type": "string"}},
			}, "name", "type")},
			"wires":  map[string]any{"type": "array", "items": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "description": "pairs of pins: [[\"bat.+\", \"r1.a\"], [\"r1.b\", \"led.a\"]]"},
			"inside": str("optional: the id of a group to build in"),
		}, "parts", "wires")},
	{Name: "add_node", Description: "Add one part. Returns its id.",
		Schema: obj(map[string]any{
			"type":     str("part type, from list_parts"),
			"x":        num("canvas x in px (optional: it is laid out automatically)"),
			"y":        num("canvas y in px (optional)"),
			"inside":   str("optional: the id of a group to put it in (default: the top level)"),
			"label":    str("optional short name shown on the card: 1-3 words"),
			"note":     str("optional note on the card: what it does and why, a few lines"),
			"params":   map[string]any{"type": "object", "description": "value name → number in its base unit, e.g. {\"ohms\": 4700}", "additionalProperties": map[string]any{"type": "number"}},
			"settings": map[string]any{"type": "object", "description": "menu or text settings, e.g. {\"bits\": \"8\"}", "additionalProperties": map[string]any{"type": "string"}},
		}, "type")},
	{Name: "connect", Description: "Wire two pins together (any two; a wire has no direction). If both are drawn on the same side a junction dot may be added.",
		Schema: obj(map[string]any{"node": str("part id"), "pin": str("its pin"), "to": str("the other part's id"), "to_pin": str("its pin")}, "node", "pin", "to", "to_pin")},
	{Name: "disconnect", Description: "Remove a wire, as get_patch lists it.",
		Schema: obj(map[string]any{"from": str("from"), "out": str("out"), "to": str("to"), "in": str("in")}, "from", "out", "to", "in")},
	{Name: "set_param", Description: "Set a value of a part, in its base unit (Ω, F, H, V, Hz, s). Menu values take the option's index. Also flips switches (closed: 1) and holds buttons (pressed: 1, then 0).",
		Schema: obj(map[string]any{"node": str("part id"), "param": str("value name"), "value": num("new value")}, "node", "param", "value")},
	{Name: "configure", Description: "Change a part's menu or text settings: bits, inputs, a ROM's text and language (hex or 6502), a label's name.",
		Schema: obj(map[string]any{"node": str("part id"), "settings": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "setting → text"}}, "node", "settings")},
	{Name: "measure", Description: "Let the circuit run for some simulated time and measure the voltage against ground at pins: mean, rms, min, max, frequency; and the present currents of those parts. Use it to check your work and to explain with real numbers. For digital pins 0 V is 0 and the logic supply is 1; a bus gives its number.",
		Schema: obj(map[string]any{
			"pins":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "pins as \"id.pin\", at most 24"},
			"seconds": num("simulated seconds to run (default 0.1; at least a few periods of what you look at)"),
		}, "pins")},
	{Name: "read_display", Description: "See what a display shows now: the picture of a screen with video RAM (one hexadecimal digit per pixel, its colour; \".\" is black), a terminal's text, the registers of a processor, the bytes of a memory around the last one used, a number display … Use it to check a program you wrote.",
		Schema: obj(map[string]any{"node": str("part id")}, "node")},
	{Name: "type_text", Description: "Type on a keyboard or terminal part, as the user would: a BASIC program with its line numbers, RUN, an answer. Lines end with \\n (Return). \\u0003 is control C and stops a BASIC program. Then let it run with measure (a program line needs about 0.1 s) and look with read_display.",
		Schema: obj(map[string]any{"node": str("part id of the keyboard or terminal"), "text": str("what to type")}, "node", "text")},
	{Name: "check_circuit", Description: "Look for faults: loose pins, dead wires, missing ground, an LED the wrong way round, short circuits, too much current, outputs that fight, a program with a mistake. Use it after building, and first of all when the user asks why something doesn't work.",
		Schema: obj(nil)},
	{Name: "set_sim", Description: "Control time: speed (simulated seconds per real second; 1 = real time, 0.001 = slow motion, 1e-8 to watch gates switch), paused, vdd (the voltage of a digital 1), restart (power off and on).",
		Schema: obj(map[string]any{"speed": num("simulated seconds per second"), "paused": map[string]any{"type": "boolean"}, "vdd": num("volts"), "restart": map[string]any{"type": "boolean"}})},
	{Name: "remove_node", Description: "Remove a node and its wires.", Schema: obj(map[string]any{"node": str("node id")}, "node")},
	{Name: "group", Description: "Pack parts into a group: one card, like a chip, which the user can zoom into. The nodes must all be at the top level or all inside the same cluster; a cluster may be grouped again (clusters nest). Their wires stay as they are: a wire crossing the group's edge is drawn as a dot on it. Returns the group's id. Group what belongs together (an adder bit, a power supply, an amplifier stage) and label it.",
		Schema: obj(map[string]any{
			"nodes": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "ids of the nodes to group"},
			"label": str("optional short name shown on the cluster, 1-3 words, e.g. \"full adder\" (explanations go in a note: set_note)"),
		}, "nodes")},
	{Name: "frame", Description: "Put nodes into a frame: a tinted area with a title that only keeps them together for the eye (always open, no ports, wires run straight to the nodes in it; the circuit doesn't change). Use frames to lay out a patch in readable parts (\"oscillator\", \"divider\", \"display\") when nothing needs to be packed away; use group for a reusable unit with ports. Same rules as group for where the nodes are. Returns the frame's id; ungroup removes it and keeps the nodes.",
		Schema: obj(map[string]any{
			"nodes": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "ids of the nodes to frame"},
			"label": str("optional title, 1-3 words"),
			"value": map[string]any{"type": "number", "description": fmt.Sprintf("optional colour 0-%d: 0 grey, 1 blue, 2 green, 3 yellow, 4 orange, 5 red, 6 purple, 7 teal", graph.MaxTint)},
		}, "nodes")},
	{Name: "move", Description: "Move nodes into a cluster, or out of one to another cluster or the top level. The nodes must all be in the same place. Their wires stay as they are (a wire crossing a group's edge directly is fine); a wire that went through a port of the cluster they enter or leave becomes a direct wire. Nodes are placed by the automatic layout.",
		Schema: obj(map[string]any{
			"nodes": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "ids of the nodes to move"},
			"into":  str("the cluster id to move them into, or \"\" for the top level"),
		}, "nodes", "into")},
	{Name: "ungroup", Description: "Dissolve a cluster: its nodes move out to where it was, and wires through its ports become direct wires again.",
		Schema: obj(map[string]any{"node": str("cluster id")}, "node")},
	{Name: "look_inside", Description: "Open a part one level: a group with the same pins that does the same with simpler parts takes its place, wires stay (counter → flip-flops and gates → NANDs → transistors; op-amp, comparator, multiplier, analogswitch, timer555 → transistors; crystal → coil, capacitors, resistor; seven → LEDs; ram and rom → two halves, then cells). These are fixed, tested plans: use them instead of building the inside yourself. Parts that can be opened have \"opens\": true in list_parts. A memory starts from 0. Returns the group's id.",
		Schema: obj(map[string]any{"node": str("part id")}, "node")},
	{Name: "close_again", Description: "Put the simple part back in the place of a group made by look_inside (\"opened_from\" in get_patch). Changes made inside are lost.",
		Schema: obj(map[string]any{"node": str("group id")}, "node")},
	{Name: "compare_with_part", Description: "Prove that a group does the same as a digital part: both get the same random inputs, side by side, outside the patch. The group needs pins with the names of the part's pins. Use it for every inside or variant you build yourself (\"now with NANDs only\"), and correct the group if it differs. A group from look_inside is compared with the part it was; for others give type, settings and params.",
		Schema: obj(map[string]any{"node": str("group id"), "type": str("part type, e.g. \"dff\""),
			"settings": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "the part's menus, e.g. {\"bits\": \"4\"}"},
			"params":   map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "number"}, "description": "the part's values, e.g. {\"modulo\": 10}"}}, "node")},
	{Name: "fold", Description: "Show a cluster open in place (its nodes drawn inside it, open=true) or folded to a small card (open=false). Display only; the circuit doesn't change.",
		Schema: obj(map[string]any{"node": str("cluster id"), "open": map[string]any{"type": "boolean", "description": "true: open in place; false: folded"}}, "node", "open")},
	{Name: "add_port", Description: "Give a cluster a named input or output: a cin (dir \"in\") or cout (dir \"out\") node inside it, placed after its other fixed ports (their order is the order on the card). Outside, wire to or from the group's port by that name; inside, wire the cin's \"out\" to what it feeds, or into the cout's \"in\". Give node and port to wire it inside right away (dir in: an input of a node inside; dir out: an output of one): it takes that port's kind. Without them it is blank: its first wire decides its kind, unless kind is given. Returns the port node's id and the port's name.",
		Schema: obj(map[string]any{
			"cluster": str("cluster id"),
			"dir":     map[string]any{"type": "string", "enum": []string{"in", "out"}, "description": "in: an input of the cluster; out: an output"},
			"name":    str("optional port name, 1-3 words (default: after what it is wired to, or in 2, out 3 …)"),
			"kind":    map[string]any{"type": "string", "description": "optional: pin, or pin8 for a bus of 8 bits"},
			"node":    str("optional: a node inside the cluster to wire the port to"),
			"port":    str("with node: its input (dir in) or output (dir out)"),
		}, "cluster", "dir")},
	{Name: "remove_port", Description: "Remove a group's named input or output (its cin/cout node). Its wires run straight across the edge again where they can; the circuit doesn't change.",
		Schema: obj(map[string]any{"node": str("the cin or cout node's id")}, "node")},
	{Name: "show_on_card", Description: "Show a part's face (a switch, button, input, LED, display, meter, scope) that is inside a cluster on the group's folded card, so it can be played without opening the group; on=false hides it again. Use it for the few controls a group's user needs (a button, a display); give the node a short label, the card shows it.",
		Schema: obj(map[string]any{"node": str("the control node's id (inside a cluster)"), "on": map[string]any{"type": "boolean", "description": "true: show on the card; false: not"}}, "node", "on")},
	{Name: "list_library", Description: "The user's cluster library: saved groups (gates from transistors, adders, counters …) with their inputs, outputs and note. Look here before building something that may already exist.",
		Schema: obj(nil)},
	{Name: "save_to_library", Description: "Save a cluster to the user's library under a name (letters, digits, spaces, - and _), to be inserted again in this or another patch. Wires crossing its edge get named ports first (the circuit doesn't change). A library entry of the same name is replaced: only do that when the user asks.",
		Schema: obj(map[string]any{"node": str("cluster id"), "name": str("library name")}, "node", "name")},
	{Name: "insert_from_library", Description: "Insert a copy of a library cluster (from list_library), with fresh ids. Wire it through its ports by name. Returns the new group's id.",
		Schema: obj(map[string]any{
			"name":   str("library name"),
			"inside": str("optional: a cluster to put it in (default: the top level)"),
		}, "name")},
	{Name: "set_label", Description: "Rename a node's card (any node, a cluster or a frame too): the short name shown on it, 1-3 words. Explanations go in a note (set_note). \"\" removes the label (the card shows its type). A group's port node (cin/cout) is renamed as its port; its wires follow.",
		Schema: obj(map[string]any{"node": str("node id"), "label": str("the new name")}, "node", "label")},
	{Name: "set_note", Description: "Write a note on a node's card (any node, a cluster too): a few lines of plain text, newlines allowed, shown at the bottom of the card. Use it to document what a part does and why, instead of long names (names stay 1-3 words). \"\" removes the note. For a free-standing text card, add_node a \"note\" node and set_note it.",
		Schema: obj(map[string]any{"node": str("node id"), "text": str("the note")}, "node", "text")},
	{Name: "duplicate", Description: "Copy nodes (all in the same place), clusters with everything inside them, nested ones too; the wires between the copies are kept, wires from outside are not (wire the copies yourself). Returns the copies' ids in the same order.",
		Schema: obj(map[string]any{"nodes": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "ids of the nodes to copy"}}, "nodes")},
}

func obj(props map[string]any, required ...string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	o := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		o["required"] = required
	}
	return o
}
func str(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
func num(d string) map[string]any { return map[string]any{"type": "number", "description": d} }

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// exec runs one tool call. It returns the result for the model and a
// short summary for the chat log.
func (c *Copilot) exec(call ToolCall) (result, summary string, err error) {
	var a struct {
		Type, Label, Note, Text, Node, From, Out, To, In, Param, Into, Inside, Cluster, Dir, Name, Kind, Port, Pin string
		ToPin                                                                                                      string `json:"to_pin"`
		X, Y, Value, Seconds, Speed, Vdd                                                                           *float64
		Params                                                                                                     map[string]float64
		Settings                                                                                                   map[string]string
		Nodes, Pins, Topics                                                                                        []string
		Open, On, Paused, Restart                                                                                  *bool
		Parts                                                                                                      []partSpec
		Wires                                                                                                      [][]string
	}
	if call.Bad != "" {
		return "", call.Name, errors.New("the arguments were not valid JSON, so nothing was done. Send the call again; you wrote: " + clip(call.Bad, 300))
	}
	if len(call.Args) > 0 {
		if err := json.Unmarshal(call.Args, &a); err != nil {
			return "", call.Name, fmt.Errorf("bad arguments: %v", err)
		}
	}
	switch call.Name {
	case "list_parts":
		return c.nodeTypes(), "looked through the parts", nil

	case "read_help":
		result, err = readHelp(a.Topics)
		return result, "read about " + strings.Join(a.Topics, ", "), err
	case "point_at":
		result, err = c.pointAt(a.Nodes)
		return result, "pointed at " + strings.Join(a.Nodes, ", "), err
	case "list_circuits":
		result, err = c.listCircuits()
		return result, "looked through the saved circuits", err
	case "offer_circuit":
		result, err = c.offerCircuit(a.Name)
		return result, "offered " + a.Name, err

	case "build":
		return c.build(a.Parts, a.Wires, a.Inside)

	case "measure":
		return c.measure(a.Pins, a.Seconds)

	case "type_text":
		return "typed", "typed on " + a.Node, c.typeText(a.Node, a.Text)

	case "read_display":
		result, err = c.readDisplay(a.Node)
		return result, "looked at " + a.Node, err

	case "check_circuit":
		time.Sleep(60 * time.Millisecond) // (let it run a moment after the last edit)
		fs := c.rt.Check()
		if len(fs) == 0 {
			return "no faults found", "checked the circuit: nothing wrong", nil
		}
		return toJSON(fs), fmt.Sprintf("checked the circuit: %d remark(s)", len(fs)), nil

	case "set_sim":
		if a.Restart != nil && *a.Restart {
			if err := c.rt.Restart(); err != nil {
				return "", "restart", err
			}
		}
		c.rt.SetSim(func(d *graph.SimDoc) {
			if a.Speed != nil {
				d.Speed = *a.Speed
			}
			if a.Vdd != nil {
				d.Vdd = *a.Vdd
			}
			if a.Paused != nil {
				d.Paused = *a.Paused
			}
		})
		return toJSON(c.rt.SimState()), "set the simulation", nil

	case "configure":
		return "ok", "configured " + a.Node, c.rt.Configure(a.Node, a.Settings)

	case "get_patch":
		return toJSON(c.patchForAI()), "looked at the patch", nil

	case "add_node":
		x, y := c.freeSpot(a.Inside)
		if a.X != nil && a.Y != nil {
			x, y = *a.X, *a.Y
		}
		id, err := c.rt.AddNodeWith(a.Type, a.Inside, x, y, a.Settings)
		if err != nil {
			return "", "add " + a.Type, err
		}
		if a.Label != "" {
			c.rt.SetLabel(id, a.Label)
		}
		var errs []string
		if a.Note != "" {
			if err := c.rt.SetNote(id, a.Note); err != nil {
				errs = append(errs, err.Error())
			}
		}
		for k, v := range a.Params {
			if _, err := c.setParam(id, k, v); err != nil {
				errs = append(errs, err.Error())
			}
		}
		res := toJSON(map[string]any{"id": id, "errors": errs})
		return res, fmt.Sprintf("added %s (%s)", a.Type, id), nil

	case "remove_node":
		return "ok", "removed " + a.Node, c.rt.RemoveNode(a.Node)

	case "connect":
		return "ok", fmt.Sprintf("wired %s.%s – %s.%s", a.Node, a.Pin, a.To, a.ToPin),
			c.rt.JoinPins(graph.PortEnd{Node: a.Node, Port: a.Pin}, graph.PortEnd{Node: a.To, Port: a.ToPin})

	case "disconnect":
		return "ok", fmt.Sprintf("removed the wire %s.%s – %s.%s", a.From, a.Out, a.To, a.In),
			c.rt.Disconnect(graph.Wire{From: a.From, Out: a.Out, To: a.To, In: a.In})

	case "set_param":
		if a.Value == nil {
			return "", "set", errors.New("value is required")
		}
		v, err := c.setParam(a.Node, a.Param, *a.Value)
		return toJSON(map[string]any{"value": v}), fmt.Sprintf("set %s.%s = %.4g", a.Node, a.Param, v), err

	case "group":
		cid, err := c.rt.Group(a.Nodes)
		if err != nil {
			return "", "group", err
		}
		if a.Label != "" {
			c.rt.SetLabel(cid, a.Label)
		}
		name := cid
		if a.Label != "" {
			name = fmt.Sprintf("%q (%s)", a.Label, cid)
		}
		return toJSON(map[string]any{"id": cid}), fmt.Sprintf("grouped %d nodes into %s", len(a.Nodes), name), nil

	case "frame":
		fid, err := c.rt.Frame(a.Nodes)
		if err != nil {
			return "", "frame", err
		}
		if a.Label != "" {
			c.rt.SetLabel(fid, a.Label)
		}
		if a.Value != nil {
			if err := c.rt.Configure(fid, map[string]string{"frame": "1", "tint": strconv.Itoa(int(*a.Value))}); err != nil {
				return "", "frame", err
			}
		}
		return toJSON(map[string]any{"id": fid}), fmt.Sprintf("framed %d nodes in %s", len(a.Nodes), fid), nil

	case "move":
		where := "the top level"
		if a.Into != "" {
			where = a.Into
		}
		return "ok", fmt.Sprintf("moved %d nodes into %s", len(a.Nodes), where), c.rt.MoveTo(a.Nodes, a.Into, nil)

	case "ungroup":
		return "ok", "ungrouped " + a.Node, c.rt.Ungroup(a.Node)

	case "look_inside":
		id, err := inside.Look(c.rt, a.Node)
		return toJSON(map[string]any{"id": id}), "looked inside " + a.Node, err

	case "close_again":
		id, err := inside.Close(c.rt, a.Node)
		return toJSON(map[string]any{"id": id}), "closed " + a.Node + " again", err

	case "compare_with_part":
		return c.compare(a.Node, a.Type, a.Settings, a.Params)

	case "fold":
		if a.Open == nil {
			return "", "fold", errors.New("open is required")
		}
		what := "folded "
		if *a.Open {
			what = "opened "
		}
		return "ok", what + a.Node, c.rt.SetUnfolded(a.Node, *a.Open, nil)

	case "add_port":
		return c.addPort(a.Cluster, a.Dir, a.Name, a.Kind, a.Node, a.Port)

	case "remove_port":
		if nd := c.nodeState(a.Node); nd == nil || (nd.Type != graph.CinType && nd.Type != graph.CoutType) {
			return "", "remove port " + a.Node, fmt.Errorf("%q is not a group's input or output node (cin/cout)", a.Node)
		}
		return "ok", "removed port " + a.Node, c.rt.RemovePort(a.Node)

	case "show_on_card":
		if a.On == nil {
			return "", "show on card", errors.New("on is required")
		}
		nd := c.nodeState(a.Node)
		if nd == nil {
			return "", "show on card", fmt.Errorf("no node %q", a.Node)
		}
		if nd.Parent == "" {
			return "", "show on card", fmt.Errorf("%s is not inside a cluster", a.Node)
		}
		if p := c.nodeState(nd.Parent); p != nil && p.Settings["frame"] == "1" {
			return "", "show on card", fmt.Errorf("%s is in a frame, which has no card to show it on", a.Node)
		}
		if !faceUIs[nd.UI] {
			return "", "show on card", fmt.Errorf("%s (%s) has no widget a card can show (switches, lamps, displays, meters, scopes)", a.Node, nd.Type)
		}
		if err := c.rt.SetOnCard(a.Node, *a.On); err != nil {
			return "", "show on card", err
		}
		if *a.On {
			return "ok", fmt.Sprintf("showed %s on the card of %s", a.Node, nd.Parent), nil
		}
		return "ok", fmt.Sprintf("took %s off the card of %s", a.Node, nd.Parent), nil

	case "list_library":
		return toJSON(c.library()), "looked at the library", nil

	case "save_to_library":
		if c.lib == nil {
			return "", "save to library", errors.New("there is no library")
		}
		name, err := c.lib.SaveCluster(a.Node, a.Name)
		if err != nil {
			return "", "save to library", err
		}
		return toJSON(map[string]any{"name": name}), fmt.Sprintf("saved %s to the library as %q", a.Node, name), nil

	case "insert_from_library":
		if c.lib == nil {
			return "", "insert from library", errors.New("there is no library")
		}
		x, y := c.freeSpot(a.Inside)
		ids, err := c.lib.InsertCluster(a.Name, a.Inside, x, y)
		if err != nil {
			return "", "insert " + a.Name, err
		}
		res := map[string]any{"ids": ids}
		if len(ids) == 1 {
			res = map[string]any{"id": ids[0]}
		}
		return toJSON(res), fmt.Sprintf("inserted %q from the library", a.Name), nil

	case "set_label":
		if err := c.rt.SetLabel(a.Node, a.Label); err != nil {
			return "", "rename " + a.Node, err
		}
		return "ok", fmt.Sprintf("renamed %s to %q", a.Node, strings.TrimSpace(a.Label)), nil

	case "set_note":
		if err := c.rt.SetNote(a.Node, a.Text); err != nil {
			return "", "note on " + a.Node, err
		}
		if a.Text == "" {
			return "ok", "removed the note on " + a.Node, nil
		}
		return "ok", "wrote a note on " + a.Node, nil

	case "duplicate":
		ids, err := c.rt.Duplicate(a.Nodes, 40, 40)
		if err != nil {
			return "", "duplicate", err
		}
		return toJSON(map[string]any{"copies": ids}), fmt.Sprintf("duplicated %d node(s)", len(ids)), nil

	}
	return "", call.Name, fmt.Errorf("unknown tool %q", call.Name)
}

// setParam clamps the value to the input's range, so the AI can't set
// a gain of 1000 by mistake.
func (c *Copilot) setParam(node, param string, v float64) (float64, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, errors.New("value must be a finite number")
	}
	for _, n := range c.rt.State().Nodes {
		if n.ID != node {
			continue
		}
		for _, p := range n.Inputs {
			if p.Name == param && p.Max > p.Min {
				v = math.Max(float64(p.Min), math.Min(float64(p.Max), v))
			}
		}
	}
	return v, c.rt.SetParam(node, param, float32(v))
}

// freeSpot places a new node to the right of everything else.
// freeSpot: a place right of everything at one level (parent "" = the
// top level; inside a cluster, its own units).
func (c *Copilot) freeSpot(parent string) (float64, float64) {
	x := 40.0
	for _, n := range c.rt.State().Nodes {
		if n.Parent == parent {
			x = math.Max(x, n.X+300)
		}
	}
	return x, 60
}

// readDisplay gives what a part shows, a picture as lines of text.
func (c *Copilot) readDisplay(id string) (string, error) {
	n, _ := c.rt.Look(map[string]bool{id: true}).Nodes[id].(map[string]any)
	x := n["x"]
	if x == nil {
		return "", fmt.Errorf("%q shows nothing (measure its pins instead)", id)
	}
	m, _ := x.(map[string]any)
	pix, _ := m["pix"].(string)
	w, _ := m["w"].(int)
	if w == 0 {
		return toJSON(x), nil
	}
	var b strings.Builder
	if lines, ok := m["lines"].([]string); ok {
		b.WriteString("The text on it, line by line (\"\": a line of graphics):\n")
		for i, l := range lines {
			fmt.Fprintf(&b, "%d %q\n", i+1, strings.TrimRight(l, " "))
		}
		if m["graphics"] != true {
			return b.String(), nil
		}
	}
	// A large picture is made smaller: a character for n x n pixels, the
	// first that isn't black.
	k := (w + 127) / 128
	fmt.Fprintf(&b, "%d x %d pixels, the top row first", w, len(pix)/w)
	if k > 1 {
		fmt.Fprintf(&b, ", a character for %d x %d of them", k, k)
	}
	b.WriteString(":\n")
	for y := 0; y*w < len(pix); y += k {
		for x := 0; x < w; x += k {
			c := byte('.')
			for i := 0; i < k*k && c == '.'; i++ {
				if at := (y+i/k)*w + min(x+i%k, w-1); at < len(pix) && pix[at] != '0' {
					c = pix[at]
				}
			}
			b.WriteByte(c)
		}
		b.WriteByte('\n')
	}
	return b.String(), nil
}

// typeText types on a keyboard or a terminal.
func (c *Copilot) typeText(id, text string) error {
	n := c.nodeState(id)
	if n == nil {
		return fmt.Errorf("no node %q", id)
	}
	name := "text"
	switch {
	case n.Type == "terminal":
		name = "key"
		if len(text) > 64 {
			return errors.New("a terminal takes 64 characters at once: type less, let it run, go on")
		}
	case n.Type != "keyboard":
		return fmt.Errorf("%s is a %s: type on a keyboard or a terminal", id, n.Type)
	}
	for i := range len(text) {
		ch := text[i]
		if ch == '\n' {
			ch = 13
		}
		event := name
		if ch == 3 {
			event = "key" // (control C must not wait)
		}
		if err := c.rt.Event(id, event, map[string]float64{"code": float64(ch)}); err != nil {
			return fmt.Errorf("character %d (%q): %w", i+1, ch, err)
		}
	}
	return nil
}

// faceUIs: the widgets a folded group's card can show (web/app.js
// FACE_UIS).
var faceUIs = map[string]bool{"switch": true, "push": true, "bits": true, "pot": true, "led": true, "lamp": true, "number": true, "seven": true,
	"volt": true, "amp": true, "scope": true, "xyscope": true, "watch": true, "terminal": true, "speaker": true, "clock": true, "video": true, "pad": true, "keys": true}

// nodeState: node id as State gives it, or nil.
func (c *Copilot) nodeState(id string) *graph.NodeState {
	st := c.rt.State()
	for i := range st.Nodes {
		if st.Nodes[i].ID == id {
			return &st.Nodes[i]
		}
	}
	return nil
}

// addPort gives cluster cid a declared port, as the group menu's Add
// input/Add output does (blank, fixed after the other fixed ports), or
// wired inside to node.port at once (as a wire dragged to the edge).
func (c *Copilot) addPort(cid, dir, name, kind, node, port string) (string, string, error) {
	what := "add a port to " + cid
	if dir != "in" && dir != "out" {
		return "", what, fmt.Errorf("dir is \"in\" or \"out\", not %q", dir)
	}
	cl := c.nodeState(cid)
	if cl == nil || cl.Type != graph.ClusterType {
		return "", what, fmt.Errorf("%q is not a cluster", cid)
	}
	if cl.Settings["frame"] == "1" {
		return "", what, errors.New("a frame has no ports (use a group)")
	}
	typ := graph.CinType
	if dir == "out" {
		typ = graph.CoutType
	}
	// Where: below the fixed ports of that side (their height is their
	// order), beside the ports already there or else left/right of the
	// nodes inside.
	st := c.rt.State()
	var xs, fixedYs, allYs []float64
	var innerXs []float64
	for _, n := range st.Nodes {
		if n.Parent != cid {
			continue
		}
		allYs = append(allYs, n.Y)
		if n.Type == typ {
			xs = append(xs, n.X)
			if n.Settings["pinned"] == "1" {
				fixedYs = append(fixedYs, n.Y)
			}
		} else if n.Type != graph.CinType && n.Type != graph.CoutType {
			innerXs = append(innerXs, n.X)
		}
	}
	var x, y float64
	switch {
	case len(xs) > 0:
		x = xs[0]
	case dir == "in":
		x = math.Min(0, slices.Min(append(innerXs, 0))) - 200
	default:
		x = math.Max(0, slices.Max(append(innerXs, 0))) + 260
	}
	if len(fixedYs) > 0 {
		y = slices.Max(fixedYs) + 40
	} else {
		y = math.Min(0, slices.Min(append(allYs, 0))) - 40
	}
	var id string
	var err error
	if node != "" {
		if nd := c.nodeState(node); nd == nil || nd.Parent != cid {
			return "", what, fmt.Errorf("%q is not a node directly inside %s", node, cid)
		}
		id, err = c.rt.AddPort(cid, dir, &graph.PortEnd{Node: node, Port: port}, nil, x, y)
		if err == nil {
			err = c.rt.Configure(id, map[string]string{"pinned": "1"})
		}
	} else {
		set := map[string]string{"pinned": "1"}
		if kind != "" {
			set["kind"] = kind
		}
		id, err = c.rt.AddNodeWith(typ, cid, x, y, set)
	}
	if err != nil {
		return "", what, err
	}
	if name = strings.TrimSpace(name); name != "" {
		if err := c.rt.SetLabel(id, name); err != nil {
			return "", what, err
		}
	}
	got := ""
	if nd := c.nodeState(id); nd != nil {
		got = nd.Label
	}
	return toJSON(map[string]any{"id": id, "name": got}), fmt.Sprintf("gave %s the %sput %q (%s)", cid, dir, got, id), nil
}

// library: the saved clusters with their ports (cin/cout labels, top to
// bottom) and note, for list_library.
func (c *Copilot) library() []map[string]any {
	out := []map[string]any{}
	if c.lib == nil {
		return out
	}
	for _, name := range c.lib.Clusters() {
		d, err := c.lib.LibraryDoc(name)
		if err != nil {
			continue
		}
		e := map[string]any{"name": name, "nodes": len(d.Nodes)}
		top := ""
		for _, n := range d.Nodes {
			if n.Parent == "" && n.Type == graph.ClusterType {
				top = n.ID
				if n.Note != "" {
					e["note"] = n.Note
				}
			}
		}
		ports := func(typ string) []string {
			var ps []graph.NodeDoc
			for _, n := range d.Nodes {
				if n.Parent == top && n.Type == typ {
					ps = append(ps, n)
				}
			}
			slices.SortStableFunc(ps, func(a, b graph.NodeDoc) int { return cmp.Compare(a.Y, b.Y) })
			names := []string{}
			for _, p := range ps {
				nm := p.Label
				if k := p.Settings["kind"]; k != "" {
					nm += " (" + k + ")"
				}
				names = append(names, nm)
			}
			return names
		}
		e["inputs"], e["outputs"] = ports(graph.CinType), ports(graph.CoutType)
		out = append(out, e)
	}
	return out
}

// compare runs a group beside the part it is meant to be.
func (c *Copilot) compare(id, typ string, settings map[string]string, params map[string]float64) (result, summary string, err error) {
	summary = "compared " + id
	g, err := c.rt.Export(id)
	if err != nil {
		return "", summary, err
	}
	part := graph.NodeDoc{ID: "part", Type: typ, Settings: map[string]string{}, Params: map[string]float32{}}
	if was := g.Nodes[0].Closed; was != nil && (typ == "" || typ == was.Type) {
		part.Type, part.Settings, part.Params = was.Type, was.Settings, was.Params
	}
	t, ok := graph.Lookup(part.Type)
	if !ok {
		return "", summary, fmt.Errorf("say which part it should be like: type")
	}
	all := map[string]string{}
	maps.Copy(all, t.Defaults)
	maps.Copy(all, part.Settings)
	maps.Copy(all, settings)
	part.Settings = all
	for k, v := range params {
		part.Params[k] = float32(v)
	}
	summary = fmt.Sprintf("compared %s with a %s", c.rt.NodeName(id), t.Title)
	diff, err := inside.Compare(g, part, c.rt.SimState().Vdd, 300)
	if err != nil {
		return "", summary, err
	}
	if diff != "" {
		return "it differs: " + diff, summary + ": it differs", nil
	}
	return "the same in 300 random changes of the inputs", summary + ": the same", nil
}

func (c *Copilot) nodeTypes() string {
	c.mu.Lock()
	if c.types != "" {
		defer c.mu.Unlock()
		return c.types
	}
	c.mu.Unlock()
	var list []map[string]any
	for _, t := range graph.Types() {
		in, out, err := graph.TypePorts(t.Name)
		if err != nil {
			continue
		}
		e := map[string]any{"type": t.Name, "title": t.Title, "category": t.Category, "doc": t.Doc}
		pins, vals := []string{}, map[string]string{}
		for _, p := range append(in, out...) {
			if p.Kind == graph.Pin {
				n := p.Name
				if p.Width() > 1 {
					n += fmt.Sprintf(" (%d bits)", p.Width())
				}
				pins = append(pins, n)
				continue
			}
			v := fmt.Sprintf("%g %s (%g…%g)", p.Default, p.Unit, p.Min, p.Max)
			if len(p.Options) > 0 {
				v = fmt.Sprintf("%g; options by index: %s", p.Default, strings.Join(p.Options, ", "))
			}
			vals[p.Name] = v
		}
		e["pins"] = pins
		if graph.Opens(t.Name) {
			e["opens"] = true
		}
		if len(vals) > 0 {
			e["values"] = vals
		}
		if len(t.Choices) > 0 {
			ch := map[string]string{}
			for _, x := range t.Choices {
				ch[x.Name] = t.Defaults[x.Name] + "; one of " + strings.Join(x.Options, " ")
			}
			e["settings"] = ch
		}
		list = append(list, e)
	}
	s := toJSON(list)
	c.mu.Lock()
	c.types = s
	c.mu.Unlock()
	return s
}

func (c *Copilot) patchForAI() map[string]any {
	st := c.rt.State()
	var nodes []map[string]any
	for _, n := range st.Nodes {
		var pins []string
		vals := map[string]float32{}
		for _, p := range n.Inputs {
			if p.Kind == graph.Pin {
				pins = append(pins, p.Name)
			} else if p.Value != nil {
				vals[p.Name] = *p.Value
			}
		}
		for _, p := range n.Outputs {
			name := p.Name
			for _, q := range pins {
				if q == name {
					name = "out:" + name // (the same name on both sides)
					break
				}
			}
			pins = append(pins, name)
		}
		e := map[string]any{"id": n.ID, "type": n.Type, "pins": pins}
		if len(vals) > 0 {
			e["values"] = vals
		}
		if n.Label != "" {
			e["label"] = n.Label
		}
		if n.Note != "" {
			e["note"] = n.Note
		}
		if n.Parent != "" {
			e["inside"] = n.Parent
		}
		if n.Closed != nil {
			e["opened_from"] = n.Closed.Type
		}
		if len(n.Settings) > 0 {
			e["settings"] = n.Settings
			// (a machine's whole ROM in numbers says nothing to anyone)
			if t := n.Settings["text"]; len(t) > 4000 && n.Settings["language"] != "6502" {
				s := maps.Clone(n.Settings)
				s["text"] = t[:300] + fmt.Sprintf(" … (%d more characters left out)", len(t)-300)
				e["settings"] = s
			}
		}
		nodes = append(nodes, e)
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i]["id"].(string) < nodes[j]["id"].(string) })
	return map[string]any{"nodes": nodes, "wires": st.Wires, "sim": c.rt.SimState()}
}
