// Package circuit simulates electronic circuits: analog parts by solving
// Kirchhoff's laws (as SPICE does), digital parts by events, and both
// together where they meet.
//
// How it is organised:
//
//   - A Netlist lists the parts and which nets (electrical connections)
//     their pins are on. A bus pin has several bits, each on a net of its
//     own, so a splitter is only wiring.
//   - Nets with an analog part on them are solved (analog.go). Nets with
//     only digital pins carry 0 or 1 (logic.go), which is thousands of
//     times cheaper.
//   - Analog nets that share parts form an island. Islands are solved
//     apart from each other, each with a time step of its own: an LED on
//     a counter's output costs nothing while it doesn't change.
//   - Time is a whole number of picoseconds (int64: up to 106 days), so
//     digital events have exact times and nothing drifts.
//
// The package knows nothing about the canvas; internal/graph builds the
// netlist from the wires, internal/parts lists the parts for the menu.
package circuit

// Time is simulated time in picoseconds.
type Time int64

const (
	Picosecond  Time = 1
	Nanosecond  Time = 1000
	Microsecond Time = 1000 * Nanosecond
	Millisecond Time = 1000 * Microsecond
	Second      Time = 1000 * Millisecond
	never       Time = 1<<63 - 1
)

// Seconds converts to seconds.
func (t Time) Seconds() float64 { return float64(t) * 1e-12 }

// FromSeconds converts seconds to Time, rounding, and never overflowing.
func FromSeconds(s float64) Time {
	if s >= 9e6 {
		return Time(9e18)
	}
	return Time(s*1e12 + 0.5)
}

// Class says what a pin does to its net.
type Class uint8

const (
	Probe  Class = iota // only looks (a scope, a voltmeter's ideal input): no effect on the circuit
	Analog              // carries current: its net is solved
	In                  // a digital input
	Out                 // a digital output; may let go of the net (three-state)
	Weak                // a digital output anything else overrides (a pull-up)
	Bidir               // a digital output that also reads its net (a data bus)
	Link                // only wiring (ground, labels, splitters): see Linker
)

// Pin describes one connection of a part.
type Pin struct {
	Lazy  bool // read only at certain moments: a change need not wake the part, unless it asks for that (Logic.Listen)
	Name  string
	Right bool // drawn on the right edge of its card (only a matter of looks)
	Class Class
	Bits  int // 0 or 1: a single wire; more: a bus
}

// Width is the pin's number of bits, at least 1.
func (p Pin) Width() int { return max(1, p.Bits) }

// Element is one part. It is also a Solver (analog) or a Gate (digital),
// or both, or only wiring. All methods but Pins are called by the
// simulation only, one at a time.
type Element interface {
	Pins() []Pin
	// Set gives the part its values (a resistance, a frequency), in the
	// order of its Value inputs. Called before the first use and whenever
	// one changed.
	Set(v []float64)
}

// Value is where the simulation reads a part's value from; it may change
// at any time (a slider being moved).
type Value interface{ Load() float32 }

// Solver is an analog part.
type Solver interface {
	Element
	// Setup asks for what the part needs in the equations (matrix entries,
	// extra unknowns). n holds the unknown's number of each pin (0: ground;
	// -1: not an analog pin).
	Setup(b *Builder, n []int)
	// Load adds the part to the equations, linearised at the present guess
	// (Newton's method calls it several times per step).
	Load(a *Island)
	// Accept is called when a step is final: remember the state.
	Accept(a *Island)
	// Currents writes the current flowing into each pin (A).
	Currents(a *Island, i []float64)
}

// Dynamic parts change with time on their own: they have a memory
// (capacitors) or are sources that move.
type Dynamic interface {
	// Limit returns the longest next step (s) that keeps the part's error
	// small, judging by the step just solved; less than a.H means the step
	// was too long and is done again shorter.
	Limit(a *Island) float64
}

// Switcher parts jump at a threshold (a comparator, a 555). After each
// solution Cross returns how far into the step (0..1) the jump came, or 1
// for none: the step is then repeated to end there.
type Switcher interface{ Cross(a *Island) float64 }

// Jumper parts know when they will jump (a square wave): Next returns the
// time of the next jump after t, so that a step ends exactly there.
type Jumper interface{ Next(t Time) Time }

// Gate is a digital part.
type Gate interface {
	Element
	// Eval is called when an input changed (and once at the start): read
	// the inputs, set the outputs.
	Eval(l *Logic)
}

// Linker parts connect nets: Links lists pairs of pin bits that are one
// net (a splitter's bus bit and its single pin).
type Linker interface{ Links() [][2]PinBit }

// PinBit is one bit of one of a part's pins.
type PinBit struct{ Pin, Bit int }

// Namer parts put their pin on a net shared by all with the same name
// (net labels). "" is none.
type Namer interface{ NetName() string }

// Grounder parts are the 0 V reference.
type Grounder interface{ Ground() }

// Viewer parts show something of their own (an LED's brightness, a
// scope's traces). View is called with the simulation's lock held.
type Viewer interface{ View(now Time) any }

// Flusher parts are told how far time has come after every run (a net
// that didn't change sends no samples, but time passed all the same).
type Flusher interface{ Flush(now Time) }

// Eventer parts take presses that are no lasting value (a key typed).
type Eventer interface {
	Event(name string, args map[string]float64) error
}

// Isolated parts have pins with no path for current between them inside
// (a transformer's two sides, an amplifier's inputs): Groups lists the
// pins that do belong together. Refers lists pins that have a path to
// ground of their own (an amplifier's output). Others: all pins one group.
type Isolated interface {
	Groups() [][]int
	Refers() []int
}

// Checker parts say when they are used beyond what the real part stands.
type Checker interface{ Trouble() string }

// Closer parts hold something to let go of.
type Closer interface{ Close() }

// Sampler parts follow nets over time (scopes, speakers): Sample is
// called with the value of a pin (volts) at each solved step or event.
// Between two calls an analog net runs in a straight line; step is true
// for a digital net, which holds its value until t and then jumps.
type Sampler interface {
	Sample(pin int, t Time, v float64, step bool)
}

// Part is one element in a netlist.
type Part struct {
	ID     string
	El     Element
	Values []Value
	// Nets: for each pin, the net of each of its bits.
	Nets [][]int32
}

// Netlist is a whole circuit.
type Netlist struct {
	// ID tells circuits apart: the numbers of nets mean something only
	// in the circuit they are from (see Reading.Of).
	ID    uint64
	Parts []Part
	Nets  int // how many nets there are
	// Ground lists the nets at 0 V.
	Ground []int32
}
