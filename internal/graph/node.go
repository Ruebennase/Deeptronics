// Package graph holds the patch: parts on a canvas, joined by wires, in
// groups that nest. It is the one source of truth; the browser and the
// copilot edit it with commands. From the wires it builds the netlist
// that internal/circuit simulates (netlist.go).
package graph

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/Ruebennase/Deeptronics/internal/circuit"
)

// Kind tells pins from values.
type Kind uint8

const (
	// Val ports are numbers set on the card (a resistance, a frequency).
	Val Kind = iota
	// Pin ports are electrical connections. Whether one is an "input"
	// (left edge) or an "output" (right edge) only says where it is drawn:
	// a wire joins two pins and current may flow either way.
	Pin
)

func (k Kind) String() string {
	if k == Pin {
		return "pin"
	}
	return "value"
}

func (k Kind) MarshalText() ([]byte, error) { return []byte(k.String()), nil }

// Port describes one pin or one value of a node.
type Port struct {
	Name string
	Kind Kind
	// Bits is the width of a pin: 0 or 1 a single wire, more a bus.
	Bits int
	// Default is a value's value until it is changed.
	Default float32
	// Min and Max are the useful range of a value.
	Min, Max float32
	// Log says the value is best dragged on a logarithmic scale, where
	// each step multiplies instead of adds (ohms, hertz, farads).
	Log bool
	// Unit is what the value is measured in ("Ω", "F"); the card shows it
	// with the usual prefixes (4.7 kΩ, 100 nF) and reads them.
	Unit string
	// Options names the choices of a menu-like value (a colour, a wave).
	Options []string
	// Group puts the port under a heading that folds away.
	Group string
	// Blank: a group port whose width isn't decided yet; its first wire
	// decides (portKinds).
	Blank bool
	// Play: a value that is played, not edited (a switch, a button): not
	// an undo step.
	Play bool
}

// Width is the pin's number of bits, at least 1.
func (p Port) Width() int { return max(1, p.Bits) }

// KindName is the pin's kind as a group port's "kind" setting has it:
// "pin", or "pin8" for a bus of eight.
func (p Port) KindName() string {
	if p.Kind == Pin && p.Width() > 1 {
		return "pin" + strconv.Itoa(p.Bits)
	}
	return p.Kind.String()
}

// Node is one node on the canvas.
type Node interface {
	Ports() (in, out []Port)
}

// Component is a node that is a part of the circuit. Element may return
// another one after a setting changed (a gate with more inputs); then
// Ctx.PortsChanged was called.
//
// The element's pins are the node's pins by name, its values the node's
// value ports in their order.
type Component interface {
	Node
	Element() circuit.Element
}

// Closer is implemented by nodes that hold something to let go of.
type Closer interface{ Close() }

// Configurable nodes take text settings (a number of bits, a program).
type Configurable interface {
	Configure(settings map[string]string) error
}

// Choice is a setting picked from a menu on the card.
type Choice struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Options []string `json:"options"`
}

// Ctx is handed to a node constructor.
type Ctx struct {
	Params *Params
	// PortsChanged tells the runtime that Ports() now returns something
	// different. Safe to call from any goroutine.
	PortsChanged func()
	// Browse: the node is made only to be looked at (a saved patch shown
	// read-only, see Peek), never run.
	Browse bool
}

// Params is a node's table of live numeric values: its declared params
// (a slider's value, min, max) and the defaults of its control inputs.
// Each value is an AtomicFloat, so the UI can change it while the
// circuit runs.
//
// The table itself (adding names) is only changed under the Runtime's
// lock.
type Params struct {
	m     map[string]*AtomicFloat
	order []string
}

func newParams() *Params { return &Params{m: map[string]*AtomicFloat{}} }

// Get returns the named value, creating it with def if it doesn't exist.
func (p *Params) Get(name string, def float32) *AtomicFloat {
	if a, ok := p.m[name]; ok {
		return a
	}
	a := &AtomicFloat{}
	a.Store(def)
	p.m[name] = a
	p.order = append(p.order, name)
	return a
}

// alias makes name share another value (a cluster input node's value is
// its cluster's port value). Caller holds the runtime's lock.
func (p *Params) alias(name string, a *AtomicFloat) {
	if _, ok := p.m[name]; !ok {
		p.order = append(p.order, name)
	}
	p.m[name] = a
}

// drop forgets a value (an input that went away). The audio thread may
// still hold it until the next netlist; that's fine. Caller holds the runtime's lock.
func (p *Params) drop(name string) {
	if _, ok := p.m[name]; ok {
		delete(p.m, name)
		p.order = slices.DeleteFunc(p.order, func(n string) bool { return n == name })
	}
}

func (p *Params) lookup(name string) (*AtomicFloat, bool) {
	a, ok := p.m[name]
	return a, ok
}

// ParamSpec declares a numeric parameter of a node type.
type ParamSpec struct {
	Name    string  `json:"name"`
	Default float32 `json:"default"`
	Min     float32 `json:"min"`
	Max     float32 `json:"max"`
}

// TypeInfo describes a node type in the registry.
type TypeInfo struct {
	Name     string      // unique id used in patches, e.g. "gain"
	Title    string      // shown in the UI, e.g. "Gain"
	Category string      // groups types in the add-node menu
	Doc      string      // one-line description
	UI       string      // widget the browser draws in the node body ("slider", "scope", ...), or ""
	Params   []ParamSpec // declared params, besides control-input defaults
	Settings []string    // names of text settings (see Configurable)
	Choices  []Choice    // those of the settings that are menus on the card
	// Defaults: settings a new node starts with, written into the patch
	// (so the browser knows them from the start, e.g. a ROM's text,
	// which decides the size of its card). See withDefaults.
	Defaults map[string]string
	New      func(ctx *Ctx) (Node, error)
}

var registry = map[string]*TypeInfo{}
var registryOrder []string

// Register adds a node type. Call it from an init function in the
// package that implements the node; nothing in the core needs to change.
func Register(t TypeInfo) {
	if t.Name == "" || t.New == nil {
		panic("graph.Register: name and constructor are required")
	}
	if _, dup := registry[t.Name]; dup {
		panic(fmt.Sprintf("graph.Register: duplicate node type %q", t.Name))
	}
	if t.Title == "" {
		t.Title = t.Name
	}
	registry[t.Name] = &t
	registryOrder = append(registryOrder, t.Name)
}

// Types lists all registered node types in registration order.
func Types() []*TypeInfo {
	r := make([]*TypeInfo, len(registryOrder))
	for i, n := range registryOrder {
		r[i] = registry[n]
	}
	return r
}

// Lookup finds a registered node type.
func Lookup(name string) (*TypeInfo, bool) {
	t, ok := registry[name]
	return t, ok
}

// TypePorts describes a node type's ports by creating a throwaway
// instance with default settings (not part of any patch). Used to tell
// the AI copilot what each type offers.
func TypePorts(typ string) (in, out []Port, err error) {
	return TypePortsWith(typ, nil)
}

// TypePortsWith is TypePorts for a node configured with settings (ports
// that depend on them, like a Form's cues).
func TypePortsWith(typ string, settings map[string]string) (in, out []Port, err error) {
	info, ok := Lookup(typ)
	if !ok {
		return nil, nil, fmt.Errorf("unknown node type %q", typ)
	}
	params := newParams()
	for _, ps := range info.Params {
		params.Get(ps.Name, ps.Default)
	}
	n, err := info.New(&Ctx{Params: params, PortsChanged: func() {}})
	if err != nil {
		return nil, nil, err
	}
	defer closeNode(n)
	if c, ok := n.(Configurable); ok && settings != nil {
		if err := c.Configure(settings); err != nil {
			return nil, nil, err
		}
	}
	in, out = n.Ports()
	return in, out, nil
}
