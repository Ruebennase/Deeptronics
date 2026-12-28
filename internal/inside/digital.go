package inside

import (
	"fmt"
	"math/bits"
	"strconv"

	"github.com/Ruebennase/Deeptronics/internal/circuit"
	"github.com/Ruebennase/Deeptronics/internal/graph"
)

var plans map[string]opener

func init() { // (here, not above: the plans name each other)
	plans = map[string]opener{
		// ---- gates
		"not": {build: gatePlan, note: `
Two transistors, one always open, the other shut. in = 1 opens the lower one: the output is pulled down to 0. in = 0 opens the upper one: it is pulled up to 1.

Because one of them is always shut, no current flows while nothing changes. This pair (CMOS) is what nearly every chip is made of.`},
		"nand": {build: gatePlan, note: `
Below, the transistors stand in a row: only if all inputs are 1 is the way down to 0 open. Above they stand side by side: one input at 0 is enough to pull the output up to 1.

NAND is the cheapest gate to make. AND needs one more pair behind it.`},
		"nor": {build: gatePlan, note: `
The NAND turned upside down: below side by side, so any 1 pulls the output down to 0; above in a row, so it goes up to 1 only if all inputs are 0.`},
		"and":    {build: gatePlan, note: "A NAND and a NOT behind it. Transistors turn things round by nature, so the gate that doesn't is the one that costs more."},
		"or":     {build: gatePlan, note: "A NOR and a NOT behind it."},
		"xor":    {build: gatePlan, note: "Four NANDs. The first says \"not both\"; the next two each pass on one input only if the other isn't 1 as well; the last puts them together."},
		"xnor":   {build: gatePlan, note: "An XOR and a NOT behind it: 1 if the inputs are the same."},
		"buffer": {build: gatePlan, note: "Two NOTs in a row: turned round twice is as before, but with fresh strength."},
		"tristate": {build: tristate, note: `
An output pair like in a NOT, but the two transistors have their own gates in front. With en = 1 they take turns as usual. With en = 0 both are shut, and the wire is left alone, so others can use it.`},

		// ---- memory
		"srlatch": {build: srlatch, note: `
Two NORs, each listening to the other: a ring that holds itself. s = 1 tips it one way, r = 1 the other, and with both at 0 it stays as it is. That is all it takes to remember.

One difference to the simple part: with s and r both 1, both outputs are 0 here.`},
		"dlatch": {build: dlatch, note: `
The two NANDs on the right are a ring that remembers. The two on the left are its door: with en = 1 they pass on d, with en = 0 they hold still and the ring keeps what it has.`},
		"dff": {build: dff, note: `
Six NANDs, as in the chip 7474. Four of them watch for the moment when the clock rises: what d is just then decides which of the two lines falls, and from then on d can change as it likes. The last two are the ring that remembers.

The gates on the left are for set and clr, which act at once.`},
		"tff": {build: func(p *plan) {
			p.speed(2)
			p.gate("xor", "next", "t", "q")
			p.add("dff", "", "d=next clk=clk set=set clr=clr q=q nq=nq", 0)
		}, ones: "t", note: "A D flip-flop that is given its own output back, turned round by the XOR if t = 1. So it changes over at every clock."},
		"jkff": {build: func(p *plan) {
			p.speed(3)
			p.gate("and", "on", "j", "nq")
			p.gate("not", "nk", "k")
			p.gate("and", "stay", "nk", "q")
			p.gate("or", "next", "on", "stay")
			p.add("dff", "", "d=next clk=clk clr=clr q=q nq=nq", 0)
		}, note: "A D flip-flop with gates that work out its next state: it becomes 1 if it is 0 and j says so, and stays 1 unless k says otherwise."},
		"register": {build: func(p *plan) {
			n := p.bits
			p.speed(3)
			p.choose("new or old", "load", "held", "d", "next", n)
			p.memory("next", "held", "clk", "clr", n)
			p.addWith("tristate", "", "a=held en=oe y=q", set{"bits": strconv.Itoa(n)}, nil)
		}, ones: "load oe", note: `
One flip-flop for each bit, all on the same clock. The multiplexer in front decides what they take next: the new number (load = 1) or their own old one again. So they "keep" by writing the same down once more at every clock.`},
		"counter": {build: counter, ones: "en", note: `
One flip-flop for each bit. A bit changes over when all bits below it are 1 (as 9 → 10 changes the tens only after the last 9): that is what the chain of ANDs finds out, and the XORs do the changing. Counting down, "all below are 0" counts instead.

The multiplexer takes d instead when load = 1.`},
		"shift": {build: func(p *plan) {
			n := p.bits
			p.speed(4)
			p.split("q", n)
			c := "bus=moved 0=ser"
			for i := 1; i < n; i++ {
				c += fmt.Sprintf(" %d=%s", i, bit("q", i-1, n))
			}
			p.addWith("join", "one place up", c, set{"bits": strconv.Itoa(n), "each": "1"}, nil)
			p.choose("move?", "en", "q", "moved", "step", n)
			p.choose("load?", "load", "step", "d", "next", n)
			p.memory("next", "q", "clk", "clr", n)
			p.add("junction", "", "a="+bit("q", n-1, n)+" b=out", 1)
		}, ones: "en", note: "A row of flip-flops, each taking over from its neighbour: the wires between splitter and joiner are simply shifted by one place."},

		// ---- choosing and computing
		"mux": {build: mux, note: "A set of points like on a railway: sel opens the way for one input and shuts it for the others."},
		"decoder": {build: func(p *plan) {
			n := p.bits
			p.speed(2)
			p.split("a", n)
			for i := 0; i < n; i++ {
				p.gate("not", fmt.Sprint("n", i), bit("a", i, n))
			}
			for k := 0; k < 1<<n; k++ {
				in := []string{"en"}
				for i := 0; i < n; i++ {
					if k>>i&1 == 1 {
						in = append(in, bit("a", i, n))
					} else {
						in = append(in, fmt.Sprint("n", i))
					}
				}
				p.gate("and", fmt.Sprint("y", k), in...)
			}
		}, ones: "en", note: "One AND for each number. Each gets every bit either as it is or turned round, so that all its inputs are 1 for exactly one number."},
		"sevendecoder": {build: func(p *plan) {
			p.speed(3)
			c := "a=n"
			for k := 0; k < 16; k++ {
				c += fmt.Sprintf(" y%d=is%X", k, k)
			}
			p.addWith("decoder", "which digit?", c, set{"bits": "4"}, nil)
			for i, name := range []string{"a", "b", "c", "d", "e", "f", "g"} {
				var dark []string
				for k := 0; k < 16; k++ {
					if circuit.Segments(k)>>i&1 == 0 {
						dark = append(dark, fmt.Sprintf("is%X", k))
					}
				}
				p.gate("nor", name, dark...)
			}
		}, note: "First: which digit is it? Then one NOR for each bar, wired to the digits for which it stays dark."},
		"adder": {build: adder, note: `
As on paper: digit by digit from the right, each with the carry of the one before.

The carry has to run through all places one after the other. That takes time, and it is what limits the speed of simple adders.`},
		"compare": {build: compare, note: "Like comparing two words in a dictionary: the first place from the left where they differ decides. Everything further right only counts as long as all before was equal."},
		"alu": {build: alu, note: `
Everything is worked out at the same time: sum, AND, OR, XOR, shifted. The multiplexer picks the one result that op asks for, the others are thrown away.

Subtracting is adding: b turned round (the XOR) plus 1 is −b.`},
		"ram": {build: ram, ones: "cs rw clk", can: func(nd graph.NodeDoc) string {
			a, _ := strconv.Atoi(nd.Settings["addr"])
			b, _ := strconv.Atoi(nd.Settings["bits"])
			if a > 4 || b<<a > 64 {
				return fmt.Sprintf("this RAM has %d memory cells: that is too many to draw. Set it to at most 64 (for example 4 address bits and 4 bits)", b<<a)
			}
			return ""
		}, note: "One latch for each bit. The decoder turns the address into one wire per word. Writing opens the doors of that word only; reading picks its outputs with the multiplexer."},

		// ---- analog chips (analog.go)
		"timer555": {build: timer555, note: `
Three equal resistors cut the supply into thirds. One comparator watches whether thres climbs above ⅔, the other whether trig falls below ⅓. Between them they push a latch to and fro. The latch drives the output and, through the transistor, empties the capacitor outside.`},
		"opamp": {build: opamp, note: `
Two equal transistors share one current. The slightest difference between + and − shifts it to one side. The pair below turns that into a voltage, the next transistor amplifies it again, and the last two give it strength.

The small capacitor makes it slow on purpose, so that it doesn't start to swing by itself.

Unlike the simple part, it reaches only to about 1 V from its supply and is off by a tiny bit.`},
		"comparator": {build: comparator, note: `
The same start as in an op-amp: two transistors share one current, and the higher input takes it all. No capacitor slows it, and the transistors behind it only know open and shut.

It has a supply of ±15 V of its own (as the chip LM311 has) and no dead band.`},
	}
}

// each opens a part of several bits into one per bit.
func (p *plan) each(typ string, in []string, inputs int) {
	n := p.bits
	for _, bus := range in {
		p.split(bus, n)
	}
	for i := 0; i < n; i++ {
		var ins []string
		for _, bus := range in {
			ins = append(ins, bit(bus, i, n))
		}
		p.gate(typ, bit("y", i, n), ins...)
	}
	p.join("y", n)
}

func gatePlan(p *plan) {
	k := 1
	if t := p.part.Type; t != "not" && t != "buffer" {
		k, _ = strconv.Atoi(p.part.Settings["inputs"])
		k = min(max(k, 2), 8)
	}
	var in []string
	for i := 0; i < k; i++ {
		in = append(in, string(rune('a'+i)))
	}
	if p.bits > 1 {
		p.speed(1)
		p.doc.Nodes[0].Note = "The same gate once for each bit of the bus. They know nothing of each other."
		p.each(p.part.Type, in, k)
		return
	}
	p.speed(2)
	switch p.part.Type {
	case "not", "nand", "nor":
		p.plus("+")
		p.ground("0")
		row, side, from, to := p.nmos, p.pmos, "0", "+" // nand: a row below, side by side above
		if p.part.Type == "nor" {
			row, side, from, to = p.pmos, p.nmos, "+", "0"
		}
		for i, a := range in {
			side("", a, "y", to)
			up, down := fmt.Sprint("m", i), fmt.Sprint("m", i+1)
			if i == 0 {
				up = "y"
			}
			if i == k-1 {
				down = from
			}
			row("", a, up, down)
		}
	case "and":
		p.gate("nand", "notall", in...)
	case "or":
		p.gate("nor", "none", in...)
	case "xnor":
		p.gate("xor", "differ", in...)
	case "buffer":
		p.gate("not", "turned", "a")
		p.gate("not", "y", "turned")
	case "xor":
		if k > 2 {
			p.speed(float64(k - 1))
			p.doc.Nodes[0].Note = "XORs in a chain: each input that is 1 changes the answer over once more. So it is 1 if an odd number of inputs is 1."
			was := "a"
			for i := 1; i < k; i++ {
				out := fmt.Sprint("x", i)
				if i == k-1 {
					out = "y"
				}
				p.gate("xor", out, was, in[i])
				was = out
			}
			return
		}
		p.speed(3)
		p.gate("nand", "notboth", "a", "b")
		p.gate("nand", "p", "a", "notboth")
		p.gate("nand", "q", "notboth", "b")
		p.gate("nand", "y", "p", "q")
	}
	if last := map[string]string{"and": "notall", "or": "none", "xnor": "differ"}[p.part.Type]; last != "" {
		p.gate("not", "y", last)
	}
}

func tristate(p *plan) {
	n := p.bits
	if n > 1 {
		p.speed(1)
		p.doc.Nodes[0].Note = "The same once for each bit of the bus, all with the same en."
		p.split("a", n)
		for i := 0; i < n; i++ {
			p.add("tristate", "", fmt.Sprintf("a=%s en=en y=%s", bit("a", i, n), bit("y", i, n)), 1)
		}
		p.join("y", n)
		return
	}
	p.speed(2)
	p.gate("not", "off", "en")
	p.gate("nand", "up", "a", "en")
	p.gate("nor", "down", "a", "off")
	p.plus("+")
	p.ground("0")
	p.pmos("pulls up", "up", "y", "+")
	p.nmos("pulls down", "down", "y", "0")
}

// The rings that remember fall to q = 0 when they are switched on: the
// gate of nq is a little faster than that of q, as the simple part begins with 0 too.
func srlatch(p *plan) {
	p.speed(1)
	p.gate("nor", "q", "r", "nq")
	p.quick("nor", "", "a=s b=q y=nq", 0.8)
}
func dlatch(p *plan) {
	p.speed(2)
	p.quick("nand", "", "a=d b=en y=ns", 0.5)
	p.quick("nand", "", "a=ns b=en y=nr", 0.5)
	p.gate("nand", "q", "ns", "nq")
	p.quick("nand", "", "a=q b=nr y=nq", 0.8)
}
func dff(p *plan) {
	p.speed(3)
	p.gate("not", "nclr", "clr")
	p.gate("nand", "nset", "set", "nclr") // (clr wins)
	p.gate("nand", "w1", "nset", "w4", "w2")
	p.gate("nand", "w2", "w1", "clk", "nclr")
	p.gate("nand", "w3", "w2", "clk", "w4")
	p.gate("nand", "w4", "w3", "d", "nclr")
	p.addWith("nand", "", "a=nset b=w2 c=nq y=q", set{"inputs": "3"}, val{"delay": p.delay * 1.3})
	p.gate("nand", "nq", "q", "w3", "nclr")
}

// memory: n flip-flops, from bus d to bus q.
func (p *plan) memory(d, q, clk, clr string, n int) {
	p.split(d, n)
	for i := 0; i < n; i++ {
		b := ""
		if n > 1 {
			b = fmt.Sprint("bit ", i)
		}
		p.add("dff", b, fmt.Sprintf("d=%s clk=%s clr=%s q=%s", bit(d, i, n), clk, clr, bit(q+"'", i, n)), 0)
	}
	if n == 1 {
		p.add("junction", "", "a="+q+"' b="+q, 1)
		return
	}
	c := "bus=" + q
	for i := 0; i < n; i++ {
		c += fmt.Sprintf(" %d=%s", i, bit(q+"'", i, n))
	}
	p.addWith("join", "", c, set{"bits": strconv.Itoa(n), "each": "1"}, nil)
}

func counter(p *plan) {
	n := p.bits
	p.speed(4)
	p.split("q", n)
	last := uint64(p.part.Params["modulo"] + 0.5)
	wraps := last > 0 && last < 1<<n
	// t0 = en; a bit changes if all below it are 1 (down: 0).
	t := "en"
	for i := 0; i < n; i++ {
		b := bit("q", i, n)
		p.gate("xor", bit("up", i, n), b, t)
		if i == n-1 && wraps {
			break // (there the comparator says when it is full)
		}
		next := fmt.Sprint("t", i+1)
		p.gate("xor", fmt.Sprint("full", i), b, "down")
		p.gate("and", next, t, fmt.Sprint("full", i))
		t = next
	}
	p.join("up", n)
	next := "up"
	if wraps {
		p.doc.Nodes[0].Note += fmt.Sprintf("\n\nIt counts only to %d: the comparator sees that it is there, and the multiplexers on the right send it back to 0.", last-1)
		p.number("last number", "top", uint32(last-1), n)
		p.number("0", "zero", 0, n)
		p.addWith("compare", "at the end?", "a=q b=top less=below", set{"bits": strconv.Itoa(n)}, nil)
		p.gate("not", "attop", "below")
		p.addWith("compare", "at 0?", "a=q b=zero equal=at0", set{"bits": strconv.Itoa(n)}, nil)
		p.choose("which end", "down", "attop", "at0", "end", 1)
		p.gate("and", "wrap", "end", "en")
		p.choose("start again at", "down", "zero", "top", "again", n)
		p.choose("start again?", "wrap", "up", "again", "count", n)
		p.add("junction", "", "a=wrap b=carry", 1)
		next = "count"
	} else {
		p.add("junction", "", "a="+t+" b=carry", 1)
	}
	p.choose("load?", "load", next, "d", "next", n)
	p.memory("next", "q", "clk", "clr", n)
}

func mux(p *plan) {
	k, _ := strconv.Atoi(p.part.Settings["inputs"])
	k = 1 << bits.Len(uint(max(k, 2)-1))
	n := p.bits
	sel := bits.Len(uint(k - 1))
	switch {
	case k > 2: // two of half the size, and one that chooses between them
		p.doc.Nodes[0].Note = "Two smaller ones and a third that chooses between them, like points behind points. The highest bit of sel sets the last one."
		p.speed(2)
		half := set{"inputs": strconv.Itoa(k / 2), "bits": strconv.Itoa(n)}
		p.split("sel", sel)
		low := bit("sel", 0, sel)
		if sel > 2 {
			c := "bus=low"
			for i := 0; i < sel-1; i++ {
				c += fmt.Sprintf(" %d=%s", i, bit("sel", i, sel))
			}
			p.addWith("join", "", c, set{"bits": strconv.Itoa(sel - 1), "each": "1"}, nil)
			low = "low"
		}
		for h, out := range []string{"lower", "upper"} {
			c := "sel=" + low + " y=" + out
			for i := 0; i < k/2; i++ {
				c += fmt.Sprintf(" %d=%d", i, h*k/2+i)
			}
			p.addWith("mux", "", c, half, nil)
		}
		p.choose("", bit("sel", sel-1, sel), "lower", "upper", "y", n)
	case n > 1:
		p.speed(1)
		p.doc.Nodes[0].Note = "The same once for each bit of the bus, all set by the same sel."
		p.split("0", n)
		p.split("1", n)
		for i := 0; i < n; i++ {
			p.choose("", "sel", bit("0", i, n), bit("1", i, n), bit("y", i, n), 1)
		}
		p.join("y", n)
	default:
		p.speed(3)
		p.gate("not", "nsel", "sel")
		p.gate("and", "p", "0", "nsel")
		p.gate("and", "q", "1", "sel")
		p.gate("or", "y", "p", "q")
	}
}

func adder(p *plan) {
	n := p.bits
	if n == 1 {
		p.doc.Nodes[0].Note = "A full adder: three bits in, their sum in two bits out. The XORs give the last digit (odd or even?), the ANDs and the OR find out whether at least two of them are 1."
		p.speed(3)
		p.gate("xor", "ab", "a", "b")
		p.gate("xor", "sum", "ab", "cin")
		p.gate("and", "p", "a", "b")
		p.gate("and", "q", "ab", "cin")
		p.gate("or", "carry", "p", "q")
		return
	}
	p.speed(float64(n))
	p.split("a", n)
	p.split("b", n)
	c := "cin"
	for i := 0; i < n; i++ {
		next := fmt.Sprint("c", i+1)
		if i == n-1 {
			next = "carry"
		}
		p.add("adder", fmt.Sprint("bit ", i), fmt.Sprintf("a=%s b=%s cin=%s sum=%s carry=%s", bit("a", i, n), bit("b", i, n), c, bit("sum", i, n), next), 1)
		c = next
	}
	p.join("sum", n)
}

func compare(p *plan) {
	n := p.bits
	if n == 1 {
		p.doc.Nodes[0].Note = "For a single bit: less is \"a is 0 and b is 1\", more the other way round, and equal is an XNOR."
		p.speed(2)
		p.gate("not", "na", "a")
		p.gate("not", "nb", "b")
		p.gate("and", "less", "na", "b")
		p.gate("xnor", "equal", "a", "b")
		p.gate("and", "more", "a", "nb")
		return
	}
	p.speed(float64(n))
	p.split("a", n)
	p.split("b", n)
	name := func(what string, i int) string { // the answer after the places down to i
		if i == 0 {
			return what
		}
		return fmt.Sprint(what, i)
	}
	for i := n - 1; i >= 0; i-- {
		l, e, m := fmt.Sprint("l", i), fmt.Sprint("e", i), fmt.Sprint("m", i)
		if i == n-1 {
			l, e, m = name("less", i), name("equal", i), name("more", i)
		}
		p.add("compare", fmt.Sprint("bit ", i), fmt.Sprintf("a=%s b=%s less=%s equal=%s more=%s", bit("a", i, n), bit("b", i, n), l, e, m), 1)
		if i == n-1 {
			continue
		}
		was := name("equal", i+1)
		p.gate("and", "here"+l, was, l)
		p.gate("or", name("less", i), name("less", i+1), "here"+l)
		p.gate("and", "here"+m, was, m)
		p.gate("or", name("more", i), name("more", i+1), "here"+m)
		p.gate("and", name("equal", i), was, e)
	}
}

func alu(p *plan) {
	n := p.bits
	p.speed(4)
	w := set{"bits": strconv.Itoa(n)}
	p.split("a", n)
	p.split("op", 3)
	o0, o1, o2 := bit("op", 0, 3), bit("op", 1, 3), bit("op", 2, 3)
	p.spread(o0, "minus", n)
	p.gates("xor", n, "b2", "b", "minus")
	p.addWith("adder", "", "a=a b=b2 cin=cin sum=sum carry=c", w, nil)
	p.gates("and", n, "both", "a", "b")
	p.gates("or", n, "any", "a", "b")
	p.gates("xor", n, "differ", "a", "b")
	left, right := "bus=left 0=cin", fmt.Sprintf("bus=right %d=cin", n-1)
	for i := 1; i < n; i++ {
		left += fmt.Sprintf(" %d=%s", i, bit("a", i-1, n))
		right += fmt.Sprintf(" %d=%s", i-1, bit("a", i, n))
	}
	bus := set{"bits": strconv.Itoa(n), "each": "1"}
	p.addWith("join", "a << 1", left, bus, nil)
	p.addWith("join", "a >> 1", right, bus, nil)
	p.addWith("mux", "which result?", "0=sum 1=sum 2=both 3=any 4=differ 5=left 6=right 7=b sel=op y=y", set{"inputs": "8", "bits": strconv.Itoa(n)}, nil)
	p.number("0", "none", 0, 1)
	p.addWith("mux", "which carry?", fmt.Sprintf("0=c 1=c 2=none 3=none 4=none 5=%s 6=%s 7=none sel=op y=carry", bit("a", n-1, n), bit("a", 0, n)), set{"inputs": "8", "bits": "1"}, nil)
	// zero: none of the bits is 1.
	p.split("y", n)
	var some []string
	for i := 0; i < n; i += 8 {
		var in []string
		for k := i; k < min(i+8, n); k++ {
			in = append(in, bit("y", k, n))
		}
		if n <= 8 {
			some = in
			break
		}
		p.gate("or", fmt.Sprint("some", i), in...)
		some = append(some, fmt.Sprint("some", i))
	}
	p.gate("nor", "zero", some...)
	top := bit("y", n-1, n)
	p.add("junction", "", "a="+top+" b=neg", 1)
	// over: both numbers have one sign and the sum the other (op 0 and 1).
	p.split("b2", n)
	p.gate("xnor", "same", bit("a", n-1, n), bit("b2", n-1, n))
	p.gate("xor", "turned", bit("a", n-1, n), top)
	p.gate("nor", "sums", o1, o2)
	p.gate("and", "over", "same", "turned", "sums")
}

func ram(p *plan) {
	n := p.bits
	a, _ := strconv.Atoi(p.part.Settings["addr"])
	words := 1 << a
	p.speed(4)
	p.gate("not", "write", "rw")
	p.gate("and", "wen", "cs", "write", "clk")
	c := "a=addr en=wen"
	for k := 0; k < words; k++ {
		c += fmt.Sprintf(" y%d=w%d", k, k)
	}
	p.addWith("decoder", "which word?", c, set{"bits": strconv.Itoa(a)}, nil)
	p.split("d", n)
	m := "sel=addr y=out"
	for k := 0; k < words; k++ {
		word := fmt.Sprint("q", k)
		for i := 0; i < n; i++ {
			p.add("dlatch", fmt.Sprintf("%d.%d", k, i), fmt.Sprintf("d=%s en=w%d q=%s", bit("d", i, n), k, bit(word, i, n)), 0)
		}
		p.join(word, n)
		m += fmt.Sprintf(" %d=%s", k, word)
	}
	p.addWith("mux", "", m, set{"inputs": strconv.Itoa(words), "bits": strconv.Itoa(n)}, nil)
	p.gate("and", "read", "cs", "rw")
	p.addWith("tristate", "", "a=out en=read y=d", set{"bits": strconv.Itoa(n)}, nil)
}
