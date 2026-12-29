// Package parts is the catalogue: every electronic part with its values,
// its menus and how it is drawn. The physics is in internal/circuit, the
// explanations are in help.md.
//
// To add a part: write its Element in internal/circuit, add a line to
// catalogue below, explain it in help.md (a test insists), and draw its
// symbol in web/app.js (SYMBOLS).
package parts

import (
	"fmt"
	"strconv"

	"github.com/Ruebennase/Deeptronics/internal/circuit"
	"github.com/Ruebennase/Deeptronics/internal/graph"
)

type settings = map[string]string

type def struct {
	name, title, cat, doc string
	ui                    string // the widget in the card: "" its symbol
	vals                  []graph.Port
	choices               []graph.Choice
	texts                 settings // text settings and what they start with
	make                  func(s settings) (circuit.Element, error)
}

// component is any part on the canvas.
type component struct {
	def *def
	ctx *graph.Ctx
	el  circuit.Element
	set settings // those the element was made with
	in  []graph.Port
	out []graph.Port
	err error
}

func (c *component) Ports() (in, out []graph.Port) { return c.in, c.out }
func (c *component) Element() circuit.Element      { return c.el }

// Problem says what is wrong with a setting ("" nothing).
func (c *component) Problem() string {
	if c.err != nil {
		return c.err.Error()
	}
	return ""
}
func (c *component) Close() {
	if x, ok := c.el.(circuit.Closer); ok {
		x.Close()
	}
}

func (c *component) build(s settings) error {
	full := settings{}
	for _, ch := range c.def.choices {
		full[ch.Name] = first(s[ch.Name], c.def.start(ch.Name))
	}
	for k, v := range c.def.texts {
		full[k] = v
		if x, ok := s[k]; ok {
			full[k] = x
		}
	}
	if c.el != nil && same(full, c.set) {
		return nil
	}
	el, err := c.def.make(full)
	if el == nil {
		return err
	}
	c.err = err // (a text with a mistake in it is kept, and the card says what is wrong)
	if c.el != nil {
		c.Close()
	}
	c.el, c.set = el, full
	c.in, c.out = nil, nil
	for _, p := range el.Pins() {
		port := graph.Port{Name: p.Name, Kind: graph.Pin, Bits: p.Bits}
		if p.Right {
			c.out = append(c.out, port)
		} else {
			c.in = append(c.in, port)
		}
	}
	c.in = append(c.in, c.def.vals...)
	return nil
}

func (c *component) Configure(s settings) error {
	was := c.el
	err := c.build(s)
	if c.el != was && c.ctx.PortsChanged != nil {
		c.ctx.PortsChanged()
	}
	return err
}

func (d *def) start(name string) string {
	if v, ok := starts[d.name+"."+name]; ok {
		return v
	}
	return starts[name]
}

func same(a, b settings) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}
func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// num reads a number setting, kept within what the menus offer.
func num(s settings, name string, lo, hi int) int {
	n, err := strconv.Atoi(s[name])
	if err != nil {
		return lo
	}
	return min(max(n, lo), hi)
}

func menu(name, label string, opts ...string) graph.Choice {
	return graph.Choice{Name: name, Label: label, Options: opts}
}

var (
	bits     = menu("bits", "bits", "1", "2", "3", "4", "5", "6", "7", "8", "12", "16", "24", "32")
	busBits  = menu("bits", "bits", "2", "3", "4", "5", "6", "7", "8", "12", "16", "24", "32")
	inputs   = menu("inputs", "inputs", "2", "3", "4", "5", "6", "7", "8")
	addrBits = menu("addr", "address bits", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15", "16")
)

// starts: what menus begin with; "part.setting" for one part.
var starts = settings{
	"bits": "1", "inputs": "2", "addr": "8", "each": "1", "language": "hex", "side": "64",
	"counter.bits": "4", "register.bits": "8", "shift.bits": "8", "adder.bits": "4", "compare.bits": "4", "alu.bits": "8",
	"hexdisplay.bits": "4", "split.bits": "8", "join.bits": "8", "decoder.bits": "2", "ram.bits": "8", "rom.bits": "8",
}

// v makes a value: name, unit, start, range (logarithmic if it spans a
// lot).
func v(name, unit string, start, lo, hi float32) graph.Port {
	return graph.Port{Name: name, Kind: graph.Val, Unit: unit, Default: start, Min: lo, Max: hi, Log: lo > 0 && hi/lo > 200}
}
func pick(name string, opts ...string) graph.Port {
	return graph.Port{Name: name, Kind: graph.Val, Max: float32(len(opts) - 1), Options: opts}
}
func play(p graph.Port) graph.Port { p.Play = true; return p }

var delay = v("delay", "s", 10e-9, 1e-9, 1e-3)

func el(e circuit.Element) (circuit.Element, error) { return e, nil }

func gate(name, title, doc, op string) def {
	d := def{name: name, title: title, cat: "Logic gates", doc: doc, vals: []graph.Port{delay},
		make: func(s settings) (circuit.Element, error) {
			return el(circuit.NewGate(op, num(s, "inputs", 1, 8), num(s, "bits", 1, 32)))
		}, choices: []graph.Choice{inputs, bits}}
	if op == "not" || op == "buf" {
		d.choices = []graph.Choice{bits}
	}
	return d
}

func flip(name, title, doc, kind string) def {
	return def{name: name, title: title, cat: "Flip-flops & registers", doc: doc, vals: []graph.Port{delay},
		make: func(settings) (circuit.Element, error) { return el(circuit.NewFlip(kind)) }}
}

func one(f func() circuit.Element) func(settings) (circuit.Element, error) {
	return func(settings) (circuit.Element, error) { return f(), nil }
}

// maxVolts is the most any source gives: what a lab supply has. The
// highest a shipped circuit needs is 12 V. (Several in a row, or a coil
// switched off, can still give more.)
const maxVolts = 30

func catalogue() []def {
	return []def{
		// ---- power
		{name: "battery", title: "Battery", cat: "Power & signals", doc: "A steady voltage between its two ends.",
			vals: []graph.Port{v("volts", "V", 9, 0, maxVolts), v("inner", "Ω", 0.5, 0.001, 1000)}, make: one(func() circuit.Element { return circuit.NewBattery() })},
		{name: "supply", title: "Supply", cat: "Power & signals", doc: "A steady voltage against ground, with one pin.",
			vals: []graph.Port{v("volts", "V", 5, -maxVolts, maxVolts)}, make: one(func() circuit.Element { return circuit.NewSupply() })},
		{name: "ground", title: "Ground", cat: "Power & signals", doc: "0 volts: what all other voltages are measured against.",
			make: one(func() circuit.Element { return circuit.NewGround() })},
		{name: "generator", title: "Signal generator", cat: "Power & signals", doc: "Sine, square, triangle, saw or pulses.",
			vals: []graph.Port{pick("wave", "sine", "square", "triangle", "saw", "pulse"), v("hertz", "Hz", 1000, 0.001, 1e9), v("volts", "V", 1, 0, maxVolts),
				v("offset", "V", 0, -maxVolts, maxVolts), v("duty", "", 0.5, 0.01, 0.99), v("inner", "Ω", 50, 0.001, 1e6)}, make: one(func() circuit.Element { return circuit.NewGenerator() })},
		{name: "current", title: "Current source", cat: "Power & signals", doc: "Pushes a steady current, whatever the voltage.",
			vals: []graph.Port{v("amps", "A", 0.01, -1, 1)}, make: one(func() circuit.Element { return circuit.NewCurrentSource() })},
		// ---- passive
		{name: "resistor", title: "Resistor", cat: "Basic parts", doc: "Slows the current: volts = ohms × amperes.",
			vals: []graph.Port{v("ohms", "Ω", 1000, 0.1, 1e9), v("watts", "W", 0.25, 0.05, 100)}, make: one(func() circuit.Element { return circuit.NewResistor() })},
		{name: "pot", title: "Potentiometer", cat: "Basic parts", doc: "A resistor with a sliding tap: a volume knob.", ui: "pot",
			vals: []graph.Port{v("ohms", "Ω", 10000, 10, 1e7), play(v("position", "", 0.5, 0, 1))}, make: one(func() circuit.Element { return circuit.NewPot() })},
		{name: "capacitor", title: "Capacitor", cat: "Basic parts", doc: "Stores charge: the electrical spring.",
			vals: []graph.Port{v("farads", "F", 1e-6, 1e-15, 1), v("start", "V", 0, -maxVolts, maxVolts)}, make: one(func() circuit.Element { return circuit.NewCapacitor() })},
		{name: "inductor", title: "Coil", cat: "Basic parts", doc: "Keeps its current going: the electrical mass.",
			vals: []graph.Port{v("henries", "H", 1e-3, 1e-9, 1e5), v("ohms", "Ω", 0.1, 0, 1e5)}, make: one(func() circuit.Element { return circuit.NewInductor() })},
		{name: "transformer", title: "Transformer", cat: "Basic parts", doc: "Two coils that share their magnetic field: changes AC voltages.",
			vals: []graph.Port{v("henries", "H", 1, 1e-9, 1000), v("ratio", "", 0.1, 0.001, 1000), v("coupling", "", 0.999, 0, 0.99999)}, make: one(func() circuit.Element { return circuit.NewTransformer() })},
		{name: "crystal", title: "Quartz crystal", cat: "Basic parts", doc: "A tiny tuning fork of quartz: the most exact cheap rhythm there is.", ui: "crystal",
			vals: []graph.Port{v("hertz", "Hz", 32768, 1000, 1e8), v("quality", "", 20000, 10, 1e6), v("motion", "F", 3e-15, 1e-17, 1e-12), v("plates", "F", 1.5e-12, 1e-15, 1e-10)},
			make: one(func() circuit.Element { return circuit.NewCrystal() })},
		{name: "lamp", title: "Light bulb", cat: "Basic parts", doc: "A filament that glows by its heat.", ui: "lamp",
			vals: []graph.Port{v("volts", "V", 6, 0.5, maxVolts), v("watts", "W", 0.6, 0.01, 1000)}, make: one(func() circuit.Element { return circuit.NewLamp() })},
		// ---- switches
		{name: "switch", title: "Switch", cat: "Switches", doc: "Joins two wires or parts them. Click it.", ui: "switch",
			vals: []graph.Port{play(pick("closed", "open", "closed"))}, make: one(func() circuit.Element { return circuit.NewSwitch() })},
		{name: "button", title: "Push button", cat: "Switches", doc: "Joins two wires while you hold it.", ui: "push",
			vals: []graph.Port{play(pick("pressed", "no", "yes"))}, make: one(func() circuit.Element { return circuit.NewSwitch() })},
		{name: "changeover", title: "Two-way switch", cat: "Switches", doc: "Connects one wire to either of two others.", ui: "switch",
			vals: []graph.Port{play(pick("to", "down", "up"))}, make: one(func() circuit.Element { return circuit.NewChangeover() })},
		{name: "relay", title: "Relay", cat: "Switches", doc: "A switch pulled over by an electromagnet.",
			vals: []graph.Port{v("ohms", "Ω", 100, 1, 1e5), v("pull in", "A", 0.02, 1e-4, 10)}, make: one(func() circuit.Element { return circuit.NewRelay() })},
		// ---- semiconductors
		{name: "diode", title: "Diode", cat: "Semiconductors", doc: "A one-way street for current.", make: one(func() circuit.Element { return circuit.NewDiode() })},
		{name: "led", title: "LED", cat: "Semiconductors", doc: "A diode that shines.", ui: "led",
			vals: []graph.Port{pick("colour", "red", "yellow", "green", "blue", "white")}, make: one(func() circuit.Element { return circuit.NewLED() })},
		{name: "zener", title: "Zener diode", cat: "Semiconductors", doc: "Conducts backwards at an exact voltage: a simple reference.",
			vals: []graph.Port{v("volts", "V", 5.1, 1.8, maxVolts)}, make: one(func() circuit.Element { return circuit.NewZener() })},
		{name: "npn", title: "Transistor NPN", cat: "Semiconductors", doc: "A small base current controls a large one: amplifier and switch.",
			vals: []graph.Port{v("beta", "", 200, 5, 1000)}, make: one(func() circuit.Element { return circuit.NewBJT(false) })},
		{name: "pnp", title: "Transistor PNP", cat: "Semiconductors", doc: "The NPN's mirror image, for the plus side.",
			vals: []graph.Port{v("beta", "", 200, 5, 1000)}, make: one(func() circuit.Element { return circuit.NewBJT(true) })},
		{name: "nmos", title: "MOSFET N", cat: "Semiconductors", doc: "A switch opened by voltage alone: what all chips are made of.",
			vals: mos(), make: one(func() circuit.Element { return circuit.NewMOSFET(false) })},
		{name: "pmos", title: "MOSFET P", cat: "Semiconductors", doc: "The N type's mirror image: conducts when its gate is low.",
			vals: mos(), make: one(func() circuit.Element { return circuit.NewMOSFET(true) })},
		// ---- analog chips
		{name: "opamp", title: "Op-amp", cat: "Analog chips", doc: "Amplifies the difference of two voltages enormously.",
			vals: []graph.Port{v("supply +", "V", 9, 1, maxVolts), v("supply -", "V", -9, -maxVolts, 0), v("bandwidth", "Hz", 3e6, 1000, 1e9), v("slew", "V/µs", 13, 0.01, 10000)}, make: one(func() circuit.Element { return circuit.NewOpAmp() })},
		{name: "comparator", title: "Comparator", cat: "Analog chips", doc: "Says which of two voltages is higher.",
			vals: []graph.Port{v("volts", "V", 5, 1, maxVolts), v("dead band", "V", 0.01, 0.0001, 10)}, make: one(func() circuit.Element { return circuit.NewComparator() })},
		{name: "multiplier", title: "Multiplier", cat: "Analog chips", doc: "Multiplies two voltages: X × Y / 10 V (AD633).",
			vals: []graph.Port{v("unit", "V", 10, 0.001, 1000), v("limit", "V", 11, 0.1, maxVolts), v("bandwidth", "Hz", 1e6, 10, 1e9)}, make: one(func() circuit.Element { return circuit.NewMultiplier() })},
		{name: "analogswitch", title: "Electronic switch", cat: "Analog chips", doc: "A switch that a voltage closes instead of a finger (DG212, 4066).",
			vals: []graph.Port{v("ohms", "Ω", 85, 0.01, 1e6), v("threshold", "V", 2, -100, 100), pick("closed", "when 1", "when 0")}, make: one(func() circuit.Element { return circuit.NewAnalogSwitch() })},
		{name: "timer555", title: "Timer 555", cat: "Analog chips", doc: "Blinks, beeps and times: the most made chip ever.", make: one(func() circuit.Element { return circuit.NewTimer555() })},
		// ---- things that move and sound
		{name: "speaker", title: "Loudspeaker", cat: "Sound & motion", doc: "Lets you hear the voltage across it.", ui: "speaker",
			vals: []graph.Port{v("ohms", "Ω", 8, 1, 1e5), play(v("volume", "", 0.1, 0, 1))}, make: one(func() circuit.Element { return circuit.NewSpeaker() })},
		{name: "watchmotor", title: "Watch motor", cat: "Sound & motion", doc: "The stepping motor and hands of a quartz watch: one second per pulse.", ui: "watch",
			vals: []graph.Port{v("ohms", "Ω", 2000, 10, 1e5), v("start", "h", 10.15, 0, 12)}, make: one(func() circuit.Element { return circuit.NewWatchMotor() })},
		// ---- meters
		{name: "voltmeter", title: "Voltmeter", cat: "Measuring", doc: "The voltage between two points (nothing on −: against ground).", ui: "volt", make: one(func() circuit.Element { return circuit.NewVoltmeter() })},
		{name: "ammeter", title: "Ammeter", cat: "Measuring", doc: "The current through it: put it into the line.", ui: "amp", make: one(func() circuit.Element { return circuit.NewAmmeter() })},
		{name: "scope", title: "Oscilloscope", cat: "Measuring", doc: "Draws up to four voltages over time.", ui: "scope",
			vals: []graph.Port{v("time/div", "s", 1e-3, 1e-9, 100), v("level", "V", 0.5, -100, 100), pick("trigger", "on A", "rolling")}, make: one(func() circuit.Element { return circuit.NewScope() })},
		{name: "xyscope", title: "X-Y scope", cat: "Measuring", doc: "Draws one voltage against another: figures, curves and strange attractors.", ui: "xyscope",
			vals: []graph.Port{v("glow", "s", 0.05, 1e-9, 1e6), v("level", "V", 1, -100, 100), pick("draw", "a line", "dots when Z rises")}, make: one(func() circuit.Element { return circuit.NewXYScope() })},
		// ---- gates
		gate("not", "NOT", "Turns 1 into 0 and 0 into 1.", "not"),
		gate("and", "AND", "1 only if all inputs are 1.", "and"),
		gate("or", "OR", "1 if any input is 1.", "or"),
		gate("nand", "NAND", "0 only if all inputs are 1. Everything digital can be built from it.", "nand"),
		gate("nor", "NOR", "1 only if no input is 1.", "nor"),
		gate("xor", "XOR", "1 if the inputs differ (an odd number of 1s).", "xor"),
		gate("xnor", "XNOR", "1 if the inputs are the same.", "xnor"),
		gate("buffer", "Buffer", "Passes its input on, with fresh strength (and a delay).", "buf"),
		{name: "tristate", title: "Three-state buffer", cat: "Logic gates", doc: "Drives the wire only while enabled: how many chips share one bus.", vals: []graph.Port{delay}, choices: []graph.Choice{bits},
			make: func(s settings) (circuit.Element, error) { return el(circuit.NewTriState(num(s, "bits", 1, 32))) }},
		// ---- digital in and out
		{name: "clock", title: "Clock", cat: "Digital in & out", doc: "An exact square wave: the heartbeat of digital circuits.", ui: "clock",
			vals: []graph.Port{v("hertz", "Hz", 1, 0.001, 1e9), v("duty", "", 0.5, 0.01, 0.99), play(graph.Port{Name: "run", Kind: graph.Val, Max: 1, Default: 1, Options: []string{"stopped", "running"}})},
			make: one(func() circuit.Element { return circuit.NewClockGen() })},
		{name: "input", title: "Digital input", cat: "Digital in & out", doc: "A 0 or 1 you click (or a number, with more bits).", ui: "bits",
			vals: []graph.Port{play(graph.Port{Name: "value", Kind: graph.Val, Max: 4294967295})}, choices: []graph.Choice{bits},
			make: func(s settings) (circuit.Element, error) { return el(circuit.NewLogicIn(num(s, "bits", 1, 32))) }},
		{name: "key", title: "Digital button", cat: "Digital in & out", doc: "1 while you hold it.", ui: "push",
			vals: []graph.Port{play(pick("pressed", "0", "1"))}, make: one(func() circuit.Element { return circuit.NewLogicIn(1) })},
		{name: "gamepad", title: "Game pad", cat: "Digital in & out", doc: "Eight keys for one or two players: 1 as long as a key is held.", ui: "pad",
			vals: []graph.Port{play(graph.Port{Name: "value", Kind: graph.Val, Max: 255})}, make: one(func() circuit.Element { return circuit.NewLogicIn(8) })},
		{name: "hexdisplay", title: "Number display", cat: "Digital in & out", doc: "Shows the number on its input: binary lamps, hexadecimal and decimal.", ui: "number", choices: []graph.Choice{bits},
			make: func(s settings) (circuit.Element, error) { return el(circuit.NewDisplay(num(s, "bits", 1, 32))) }},
		{name: "seven", title: "7-segment digit", cat: "Digital in & out", doc: "Seven bars that make a digit, one input each.", ui: "seven", make: one(func() circuit.Element { return circuit.NewSeven() })},
		{name: "sevendecoder", title: "7-segment decoder", cat: "Digital in & out", doc: "Turns a 4-bit number into the bars of a digit.", vals: []graph.Port{delay}, make: one(func() circuit.Element { return circuit.NewSevenDecoder() })},
		{name: "pullup", title: "Pull-up", cat: "Digital in & out", doc: "Holds a wire at 1 while nothing else drives it.", choices: []graph.Choice{bits},
			make: func(s settings) (circuit.Element, error) { return el(circuit.NewPullUp(true, num(s, "bits", 1, 32))) }},
		{name: "pulldown", title: "Pull-down", cat: "Digital in & out", doc: "Holds a wire at 0 while nothing else drives it.", choices: []graph.Choice{bits},
			make: func(s settings) (circuit.Element, error) { return el(circuit.NewPullUp(false, num(s, "bits", 1, 32))) }},
		// ---- memory of single bits, registers
		flip("srlatch", "SR latch", "Remembers which of its two inputs was 1 last.", "sr"),
		flip("dlatch", "D latch", "Follows its input while enabled, else remembers.", "dlatch"),
		flip("dff", "D flip-flop", "Takes over its input at the moment the clock rises.", "dff"),
		flip("tff", "T flip-flop", "Changes over at every clock: halves a frequency.", "tff"),
		flip("jkff", "JK flip-flop", "Sets, resets or changes over at the clock.", "jk"),
		{name: "register", title: "Register", cat: "Flip-flops & registers", doc: "Keeps a number until told to take a new one.", ui: "holds", vals: []graph.Port{delay}, choices: []graph.Choice{bits},
			make: func(s settings) (circuit.Element, error) { return el(circuit.NewRegister(num(s, "bits", 1, 32))) }},
		{name: "counter", title: "Counter", cat: "Flip-flops & registers", doc: "Counts clock pulses, up or down.", ui: "holds",
			vals: []graph.Port{delay, v("modulo", "", 0, 0, 65536)}, choices: []graph.Choice{bits},
			make: func(s settings) (circuit.Element, error) { return el(circuit.NewCounter(num(s, "bits", 1, 32))) }},
		{name: "shift", title: "Shift register", cat: "Flip-flops & registers", doc: "Passes bits along by one place per clock.", ui: "holds", vals: []graph.Port{delay}, choices: []graph.Choice{busBits},
			make: func(s settings) (circuit.Element, error) { return el(circuit.NewShiftRegister(num(s, "bits", 2, 32))) }},
		// ---- choosing and computing
		{name: "mux", title: "Multiplexer", cat: "Choosing & computing", doc: "Passes on the input whose number is at sel.", vals: []graph.Port{delay}, choices: []graph.Choice{menu("inputs", "inputs", "2", "4", "8", "16"), bits},
			make: func(s settings) (circuit.Element, error) {
				return el(circuit.NewMux(num(s, "inputs", 2, 16), num(s, "bits", 1, 32)))
			}},
		{name: "decoder", title: "Decoder", cat: "Choosing & computing", doc: "Turns on the one output whose number is at its input.", vals: []graph.Port{delay}, choices: []graph.Choice{menu("bits", "bits", "1", "2", "3", "4")},
			make: func(s settings) (circuit.Element, error) { return el(circuit.NewDecoder(num(s, "bits", 1, 4))) }},
		{name: "adder", title: "Adder", cat: "Choosing & computing", doc: "Adds two binary numbers.", vals: []graph.Port{delay}, choices: []graph.Choice{bits},
			make: func(s settings) (circuit.Element, error) { return el(circuit.NewAdder(num(s, "bits", 1, 32))) }},
		{name: "compare", title: "Number comparator", cat: "Choosing & computing", doc: "Says whether a is less than, equal to or more than b.", vals: []graph.Port{delay}, choices: []graph.Choice{bits},
			make: func(s settings) (circuit.Element, error) { return el(circuit.NewCompare(num(s, "bits", 1, 32))) }},
		{name: "alu", title: "ALU", cat: "Choosing & computing", doc: "Adds, subtracts, AND, OR, XOR, shifts: the calculating part of a processor.", ui: "aluop", vals: []graph.Port{delay}, choices: []graph.Choice{busBits},
			make: func(s settings) (circuit.Element, error) { return el(circuit.NewALU(num(s, "bits", 2, 32))) }},
		// ---- computers
		{name: "ram", title: "RAM", cat: "Computers", doc: "Memory to read and write.", ui: "memory", vals: []graph.Port{memDelay}, choices: []graph.Choice{addrBits, menu("bits", "bits", "1", "4", "8", "16", "32")},
			make: func(s settings) (circuit.Element, error) {
				return el(circuit.NewMemory(num(s, "addr", 1, 16), num(s, "bits", 1, 32), false, nil))
			}},
		{name: "rom", title: "ROM", cat: "Computers", doc: "Memory that is only read: a program or a table you type in.", ui: "memory", vals: []graph.Port{memDelay},
			choices: []graph.Choice{addrBits, menu("bits", "bits", "1", "4", "8", "12", "16", "24", "32"), menu("language", "text is", "hex", "6502")},
			texts:   settings{"text": "00 01 02 03"},
			make: func(s settings) (circuit.Element, error) {
				addr, w := num(s, "addr", 1, 16), num(s, "bits", 1, 32)
				var data []uint32
				var err error
				if s["language"] == "6502" {
					data, err = circuit.Assemble(s["text"], addr)
				} else if data, err = circuit.ParseWords(s["text"]); err == nil && len(data) > 1<<addr {
					err = fmt.Errorf("%d words, but %d address bits reach only %d", len(data), addr, 1<<addr)
				}
				if err != nil {
					data = nil // (an empty ROM until the text is right)
				}
				return circuit.NewMemory(addr, w, true, data), err
			}},
		{name: "cpu6502", title: "6502 processor", cat: "Computers", doc: "The processor of the Apple II, Commodore 64 and NES, exact to the clock cycle.", ui: "cpu", vals: []graph.Port{v("delay", "s", 20e-9, 1e-9, 1e-3)},
			make: one(func() circuit.Element { return circuit.NewCPU6502() })},
		{name: "terminal", title: "Terminal", cat: "Computers", doc: "A screen and keyboard for a computer's bus.", ui: "terminal", vals: []graph.Port{memDelay}, make: one(func() circuit.Element { return circuit.NewTerminal() })},
		{name: "video", title: "Screen with video RAM", cat: "Computers", doc: "A colour picture that is a memory: one byte per pixel.", ui: "video", vals: []graph.Port{memDelay},
			choices: []graph.Choice{menu("side", "pixels per side", "32", "64", "128")},
			make:    func(s settings) (circuit.Element, error) { return el(circuit.NewVideo(num(s, "side", 32, 128))) }},
		{name: "picture", title: "RAM with a picture", cat: "Computers", doc: "A home computer's main memory, and the text and graphics it shows on the television.", ui: "video", vals: []graph.Port{memDelay},
			make: one(func() circuit.Element { return circuit.NewPicture() })},
		{name: "tv", title: "Television", cat: "Computers", doc: "A beam that runs over the screen line by line: you make the picture.", ui: "video", make: one(func() circuit.Element { return circuit.NewTV() })},
		{name: "keyboard", title: "Keyboard", cat: "Computers", doc: "Sends the code of each key you type.", ui: "keys", make: one(func() circuit.Element { return circuit.NewKeyboard() })},
		// ---- wiring
		{name: graph.JunctionType, title: "Junction", cat: "Wiring", doc: "Joins every wire that meets here.", ui: "dot", choices: []graph.Choice{bits},
			make: func(s settings) (circuit.Element, error) { return el(circuit.NewJunction(num(s, "bits", 1, 32))) }},
		{name: "label", title: "Net label", cat: "Wiring", doc: "All labels with the same name are one wire.", ui: "netname", choices: []graph.Choice{bits}, texts: settings{"name": "A"},
			make: func(s settings) (circuit.Element, error) {
				return el(circuit.NewLabel(s["name"], num(s, "bits", 1, 32)))
			}},
		{name: "split", title: "Splitter", cat: "Wiring", doc: "Takes a bus apart into its single wires.", choices: []graph.Choice{busBits, menu("each", "per pin", "1", "2", "4", "8", "16")},
			make: func(s settings) (circuit.Element, error) {
				return el(circuit.NewSplitter(num(s, "bits", 2, 32), num(s, "each", 1, 16), false))
			}},
		{name: "join", title: "Joiner", cat: "Wiring", doc: "Bundles single wires into a bus.", choices: []graph.Choice{busBits, menu("each", "per pin", "1", "2", "4", "8", "16")},
			make: func(s settings) (circuit.Element, error) {
				return el(circuit.NewSplitter(num(s, "bits", 2, 32), num(s, "each", 1, 16), true))
			}},
	}
}

var memDelay = v("delay", "s", 100e-9, 1e-9, 1e-3)

func mos() []graph.Port {
	return []graph.Port{v("threshold", "V", 1.5, 0.1, 10), v("gain", "A/V²", 0.05, 1e-7, 100), v("gate", "F", 2e-11, 1e-17, 1e-7)}
}

// noteCard is text on the canvas.
type noteCard struct{}

func (noteCard) Ports() (in, out []graph.Port) { return nil, nil }

func init() {
	list := catalogue()
	for i := range list {
		d := &list[i]
		ui := d.ui
		if ui == "" {
			ui = "symbol"
		}
		defaults, names := settings{}, []string{}
		for _, c := range d.choices {
			defaults[c.Name] = d.start(c.Name)
			names = append(names, c.Name)
		}
		for k, v := range d.texts {
			defaults[k] = v
			names = append(names, k)
		}
		graph.Register(graph.TypeInfo{Name: d.name, Title: d.title, Category: d.cat, Doc: d.doc, UI: ui, Settings: names, Choices: d.choices, Defaults: defaults,
			New: func(ctx *graph.Ctx) (graph.Node, error) {
				c := &component{def: d, ctx: ctx}
				if err := c.build(nil); err != nil {
					return nil, err
				}
				return c, nil
			}})
	}
	graph.Register(graph.TypeInfo{Name: "note", Title: "Note", Category: "Wiring", Doc: "A card that is only text.", UI: "note",
		New: func(*graph.Ctx) (graph.Node, error) { return noteCard{}, nil }})
	loadHelp()
}
