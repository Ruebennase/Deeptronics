package demos

import (
	"fmt"
	"strings"
)

func init() {
	add("b1_not_from_transistors", inverter)
	add("b2_nand_from_transistors", nandCMOS)
	add("b3_memory_of_one_bit", latch)
	add("b4_dice", dice)
	add("d1_counter_00_to_99", counter99)
	add("d2_quartz_watch", watch)
	add("e1_adder_from_gates", adder4)
	add("e2_alu_from_gates", alu8)
	add("e3_processor_from_parts", smallCPU)
	add("e4_computer_6502", computer)
	add("e5_computer_6502_video", videoComputer)
	add("e6_home_computer_1977", homeComputer)
	add("e7_picture_from_chips", pictureFromChips)
}

func inverter(b *B) {
	b.sim(1, 5)
	b.note(`THE SMALLEST THOUGHT: NOT
Two transistors make a 1 out of a 0 and a 0 out of a 1. The upper one (P) conducts when its gate is low, the lower one (N) when it is high: never both, so no current flows while nothing changes. That is why a watch battery lasts for years.

Click the 0. Everything digital, up to the processor in your phone, is made of this.`)
	in := b.part("input", "in", nil, nil)
	v := b.part("supply", "+5 V", nil, nil)
	p, n := b.part("pmos", "", nil, nil), b.part("nmos", "", nil, nil)
	out := b.part("hexdisplay", "out", nil, S{"bits": "1"})
	b.net(in+".y", p+".g", n+".g")
	b.net(v+".+", p+".s")
	b.net(p+".d", n+".d", out+".a")
	b.net(n+".s", b.gnd())
}

func nandCMOS(b *B) {
	b.note(`NAND: ENOUGH FOR EVERYTHING
Two transistors in line pull the output down: only if A and B are both 1. Two side by side pull it up as soon as one is 0.

From NAND gates alone you can build every other gate, memory, a whole computer.

The gate drawn beside it does the same: compare them.`)
	a, bb := b.part("input", "A", nil, nil), b.part("input", "B", nil, nil)
	g := b.group("NAND from 4 transistors", "Zoom in: the upper two are side by side, the lower two in line.", func() {
		v := b.part("supply", "+5 V", nil, nil)
		p1, p2 := b.part("pmos", "", nil, nil), b.part("pmos", "", nil, nil)
		n1, n2 := b.part("nmos", "", nil, nil), b.part("nmos", "", nil, nil)
		b.net(v+".+", p1+".s", p2+".s")
		b.net(p1+".d", p2+".d", n1+".d")
		b.net(n1+".s", n2+".d")
		b.net(n2+".s", b.gnd())
		b.in("a", p1+".g", n1+".g")
		b.in("b", p2+".g", n2+".g")
		b.out("y", p1+".d")
	})
	u := b.gate("nand", 2)
	o1, o2 := b.part("hexdisplay", "transistors", nil, S{"bits": "1"}), b.part("hexdisplay", "gate", nil, S{"bits": "1"})
	b.net(a+".y", g+".a", u+".a")
	b.net(bb+".y", g+".b", u+".b")
	b.net(g+".y", o1+".a")
	b.net(u+".y", o2+".a")
}

func latch(b *B) {
	b.note(`HOW A CIRCUIT REMEMBERS
Two NOR gates hold each other: whichever button you pressed last, they stay that way after you let go. One bit of memory.

Press "set", then "reset". Follow the loop: each output is the other's input.

Your computer has some hundred billion of these (or a capacitor each).`)
	s, r := b.part("key", "set", nil, nil), b.part("key", "reset", nil, nil)
	n1, n2 := b.gate("nor", 2), b.gate("nor", 2)
	q, nq := b.part("led", "remembers", V{"colour": 2}, nil), b.part("led", "forgot", nil, nil)
	r1, r2 := b.r("", 330), b.r("", 330)
	b.net(r+".y", n1+".a")
	b.net(s+".y", n2+".b")
	b.net(n1+".y", n2+".a", r1+".a")
	b.net(n2+".y", n1+".b", r2+".a")
	b.net(r1+".b", q+".a")
	b.net(r2+".b", nq+".a")
	b.ground(q+".k", nq+".k")
}

func dice(b *B) {
	b.note(`AN ELECTRONIC DIE
While you hold the button the counter races through 1 to 6 a thousand times a second. Where it stops is chance: your finger is the randomness.

It counts 0 to 5 (modulo 6); the adder adds 1.`)
	k := b.part("key", "hold to roll", nil, nil)
	ck := b.part("clock", "", V{"hertz": 1000}, nil)
	c := b.part("counter", "", V{"modulo": 6}, S{"bits": "3"})
	one := b.part("input", "one", V{"value": 1}, S{"bits": "3"})
	ad := b.part("adder", "", nil, S{"bits": "3"})
	z := b.part("input", "zero", nil, nil)
	j := b.part("join", "", nil, S{"bits": "4", "each": "1"})
	sp := b.part("split", "", nil, S{"bits": "3", "each": "1"})
	d := b.part("sevendecoder", "", nil, nil)
	s7 := b.part("seven", "", nil, nil)
	b.net(k+".y", c+".en")
	b.net(ck+".clk", c+".clk")
	b.net(c+".q", ad+".a")
	b.net(one+".y", ad+".b")
	b.net(ad+".sum", sp+".bus")
	for i := 0; i < 3; i++ {
		b.net(fmt.Sprintf("%s.%d", sp, i), fmt.Sprintf("%s.%d", j, i))
	}
	b.net(z+".y", j+".3")
	b.net(j+".bus", d+".n")
	b.segments(d, s7)
}

func (b *B) segments(dec, digit string) {
	for _, s := range "abcdefg" {
		b.net(dec+"."+string(s), digit+"."+string(s))
	}
}

func counter99(b *B) {
	b.note(`COUNTING TO 99
Each counter goes 0 … 9. At 9 the first one says "carry", and at the next beat the second one may count one further: exactly how you carry one in your head.

The decoder knows which of the seven bars make which digit. Zoom into the digit.

Try: more "hertz". Or a third digit: copy the group "tens" (⌘D) and wire its carry.`)
	ck := b.part("clock", "", V{"hertz": 4}, nil)
	digit := func(name string, first bool) string {
		return b.group(name, "", func() {
			c := b.part("counter", "0 … 9", V{"modulo": 10}, S{"bits": "4"})
			d, s := b.part("sevendecoder", "", nil, nil), b.part("seven", "", nil, nil)
			b.net(c+".q", d+".n")
			b.segments(d, s)
			b.in("clk", c+".clk")
			b.in("en", c+".en")
			b.out("carry", c+".carry")
			b.try("face", b.rt.SetOnCard(s, true))
		})
	}
	on := b.part("input", "count?", V{"value": 1}, nil)
	ones, tens := digit("ones", true), digit("tens", false)
	b.net(ck+".clk", ones+".clk", tens+".clk")
	b.net(on+".y", ones+".en")
	b.net(ones+".carry", tens+".en")
}

// The watch's quartz is ground to be right together with its capacitors,
// as real ones are.
const watchQuartz = 32760.3

func watch(b *B) {
	b.sim(1, 1.5)
	b.note(`HOW A QUARTZ WATCH WORKS
1  A sliver of quartz swings 32 768 times a second, always.
2  Fifteen flip-flops, one after the other, each halve that: 32 768 → 16 384 → … → 1. (32 768 is 2 multiplied by itself 15 times. That is why it was chosen.)
3  Once a second a short pulse goes through a coil. It turns a tiny magnet by half a turn, and wheels turn the hands.

The pulse goes one way, then the other: a magnet that has just been pulled round will only go on if the coil's poles are swapped.

The switch "real quartz" on the first block: off, an exact clock takes the quartz's place, so that the watch runs in real time. On, the quartz itself drives it. Every one of its swings is then worked out in some 50 steps, which is more than most computers manage in real time: the watch goes slow, but right.

Zoom into each block (double-click it).`)
	osc := b.group("quartz oscillator", `32 768 swings a second. The switch gives the real quartz oscillator its power, and lets it drive the watch as soon as it has. Off, the exact clock does.

How the quartz gets going: see the circuit "a7_quartz_crystal". And ⋯ → Look inside shows what the quartz itself is made of.`, func() {
		c := b.part("clock", "exact clock", V{"hertz": 32768}, nil)
		v := b.part("supply", "battery", V{"volts": 3}, nil)
		sw := b.part("switch", "real quartz", V{"closed": 0}, nil)
		b.try("face", b.rt.SetOnCard(sw, true))
		r := b.r("", 1e6)
		q := b.group("real quartz oscillator", "Two transistors push the quartz at each of its swings. The two capacitors belong to it: with them it swings at exactly 32 768 Hz, without them a little slower.", func() {
			out, _ := pierce(b, "", watchQuartz)
			b.out("swings", out)
		})
		m := b.part("mux", "", nil, S{"inputs": "2"})
		b.net(v+".+", sw+".a")
		b.net(sw+".b", q+".power", r+".a", m+".sel")
		b.ground(r + ".b")
		b.net(c+".clk", m+".0")
		b.net(q+".swings", m+".1")
		b.out("swings", m+".y")
	})
	div := b.group("÷ 32 768", "Fifteen T flip-flops in three groups of five. Each changes over at every pulse of the one before it: half as fast each time.", func() {
		var in, last string
		for g := 0; g < 3; g++ {
			name := []string{"32 768 → 1 024 Hz", "1 024 → 32 Hz", "32 → 1 Hz"}[g]
			id := b.group(name, "", func() {
				var prev string
				for i := 0; i < 5; i++ {
					hz := 32768 >> (g*5 + i + 1)
					f := b.part("tff", fmt.Sprintf("%d Hz", hz), nil, nil)
					if i == 0 {
						b.in("in", f+".clk")
					} else {
						b.net(prev+".q", f+".clk")
					}
					if g == 1 && i == 2 {
						b.out("128 Hz", f+".q")
					}
					prev = f
				}
				b.out("out", prev+".q")
			})
			if g == 0 {
				in = id + ".in"
			} else {
				b.net(last+".out", id+".in")
			}
			if g == 1 {
				b.out("128 Hz", id+".128 Hz")
			}
			last = id
		}
		n, p := cut(in)
		b.in("swings", n+"."+p)
		b.out("1 Hz", last+".out")
	})
	drv := b.group("motor driver", "Turns every second into a pulse of 8 thousandths of a second, one way and then the other. A flip-flop halves 1 Hz: high for a second, low for a second. A second one follows it one beat of 128 Hz later. While they differ, there is a pulse.", func() {
		h := b.part("tff", "which way", nil, nil)
		d := b.part("dff", "a moment later", nil, nil)
		n1, n2 := b.gate("not", 1), b.gate("not", 1)
		a1, a2 := b.gate("and", 2), b.gate("and", 2)
		b.in("1 Hz", h+".clk")
		b.in("128 Hz", d+".clk")
		b.net(h+".q", d+".d", a1+".a", n1+".a")
		b.net(d+".q", n2+".a", a2+".a")
		b.net(n2+".y", a1+".b")
		b.net(n1+".y", a2+".b")
		b.out("one way", a1+".y")
		b.out("the other", a2+".y")
	})
	m := b.part("watchmotor", "", nil, nil)
	sc := b.scope("the pulses", 0.5, 0.7)
	b.try("scope", b.rt.SetParam(sc, "trigger", 1))
	b.net(osc+".swings", div+".swings")
	b.net(div+".1 Hz", drv+".1 Hz")
	b.net(div+".128 Hz", drv+".128 Hz")
	b.net(drv+".one way", m+".a", sc+".A")
	b.net(drv+".the other", m+".b", sc+".B")
}

// halfAdder and fullAdder: groups; the full one is made of two halves.
func halfAdder(b *B) string {
	return b.group("half adder", "Adds two bits: XOR is the sum, AND the carry (1 + 1 = 10).", func() {
		x, a := b.gate("xor", 2), b.gate("and", 2)
		b.in("a", x+".a", a+".a")
		b.in("b", x+".b", a+".b")
		b.out("sum", x+".y")
		b.out("carry", a+".y")
	})
}
func fullAdder(b *B, name string) string {
	return b.group(name, "Adds two bits and the carry from the place before: two half adders, and an OR for the two possible carries.", func() {
		h1, h2, o := halfAdder(b), halfAdder(b), b.gate("or", 2)
		b.in("a", h1+".a")
		b.in("b", h1+".b")
		b.in("cin", h2+".b")
		b.net(h1+".sum", h2+".a")
		b.net(h1+".carry", o+".a")
		b.net(h2+".carry", o+".b")
		b.out("sum", h2+".sum")
		b.out("carry", o+".y")
	})
}

func adder4(b *B) {
	b.note(`ADDING WITH GATES
Click the bits of A and B. Each full adder does one column, right to left, and hands its carry to the next, as you do on paper.

Double-click an adder to see the two half adders in it, and those to see their gates.`)
	A, Bb := b.part("input", "A", V{"value": 5}, bitsS(4)), b.part("input", "B", V{"value": 3}, bitsS(4))
	sa, sb := b.part("split", "", nil, bitsS(4)), b.part("split", "", nil, bitsS(4))
	j := b.part("join", "", nil, bitsS(5))
	out := b.part("hexdisplay", "A + B", nil, bitsS(5))
	b.net(A+".y", sa+".bus")
	b.net(Bb+".y", sb+".bus")
	prev := ""
	cin := b.part("input", "nothing carried in", nil, nil)
	for i := 0; i < 4; i++ {
		f := fullAdder(b, []string{"ones", "twos", "fours", "eights"}[i])
		b.net(fmt.Sprintf("%s.%d", sa, i), f+".a")
		b.net(fmt.Sprintf("%s.%d", sb, i), f+".b")
		b.net(f+".sum", fmt.Sprintf("%s.%d", j, i))
		if i > 0 {
			b.net(prev+".carry", f+".cin")
		} else {
			b.net(cin+".y", f+".cin")
		}
		prev = f
	}
	b.net(prev+".carry", j+".4")
	b.net(j+".bus", out+".a")
}

// gateALU is the ALU part made of gates: eight slices, each doing every
// operation at once for one bit, and choosing one of the results.
func gateALU(b *B, name string) string {
	return b.group(name, "Eight equal slices, one per bit. Every slice works out all the operations at the same time; the decoder's eight lines choose which one is let through.", func() {
		dec := b.part("decoder", "which operation", nil, bitsS(3))
		pick := b.part("join", "one line on", nil, bitsS(8))
		for k := 0; k < 8; k++ {
			b.net(fmt.Sprintf("%s.y%d", dec, k), fmt.Sprintf("%s.%d", pick, k))
		}
		sa, sb := b.part("split", "", nil, bitsS(8)), b.part("split", "", nil, bitsS(8))
		j := b.part("join", "", nil, bitsS(8))
		b.in("a", sa+".bus")
		b.in("b", sb+".bus")
		b.in("op", dec+".a")
		cin := b.in("cin")
		var s [8]string
		for i := range s {
			s[i] = aluSlice(b, fmt.Sprintf("bit %d", i))
			b.net(fmt.Sprintf("%s.%d", sa, i), s[i]+".a")
			b.net(fmt.Sprintf("%s.%d", sb, i), s[i]+".b")
			b.net(pick+".bus", s[i]+".choose")
			b.net(s[i]+".y", fmt.Sprintf("%s.%d", j, i))
			if i > 0 {
				b.net(s[i-1]+".carry", s[i]+".cin")
				b.net(fmt.Sprintf("%s.%d", sa, i-1), s[i]+".from right")
				b.net(fmt.Sprintf("%s.%d", sa, i), s[i-1]+".from left")
			}
		}
		b.net(cin, s[0]+".cin", s[0]+".from right", s[7]+".from left")
		// The flags.
		cr := b.group("carry", "The carry out of the top bit; while shifting, the bit pushed out.", func() {
			add, l, r, o := b.gate("and", 2), b.gate("and", 2), b.gate("and", 2), b.gate("or", 3)
			ar := b.gate("or", 2)
			b.in("+", ar+".a")
			b.in("−", ar+".b")
			b.net(ar+".y", add+".b")
			b.in("sum carry", add+".a")
			b.in("a7", l+".a")
			b.in("<<", l+".b")
			b.in("a0", r+".a")
			b.in(">>", r+".b")
			b.net(add+".y", o+".a")
			b.net(l+".y", o+".b")
			b.net(r+".y", o+".c")
			b.out("carry", o+".y")
		})
		b.net(dec+".y0", cr+".+")
		b.net(dec+".y1", cr+".−")
		b.net(dec+".y5", cr+".<<")
		b.net(dec+".y6", cr+".>>")
		b.net(s[7]+".carry", cr+".sum carry")
		b.net(sa+".7", cr+".a7")
		b.net(sa+".0", cr+".a0")
		z := b.gate("nor", 8)
		for i := range s {
			b.net(s[i]+".y", z+"."+string("abcdefgh"[i]))
		}
		ov := b.gate("xor", 2)
		b.tell(ov, "Overflow: the carry into the sign bit differs from the carry out of it.")
		b.net(s[6]+".carry", ov+".a")
		b.net(s[7]+".carry", ov+".b")
		b.out("y", j+".bus")
		b.out("carry", cr+".carry")
		b.out("zero", z+".y")
		b.out("neg", s[7]+".y")
		b.out("over", ov+".y")
	})
}

func aluSlice(b *B, name string) string {
	return b.group(name, "One bit of the ALU: all results at once, and an AND gate at each, opened by its line.", func() {
		ch := b.part("split", "which one", nil, bitsS(8))
		b.in("choose", ch+".bus")
		t := b.gate("xor", 2)
		b.tell(t, "Turns b round while subtracting: a − b is a + (b turned round) + 1.")
		f := fullAdder(b, "full adder")
		and, or, xor := b.gate("and", 2), b.gate("or", 2), b.gate("xor", 2)
		var pick [8]string
		sum := b.gate("or", 2)
		b.tell(sum, "The adder serves + and −.")
		out := b.gate("or", 7)
		for k := range pick {
			if k != 1 {
				pick[k] = b.gate("and", 2)
			}
		}
		b.in("a", f+".a", and+".a", or+".a", xor+".a")
		b.in("b", t+".a", and+".b", or+".b", xor+".b", pick[7]+".a")
		b.in("cin", f+".cin")
		b.in("from right", pick[5]+".a")
		b.in("from left", pick[6]+".a")
		b.net(ch+".1", t+".b", sum+".b")
		b.net(ch+".0", sum+".a")
		b.net(t+".y", f+".b")
		b.net(f+".sum", pick[0]+".a")
		b.net(and+".y", pick[2]+".a")
		b.net(or+".y", pick[3]+".a")
		b.net(xor+".y", pick[4]+".a")
		b.net(sum+".y", pick[0]+".b")
		for k := 2; k < 8; k++ {
			b.net(fmt.Sprintf("%s.%d", ch, k), pick[k]+".b")
		}
		n := 0
		for k := range pick {
			if k != 1 {
				b.net(pick[k]+".y", out+"."+string("abcdefg"[n]))
				n++
			}
		}
		b.out("y", out+".y")
		b.out("carry", f+".carry")
	})
}

func alu8(b *B) {
	b.note(`AN ALU, GATE BY GATE
The part of a processor that calculates. Choose an operation: 0 a+b, 1 a−b, 2 AND, 3 OR, 4 XOR, 5 shift left, 6 shift right, 7 b. Set "cin" to 1 when you subtract.

Dive in: eight slices, in each a full adder, in that two half adders, in those two gates. About 180 gates in all, five levels deep.

The finished ALU part below does the same: the two answers always agree.`)
	A, Bb := b.part("input", "a", V{"value": 100}, bitsS(8)), b.part("input", "b", V{"value": 58}, bitsS(8))
	op, ci := b.part("input", "operation", nil, bitsS(3)), b.part("input", "cin", nil, nil)
	g := gateALU(b, "ALU from gates")
	u := b.part("alu", "ALU part", nil, bitsS(8))
	o1, o2 := b.part("hexdisplay", "gates say", nil, bitsS(8)), b.part("hexdisplay", "part says", nil, bitsS(8))
	b.net(A+".y", g+".a", u+".a")
	b.net(Bb+".y", g+".b", u+".b")
	b.net(op+".y", g+".op", u+".op")
	b.net(ci+".y", g+".cin", u+".cin")
	b.net(g+".y", o1+".a")
	b.net(u+".y", o2+".a")
}

// The small processor's instructions: 8 control bits and 8 bits of data.
const (
	cADD  = 0x00
	cSUB  = 0x01
	cLD   = 0x07 // the ALU passes b
	cMEM  = 0x08 // b from the RAM, not from the instruction
	cToA  = 0x10
	cSTA  = 0x20
	cJump = 0x40
	cIfNZ = 0x80
)

func smallCPU(b *B) {
	b.sim(1, 5)
	b.note(`A PROCESSOR YOU CAN UNDERSTAND
The program counter says which line is next. The ROM gives that line: 8 bits that switch things on, and a number. The ALU calculates with A and that number (or a cell of the RAM), and A keeps the result. That is all a processor does.

The program works out 1, 1, 2, 3, 5, 8, 13 … (Fibonacci) in the RAM's first cells.

The left digits of each line, bit by bit: 7 jump only if not zero · 6 jump · 5 A into the RAM · 4 result into A · 3 take RAM, not number · 2–0 what the ALU does (0 add, 1 subtract, 7 just pass on).

Watch it slowly: clock 1 Hz. The next one, e4, is a real processor from 1975.`)
	ck := b.part("clock", "", V{"hertz": 4}, nil)
	pc := b.part("counter", "program counter", nil, bitsS(8))
	line := func(c, d int) string { return fmt.Sprintf("%02X%02X", c, d) }
	prog := strings.Join([]string{
		line(cLD|cToA, 0) + "  ; 0: A = 0",
		line(cSTA, 0) + "  ; 1: cell 0 = A",
		line(cLD|cToA, 1) + "  ; 2: A = 1",
		line(cSTA, 1) + "  ; 3: cell 1 = A",
		line(cLD|cMEM|cToA, 0) + "  ; 4: A = cell 0      <- again from here",
		line(cADD|cMEM|cToA, 1) + "  ; 5: A = A + cell 1",
		line(cSTA, 2) + "  ; 6: cell 2 = A",
		line(cLD|cMEM|cToA, 1) + "  ; 7: A = cell 1",
		line(cSTA, 0) + "  ; 8: cell 0 = A",
		line(cLD|cMEM|cToA, 2) + "  ; 9: A = cell 2",
		line(cSTA, 1) + "  ; A: cell 1 = A",
		line(cJump, 4) + "  ; B: go to 4",
	}, "\n")
	rom := b.part("rom", "program", nil, S{"addr": "8", "bits": "16", "text": prog})
	sp := b.part("split", "", nil, S{"bits": "16", "each": "8"})
	ctl := b.part("split", "what to do", nil, bitsS(8))
	opj := b.part("join", "", nil, bitsS(3))
	mux := b.part("mux", "RAM or number", nil, S{"inputs": "2", "bits": "8"})
	ram := b.part("ram", "", nil, S{"addr": "8", "bits": "8"})
	drv := b.part("tristate", "A to RAM", nil, bitsS(8))
	alu := b.part("alu", "", nil, bitsS(8))
	a := b.part("register", "A", nil, bitsS(8))
	zf := b.part("register", "zero?", nil, bitsS(1))
	rw := b.gate("not", 1)
	late := b.part("not", "second half", nil, nil)
	b.tell(late, "The RAM writes in the second half of each beat. In the first half its address is still changing: it would write into the wrong cell.")
	out := b.part("hexdisplay", "A", nil, bitsS(8))
	jump := b.group("jump?", "Jumps if the line says so, unless it says \"only if not zero\" and A is zero.", func() {
		na, no := b.gate("nand", 2), b.gate("and", 2)
		b.in("if not zero", na+".a")
		b.in("zero", na+".b")
		b.in("jump", no+".a")
		b.net(na+".y", no+".b")
		b.out("yes", no+".y")
	})
	b.net(ck+".clk", pc+".clk", a+".clk", zf+".clk", late+".a")
	b.net(late+".y", ram+".clk")
	b.net(pc+".q", rom+".addr")
	b.net(rom+".d", sp+".bus")
	b.net(sp+".7..0", mux+".0", ram+".addr", pc+".d")
	b.net(sp+".15..8", ctl+".bus")
	for i := 0; i < 3; i++ {
		b.net(fmt.Sprintf("%s.%d", ctl, i), fmt.Sprintf("%s.%d", opj, i))
	}
	b.net(ctl+".0", alu+".cin")
	b.net(opj+".bus", alu+".op")
	b.net(ctl+".3", mux+".sel")
	b.net(ctl+".4", a+".load", zf+".load")
	b.net(ctl+".5", rw+".a", drv+".en")
	b.net(rw+".y", ram+".rw")
	b.net(ctl+".6", jump+".jump")
	b.net(ctl+".7", jump+".if not zero")
	b.net(jump+".yes", pc+".load")
	b.net(ram+".d", mux+".1")
	b.net(drv+".y", mux+".1")
	b.net(mux+".y", alu+".b")
	b.net(alu+".y", a+".d")
	b.net(alu+".zero", zf+".d")
	b.net(zf+".q", jump+".zero")
	b.net(a+".q", alu+".a", drv+".a", out+".a")
}

const hello = `; The 6502 greets you, lists the primes below 100,
; and then types back what you type (click the screen first).
SCREEN = $4000        ; writing here prints; reading takes a key
KEY    = $4001        ; 1 while a key is waiting
n      = $10
d      = $11

start:  LDX #$FF
        TXS           ; the stack
        LDX #0
greet:  LDA text,X
        BEQ primes
        STA SCREEN
        INX
        BNE greet

primes: LDA #2
        STA n
next:   LDA #2        ; try every divisor from 2
        STA d
try:    LDA d
        CMP n
        BEQ prime     ; none found below n
        LDA n
        SEC
sub:    SBC d         ; n - d - d ... until 0 or below
        BEQ more      ; no rest: not a prime
        BCS sub
        INC d
        JMP try
prime:  LDA n
        JSR number
        LDA #' '
        STA SCREEN
more:   INC n
        LDA n
        CMP #100
        BNE next
        LDA #13
        STA SCREEN
        LDA #'>'
        STA SCREEN

echo:   LDA KEY
        BEQ echo
        LDA SCREEN
        STA SCREEN
        JMP echo

; number: prints A (0 to 99) in decimal
number: LDX #0
tens:   CMP #10
        BCC units
        SBC #10
        INX
        BNE tens
units:  PHA
        TXA
        BEQ skip
        CLC
        ADC #'0'
        STA SCREEN
skip:   PLA
        CLC
        ADC #'0'
        STA SCREEN
        RTS

text:   .byte "HELLO! I AM A 6502.", 13, "PRIMES: ", 0
`

func computer(b *B) {
	b.sim(1, 5)
	b.note(`A COMPUTER FROM 1975
The 6502: the processor of the Apple II, the Commodore 64 and the first Nintendo. It asks for a byte at an address, ROM, RAM or the screen answers on the shared bus, and so on, 100 000 times a second here (the original: a million).

The gates at the top decide who answers: addresses from $8000 on are the ROM, from $4000 the screen, below that the RAM.

Click the screen and type. "Edit contents" on the ROM shows the program: change it! Set the speed to 1/100 or pause and use "Step" to follow single steps.`)
	ck := b.part("clock", "", V{"hertz": 100e3}, nil)
	cpu := b.part("cpu6502", "", nil, nil)
	rst := b.part("key", "reset", nil, nil)
	sp := b.part("split", "", nil, bitsS(16))
	jr := b.part("join", "low 8 bits", nil, bitsS(8))
	rom := b.part("rom", "program", nil, S{"addr": "8", "bits": "8", "language": "6502", "text": hello})
	ram := b.part("ram", "", nil, S{"addr": "8", "bits": "8"})
	term := b.part("terminal", "", nil, nil)
	sel := b.group("who answers?", "Looks at the two highest address bits.", func() {
		n1, n2 := b.gate("not", 1), b.gate("not", 1)
		a1, a2 := b.gate("and", 2), b.gate("and", 2)
		in := b.part("junction", "", nil, nil)
		b.in("A15", in+".a", n1+".a")
		b.in("A14", a1+".b", n2+".a")
		b.net(n1+".y", a1+".a", a2+".a")
		b.net(n2+".y", a2+".b")
		b.out("ROM", in+".b")
		b.out("screen", a1+".y")
		b.out("RAM", a2+".y")
	})
	b.net(ck+".clk", cpu+".clk", ram+".clk", term+".clk")
	b.net(rst+".y", cpu+".reset")
	b.net(cpu+".addr", sp+".bus")
	b.net(sp+".15", sel+".A15")
	b.net(sp+".14", sel+".A14")
	b.net(cpu+".rw", ram+".rw", term+".rw")
	b.net(sel+".ROM", rom+".cs")
	b.net(sel+".RAM", ram+".cs")
	b.net(sel+".screen", term+".cs")
	b.net(sp+".0", term+".addr")
	for i := 0; i < 8; i++ {
		b.net(fmt.Sprintf("%s.%d", sp, i), fmt.Sprintf("%s.%d", jr, i))
	}
	b.net(jr+".bus", rom+".addr", ram+".addr")
	b.net(cpu+".d", rom+".d", ram+".d", term+".d")
}

const bounce = `; A ball bounces off everything that isn't black. You draw the walls.
; Click the screen: arrows move the pen, space rubs out, Enter starts again.
SCREEN = $4000        ; 64 x 64 bytes: SCREEN + 64*y + x is the pixel (x, y)
PAD    = $8000        ; the keys held, one bit each:
UP     = %00000100
DOWN   = %00001000
LEFT   = %00010000
RIGHT  = %00100000
RUB    = %01000000
AGAIN  = %10000000

BLACK  = 0            ; some of the 16 colours
WHITE  = 1
GREEN  = 5
YELLOW = 7
BLUE   = 14

beat = $10            ; counts the frames, 60 a second
ptr  = $11            ; (and $12) the address of a row on the screen
bx   = $13            ; the ball
by   = $14
dx   = $15            ; its direction: 1 or $FF (that is -1)
dy   = $16
px   = $17            ; the pen
py   = $18
keys = $19

start:  LDX #$FF
        TXS           ; the stack

; ---- an empty screen with a frame
        LDA #0
        STA ptr
        LDA #>SCREEN
        STA ptr+1
        LDX #16       ; 16 pages of 256 bytes
        LDY #0
        LDA #BLACK
clear:  STA (ptr),Y
        INY
        BNE clear
        INC ptr+1
        DEX
        BNE clear

        LDX #63
top:    LDA #BLUE
        STA SCREEN,X
        STA SCREEN+$FC0,X
        DEX
        BPL top
        LDA #62
        STA by
sides:  LDX #0
        LDY by
        LDA #BLUE
        JSR plot
        LDX #63
        LDY by
        LDA #BLUE
        JSR plot
        DEC by
        BNE sides

        LDA #20
        STA bx
        LDA #33
        STA by
        LDA #1
        STA dx
        STA dy
        LDA #32
        STA px
        LDA #50
        STA py

; ---- once per frame
game:   LDA beat
wait:   CMP beat      ; tick (below) changes it
        BEQ wait
        LDA PAD
        STA keys
        BMI start     ; the highest bit is Enter
        JSR ball
        JSR pen
        JMP game

; ---- the ball: rub it out, move it, draw it
ball:   LDX bx
        LDY by
        LDA #BLACK
        JSR plot
        LDA bx        ; sideways
        CLC
        ADC dx
        TAX
        LDY by
        JSR peek
        BNE turnx
        STX bx        ; free: go there
        JMP updown
turnx:  LDA dx
        EOR #$FE      ; 1 becomes $FF, $FF becomes 1
        STA dx
updown: LDA by
        CLC
        ADC dy
        TAY
        LDX bx
        JSR peek
        BNE turny
        LDA by
        CLC
        ADC dy
        STA by
        JMP show
turny:  LDA dy
        EOR #$FE
        STA dy
show:   LDX bx
        LDY by
        LDA #YELLOW
        JMP plot

; ---- the pen: white, and leaves green behind it
pen:    LDA beat      ; it moves in every second frame
        LSR
        BCS dot
        LDA keys
        AND #UP+DOWN+LEFT+RIGHT
        BEQ dot       ; no arrow is held
        LDX px
        LDY py
        LDA keys
        AND #RUB
        BEQ paint
        LDA #BLACK
        BEQ trail     ; (always: BLACK is 0)
paint:  LDA #GREEN
trail:  JSR plot
        LDX px
        LDY py
        LDA keys
        AND #UP
        BEQ no1
        CPY #1
        BEQ no1
        DEY
no1:    LDA keys
        AND #DOWN
        BEQ no2
        CPY #62
        BEQ no2
        INY
no2:    LDA keys
        AND #LEFT
        BEQ no3
        CPX #1
        BEQ no3
        DEX
no3:    LDA keys
        AND #RIGHT
        BEQ no4
        CPX #62
        BEQ no4
        INX
no4:    STX px
        STY py
dot:    LDX px
        LDY py
        LDA #WHITE    ; (goes on into plot)

; plot: gives the pixel at (X, Y) the colour in A
plot:   PHA
        JSR row
        PLA
        STA (ptr),Y
        RTS

; peek: the colour at (X, Y) into A
peek:   JSR row
        LDA (ptr),Y
        RTS

; row: ptr = SCREEN + 64 * Y, then Y = X
row:    TYA
        LSR
        LSR
        CLC
        ADC #>SCREEN
        STA ptr+1
        TYA
        ASL
        ASL
        ASL
        ASL
        ASL
        ASL
        STA ptr
        TXA
        TAY
        RTS

; tick: the screen calls this 60 times a second (its "frame" is wired to NMI)
tick:   INC beat
        RTI

        .org $FFFA
        .word tick    ; where NMI goes
`

func videoComputer(b *B) {
	b.sim(1, 5)
	b.note(`A COMPUTER WITH A PICTURE
The 6502 again, now with video RAM: the screen is a memory. The program writes a number, and a pixel has that colour. All home computers and game consoles made their pictures this way.

Click the screen. The arrows move the pen, space rubs out, Enter starts again. The ball bounces off whatever you draw.

THE MAP (the decoder looks at the two highest address bits)
$0000-$0FFF  RAM, 4 KB ($0100-$01FF: the stack)
$4000-$4FFF  the screen: $4000 + 64 * y + x, one byte per pixel, colours 0 to 15
$8000        the game pad, one bit per key: 0 W, 1 S, 2 up, 3 down, 4 left, 5 right, 6 space, 7 Enter
$F000-$FFFF  ROM, 4 KB: the program

60 times a second "frame" interrupts the processor (NMI, address at $FFFA). That is the beat of the game: about 8000 clock cycles for each picture.

"Edit contents" on the ROM shows the program. It has all that a game of Pong needs: a ball, a frame, keys. Ask the tutor to write one!`)
	ck := b.part("clock", "", V{"hertz": 500e3}, nil)
	rst := b.part("key", "reset", nil, nil)
	cpu := b.part("cpu6502", "", nil, nil)
	sp := b.part("split", "address", nil, S{"bits": "16", "each": "4"})
	top := b.part("split", "highest bits", nil, S{"bits": "4", "each": "2"})
	low := b.part("join", "low 12 bits", nil, S{"bits": "12", "each": "4"})
	dec := b.part("decoder", "who answers?", nil, bitsS(2))
	rom := b.part("rom", "program", nil, S{"addr": "12", "bits": "8", "language": "6502", "text": bounce})
	ram := b.part("ram", "", nil, S{"addr": "12", "bits": "8"})
	vid := b.part("video", "", nil, S{"side": "64"})
	pad := b.part("gamepad", "", nil, nil)
	rd := b.gate("and", 2)
	b.tell(rd, "The pad speaks only when the processor reads.")
	buf := b.part("tristate", "pad to bus", nil, bitsS(8))
	b.net(ck+".clk", cpu+".clk", ram+".clk", vid+".clk")
	b.net(rst+".y", cpu+".reset")
	b.net(vid+".frame", cpu+".nmi")
	b.net(cpu+".addr", sp+".bus")
	b.net(sp+".15..12", top+".bus")
	b.net(top+".3..2", dec+".a")
	for _, p := range []string{"3..0", "7..4", "11..8"} {
		b.net(sp+"."+p, low+"."+p)
	}
	b.net(low+".bus", rom+".addr", ram+".addr", vid+".addr")
	b.net(cpu+".rw", ram+".rw", vid+".rw", rd+".a")
	b.net(dec+".y0", ram+".cs")
	b.net(dec+".y1", vid+".cs")
	b.net(dec+".y2", rd+".b")
	b.net(dec+".y3", rom+".cs")
	b.net(rd+".y", buf+".en")
	b.net(pad+".y", buf+".a")
	b.net(cpu+".d", rom+".d", ram+".d", vid+".d", buf+".y")
}
