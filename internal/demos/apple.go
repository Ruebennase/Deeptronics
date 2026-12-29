package demos

// Two circuits after the Apple II of 1977: e6, to use, with its main
// memory and picture as one part; e7, how a picture was made from ordinary
// chips. Built from the published description of how it works; no code of
// Apple's in it. monitor.asm is ours, basic.hex Microsoft's (MIT licence,
// see tools/msbasic).

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/Ruebennase/Deeptronics/internal/circuit"
)

//go:embed monitor.asm
var monitorAsm string

//go:embed basic.hex
var basicHex string

// bitsOf takes a bus apart; the pins are "id.0", "id.1" …
func (b *B) bitsOf(pin, label string, n int) string {
	s := b.part("split", label, nil, bitsS(n))
	b.net(pin, s+".bus")
	return s
}

func homeComputer(b *B) {
	b.sim(1, 5)
	b.note(`A HOME COMPUTER OF 1977
Built like the Apple II, with BASIC in it. Click the screen and type:

PRINT 6*7
10 FOR I=1 TO 10
20 PRINT I, I*I
30 NEXT
RUN

LIST shows your program, NEW forgets it, Control-C stops it. You can also paste a program, or ask the tutor for one.

PICTURES
GR : COLOR=9 : PLOT 20,20  (40 x 40 blocks, 16 colours)
HGR : HCOLOR=3 : HPLOT 0,0 TO 279,159  (fine dots, 8 colours)
TEXT goes back. HOME, HTAB, VTAB, INVERSE, FLASH, NORMAL, CALL, PEEK and POKE work too.

SOUND
S=PEEK(49200) moves the loudspeaker's cone once: do it in a loop!`)
	b.note(`WHAT IS LIKE THE APPLE II
- The 6502, with its clock of 1.023 MHz.
- The map of the memory, and where text and pictures are in it, with the odd order of the lines.
- Keyboard at $C000, loudspeaker at $C030, screen switches from $C050: touching the address is enough.
- The colours of the fine graphics, which are a trick on colour television.

WHAT IS DIFFERENT
- The programs in the ROMs. Apple's are still under copyright. BASIC is Microsoft's own version of 1978, which it gave free in 2025; Apple's Applesoft grew from the same root, so most is alike. The picture commands and the monitor were written anew, with their services at the old addresses. So BASIC programs mostly run, but games in machine language that count on every byte of Apple's ROM may not.
- No disk drive, no cassette (LOAD and SAVE say so), no expansion slots, no paddles.
- The original made its memory from 24 chips and the picture from some 30 more. Here both are one part. The next circuit, e7, shows how those chips did it.
- Static memory. The original's forgot everything within milliseconds unless it was read; drawing the picture did that by the way.
- One cycle in 65 was a little longer there, for the television's sake.
- The letters: ours are drawn anew, with square corners.`)
	b.note(`THE MAP
$0000-$01FF  the processor's notes and stack
$0200-$02FF  the line you type
$0400-$07FF  text and coarse graphics
$0800-$BFFF  your BASIC program and its variables
$2000-$3FFF  fine graphics (a long BASIC program gets in its way)
$C000        the key; $C010 takes it
$C030        the loudspeaker
$C050-$C057  screen: graphics/text, full/mixed, page 1/2, coarse/fine
$D000-$F2FF  BASIC
$F800-$FFFF  the monitor

In BASIC, addresses are decimal: $C030 is 49200, or -16336.`)
	ck := b.part("clock", "", V{"hertz": 1022727}, nil)
	rst := b.part("key", "reset", nil, nil)
	// (Its addresses stay for a moment after the clock falls, as the real
	// one's do: the gates close the switches in that time.)
	cpu := b.part("cpu6502", "", V{"delay": 100e-9}, nil)
	ram := b.part("picture", "48 KB and the picture", nil, nil)
	bas := b.part("rom", "BASIC", nil, S{"addr": "16", "bits": "8", "language": "hex", "text": basicHex})
	mon := b.part("rom", "monitor", nil, S{"addr": "16", "bits": "8", "language": "6502", "text": monitorAsm})
	kb := b.part("keyboard", "", nil, nil)
	sp := b.part("split", "address", nil, S{"bits": "16", "each": "4"})

	sel := b.group("who answers?", "Looks at the highest address bits. Below $C000 the memory answers, from $C000 the keyboard, loudspeaker and switches, from $D000 BASIC, from $F800 the monitor.", func() {
		hi := b.part("split", "", nil, bitsS(4))
		mid := b.part("split", "", nil, bitsS(4))
		b.in("A15-A12", hi+".bus")
		b.in("A11-A8", mid+".bus")
		na := b.gate("nand", 2)
		b.net(hi+".3", na+".a")
		b.net(hi+".2", na+".b")
		inv := b.gate("not", 1)
		b.net(na+".y", inv+".a")
		two := b.part("join", "", nil, bitsS(2))
		b.net(hi+".0", two+".0")
		b.net(hi+".1", two+".1")
		dec := b.part("decoder", "", nil, bitsS(2))
		b.net(two+".bus", dec+".a")
		b.net(inv+".y", dec+".en")
		up := b.gate("and", 2)
		b.net(dec+".y3", up+".a")
		b.net(mid+".3", up+".b")
		nup := b.gate("not", 1)
		b.net(mid+".3", nup+".a")
		low := b.gate("and", 2)
		b.net(dec+".y3", low+".a")
		b.net(nup+".y", low+".b")
		or := b.gate("or", 3)
		b.net(dec+".y1", or+".a")
		b.net(dec+".y2", or+".b")
		b.net(low+".y", or+".c")
		b.out("memory", na+".y")
		b.out("$C000", dec+".y0")
		b.out("BASIC", or+".y")
		b.out("monitor", up+".y")
	})
	io := b.group("$C000: what?", "Sixteen addresses for each thing: $C000 the keyboard, $C010 key taken, $C030 the loudspeaker, $C050 the screen switches. Only while the clock is high, when the address is sure: a false touch would click or throw a switch.", func() {
		mid := b.part("split", "", nil, bitsS(4))
		low := b.part("split", "", nil, bitsS(4))
		no := b.gate("nor", 5)
		on := b.gate("and", 3)
		b.in("$C000", on+".a")
		b.in("clk", on+".b")
		b.in("A11-A8", mid+".bus")
		b.in("A7-A4", low+".bus")
		for i, p := range []string{".0", ".1", ".2", ".3"} {
			b.net(mid+p, fmt.Sprintf("%s.%c", no, 'a'+i))
		}
		b.net(low+".3", no+".e")
		b.net(no+".y", on+".c")
		j := b.part("join", "", nil, bitsS(3))
		for _, p := range []string{".0", ".1", ".2"} {
			b.net(low+p, j+p)
		}
		dec := b.part("decoder", "", nil, bitsS(3))
		b.net(j+".bus", dec+".a")
		b.net(on+".y", dec+".en")
		b.out("key", dec+".y0")
		b.out("taken", dec+".y1")
		b.out("click", dec+".y3")
		b.out("switches", dec+".y5")
	})
	keys := b.group("key to bus", "The keyboard's pulse sets a flip-flop: a key is waiting. The processor finds that in the highest bit, with the letter in the other seven, and wipes it by touching $C010.", func() {
		ff := b.part("dff", "a key waits", nil, nil)
		one := b.part("pullup", "", nil, nil)
		b.net(one+".y", ff+".d")
		b.in("new", ff+".clk")
		b.in("taken", ff+".clr")
		j := b.part("join", "", nil, bitsS(8))
		code := b.part("split", "", nil, bitsS(7))
		b.in("key", code+".bus")
		for i := 0; i < 7; i++ {
			b.net(fmt.Sprintf("%s.%d", code, i), fmt.Sprintf("%s.%d", j, i))
		}
		b.net(ff+".q", j+".7")
		rd := b.gate("and", 2)
		b.in("read", rd+".a")
		b.in("rw", rd+".b")
		buf := b.part("tristate", "", nil, bitsS(8))
		b.net(j+".bus", buf+".a")
		b.net(rd+".y", buf+".en")
		b.out("waits", ff+".q")
		b.out("d", buf+".y")
	})
	sw := b.group("screen switches", "Four latches. A3 to A1 choose one, A0 is what it takes over: $C050 graphics, $C051 text, $C052 full, $C053 mixed, $C054 page 1, $C055 page 2, $C056 coarse, $C057 fine. In the original this is one chip, the 9334.", func() {
		a := b.part("split", "", nil, bitsS(4))
		b.in("A3-A0", a+".bus")
		j := b.part("join", "", nil, bitsS(3))
		for i := 0; i < 3; i++ {
			b.net(fmt.Sprintf("%s.%d", a, i+1), fmt.Sprintf("%s.%d", j, i))
		}
		dec := b.part("decoder", "", nil, bitsS(3))
		b.net(j+".bus", dec+".a")
		b.in("touched", dec+".en")
		for i, n := range []string{"text", "mixed", "page 2", "fine"} {
			l := b.part("dlatch", n, nil, nil)
			b.net(a+".0", l+".d")
			b.net(fmt.Sprintf("%s.y%d", dec, i), l+".en")
			b.out(n, l+".q")
		}
	})
	flip := b.part("tff", "cone in or out", nil, nil)
	b.tell(flip, "Each touch of $C030 turns it over: one click. A thousand turns a second are a tone of 500 Hz. The program must keep time itself.")
	r := b.r("", 100)
	spk := b.part("speaker", "", V{"volume": 0.6}, nil)

	b.net(ck+".clk", cpu+".clk", ram+".clk", io+".clk")
	b.net(rst+".y", cpu+".reset")
	b.net(cpu+".addr", ram+".addr", bas+".addr", mon+".addr", sp+".bus")
	b.net(cpu+".rw", ram+".rw", keys+".rw")
	b.net(sp+".15..12", sel+".A15-A12")
	b.net(sp+".11..8", sel+".A11-A8", io+".A11-A8")
	b.net(sp+".7..4", io+".A7-A4")
	b.net(sp+".3..0", sw+".A3-A0")
	b.net(sel+".memory", ram+".cs")
	b.net(sel+".$C000", io+".$C000")
	b.net(sel+".BASIC", bas+".cs")
	b.net(sel+".monitor", mon+".cs")
	b.net(io+".key", keys+".read")
	b.net(io+".taken", keys+".taken")
	b.net(io+".click", flip+".clk")
	b.net(io+".switches", sw+".touched")
	b.net(kb+".key", keys+".key")
	b.net(kb+".new", keys+".new")
	b.net(keys+".waits", kb+".wait")
	b.net(sw+".text", ram+".text")
	b.net(sw+".mixed", ram+".mixed")
	b.net(sw+".page 2", ram+".page2")
	b.net(sw+".fine", ram+".fine")
	b.net(flip+".q", r+".a")
	b.net(r+".b", spk+".a")
	b.ground(spk + ".b")
	b.net(cpu+".d", ram+".d", bas+".d", mon+".d", keys+".d")
}

const boardProgram = `; Writes on the screen while the chips around it draw the picture.
        .org $F000
line = $10            ; (and $11) where to write
from = $12            ; (and $13) where the texts are

start:  LDX #$FF
        TXS
        LDX #0        ; spaces everywhere
        LDA #$A0
clear:  STA $400,X
        STA $500,X
        STA $600,X
        STA $700,X
        INX
        BNE clear

        LDA #<texts   ; each text: its address on the screen, letters, 0
        STA from
        LDA #>texts
        STA from+1
text:   JSR next
        BEQ count     ; an address in page 0: the end
        STA line+1
        JSR next      ; (no text goes over the end of a page)
        STA line
        LDX #0
letter: JSR next
        BEQ text
        STA (line,X)
        INC line
        BNE letter

next:   LDY #0        ; the next byte of the texts
        LDA (from),Y
        INC from
        BNE same
        INC from+1
same:   CMP #0
        RTS

count:  LDX #5        ; and a number that grows
        LDA #$B0
zero:   STA $6C0,X
        DEX
        BPL zero
more:   LDX #5
digit:  INC $6C0,X
        LDA $6C0,X
        CMP #$BA
        BNE more
        LDA #$B0
        STA $6C0,X
        DEX
        BPL digit
        BMI more

; normal letters have $80 added, dark on light ones none, flashing ones $40
`

// boardTexts makes the table for the program above.
func boardTexts() string {
	var s strings.Builder
	s.WriteString("texts:\n")
	put := func(line, col int, text string, normal, inverse bool) {
		at := 0x400 + circuit.TextLine(line) + col
		fmt.Fprintf(&s, "        .byte $%02X,$%02X", at>>8, at&255)
		for _, c := range []byte(text) {
			v := c
			switch {
			case normal:
				v |= 0x80
			case inverse:
				v &= 0x3f
			default:
				v = v&0x3f | 0x40
			}
			if v == 0 {
				v = 0x40
			}
			fmt.Fprintf(&s, ",$%02X", v)
		}
		s.WriteString(",0\n")
	}
	put(0, 10, "A PICTURE FROM CHIPS", true, false)
	put(3, 2, "THIS TEXT IS IN THE MEMORY.", true, false)
	put(5, 2, "SIXTY TIMES A SECOND THE CHIPS READ", true, false)
	put(6, 2, "IT, LETTER BY LETTER, AND TURN IT", true, false)
	put(7, 2, "INTO DOTS FOR THE TELEVISION.", true, false)
	put(10, 2, " DARK ON LIGHT ", false, true)
	put(10, 22, "FLASHING", false, false)
	put(13, 2, "THE PROCESSOR COUNTS:", true, false)
	put(16, 2, "ABCDEFGHIJKLMNOPQRSTUVWXYZ", true, false)
	put(17, 2, "0123456789 !\"#$%&'()*+,-./:;<=>?", true, false)
	put(23, 0, "THE LAST LINE", true, false)
	s.WriteString("        .byte 0\n")
	return s.String()
}

func pictureFromChips(b *B) {
	b.sim(0.02, 5)
	b.note(`A PICTURE FROM ORDINARY CHIPS
How the Apple II of 1977 put text on a television. There was no graphics chip: only counters, gates, an adder and a shift register, each to be had in any shop. The time is slowed down 50 times. Slow it further and you see the beam draw.

FOLLOW THE SIGNALS, FROM LEFT TO RIGHT
1. "Rhythm" counts seven dots: one letter's width, and one cycle of the 6502.
2. "Where is the beam?" counts letters and lines.
3. "Which letter?" makes the address in the memory from that.
4. The memory gives the letter's code. In the first half of each cycle it works for the picture, in the second for the processor. Neither ever waits for the other: Steve Wozniak's best idea.
5. The character ROM knows the dots of each letter, row by row.
6. The shift register sends them out one after the other.
7. The television's beam is bright, or not.`)
	b.note(`COMPARED WITH THE ORIGINAL
The same: the numbers the counters go through (65 letters a line, 262 lines), the adder trick, the shared memory, the switching over in every cycle, and dark and flashing letters.

Different:
- Only text. The original's other chips chose between text and two kinds of graphics.
- Its clock ran at 14.3 MHz, twice as fast, and gave the memory's chips their signals. Here it starts at the rhythm of the dots, 7.16 MHz. So the halves of a cycle are 3 and 4 dots long instead of equal.
- 4 KB of static memory in one part. The original had up to 48 KB in 24 chips which forget quickly. The picture's reading kept them awake.
- Its cycle at the end of each line was a little longer, to keep the colours still.
- Picture and pulses go to the television on three wires. The original mixed them into one, with a colour signal.
- A counter of pictures makes the flashing; there it was a 555.
- Letters and program are ours.

The circuit e6 has all this in a single part, and runs at full speed.`)

	ck := b.part("clock", "7.16 MHz: the dots", V{"hertz": 7159090}, nil)
	rh := b.group("rhythm", "Counts the 7 dots of a letter. In the first 3 the memory belongs to the picture, in the last 4 to the processor (clk is high). \"last dot\" tells the others to go on at the next beat.", func() {
		c := b.part("counter", "dot 0 to 6", V{"modulo": 7}, bitsS(3))
		b.in("dots", c+".clk")
		s := b.part("split", "", nil, bitsS(3))
		b.net(c+".q", s+".bus")
		and, or := b.gate("and", 2), b.gate("or", 2)
		b.net(s+".0", and+".a")
		b.net(s+".1", and+".b")
		b.net(and+".y", or+".a")
		b.net(s+".2", or+".b")
		b.out("last dot", c+".carry")
		b.out("clk", or+".y")
		b.out("write", s+".2")
	})
	beam := b.group("where is the beam?", "H counts the letters of a line: 0, then 64 to 127, that makes 65. The picture is where H is 88 to 127: 40 letters. V counts the lines from 250 to 511, that makes 262; the picture is where V is 256 to 447. The rest is time for the beam to fly back.", func() {
		h := b.part("counter", "H", nil, bitsS(7))
		b.in("dots", h+".clk")
		hs := b.part("split", "", nil, bitsS(7))
		b.net(h+".q", hs+".bus")
		n6 := b.gate("not", 1)
		b.net(hs+".6", n6+".a")
		// from 0 it goes on at 64 (but only at the last dot)
		ld := b.gate("and", 2)
		b.net(n6+".y", ld+".a")
		b.net(ld+".y", h+".load")
		k := b.part("input", "64", V{"value": 64}, bitsS(7))
		b.net(k+".y", h+".d")
		v := b.part("counter", "V", nil, bitsS(9))
		b.net(n6+".y", v+".clk")
		b.net(v+".carry", v+".load")
		k2 := b.part("input", "250", V{"value": 250}, bitsS(9))
		b.net(k2+".y", v+".d")
		b.in("last dot", h+".en", ld+".b")
		b.out("H", h+".q")
		b.out("V", v+".q")
	})
	vis := b.group("picture or border?", "Is the beam where the text is? And the pulses that send it back: \"line\" 65 letters apart, \"field\" 262 lines apart.", func() {
		h, v := b.part("split", "", nil, bitsS(7)), b.part("split", "", nil, bitsS(9))
		b.in("H", h+".bus")
		b.in("V", v+".bus")
		// 88 to 127: 64 + (32, or 16 and 8)
		a1, o1 := b.gate("and", 2), b.gate("or", 2)
		b.net(h+".4", a1+".a")
		b.net(h+".3", a1+".b")
		b.net(a1+".y", o1+".a")
		b.net(h+".5", o1+".b")
		below := b.gate("nand", 2) // 1 in the lines of the picture
		b.net(v+".7", below+".a")
		b.net(v+".6", below+".b")
		on := b.gate("and", 3)
		b.net(h+".6", on+".a")
		b.net(o1+".y", on+".b")
		b.net(below+".y", on+".c")
		// the line pulse at 72 to 79, the field pulse in lines 480 to 483
		n5, n4 := b.gate("not", 1), b.gate("not", 1)
		b.net(h+".5", n5+".a")
		b.net(h+".4", n4+".a")
		hs := b.gate("and", 4)
		b.net(h+".6", hs+".a")
		b.net(n5+".y", hs+".b")
		b.net(n4+".y", hs+".c")
		b.net(h+".3", hs+".d")
		low := b.gate("nor", 4)
		b.net(below+".y", low+".a")
		b.net(v+".4", low+".b")
		b.net(v+".3", low+".c")
		b.net(v+".2", low+".d")
		vs := b.gate("and", 2)
		b.net(low+".y", vs+".a")
		b.net(v+".5", vs+".b")
		b.out("picture", on+".y")
		b.out("line", hs+".y")
		b.out("field", vs+".y")
	})
	adr := b.group("which letter?", "The address of the letter under the beam. Three numbers would have to be added: the column, 40 x the third of the screen, and a constant. Wozniak saw that one of them only takes values that fit into H5 upside down and the adder's carry, so that a single 4-bit adder does it. The price: the lines are in a strange order in the memory.", func() {
		h, v := b.part("split", "", nil, bitsS(7)), b.part("split", "", nil, bitsS(9))
		b.in("H", h+".bus")
		b.in("V", v+".bus")
		n5 := b.gate("not", 1)
		b.net(h+".5", n5+".a")
		ja, jb := b.part("join", "", nil, bitsS(4)), b.part("join", "", nil, bitsS(4))
		b.net(h+".3", ja+".0")
		b.net(h+".4", ja+".1")
		b.net(n5+".y", ja+".2", ja+".3")
		b.net(v+".6", jb+".0", jb+".2")
		b.net(v+".7", jb+".1", jb+".3")
		add := b.part("adder", "", nil, bitsS(4))
		one := b.part("pullup", "", nil, nil)
		b.net(ja+".bus", add+".a")
		b.net(jb+".bus", add+".b")
		b.net(one+".y", add+".cin")
		sum := b.part("split", "", nil, bitsS(4))
		b.net(add+".sum", sum+".bus")
		out := b.part("join", "", nil, bitsS(12))
		for i := 0; i < 3; i++ {
			b.net(fmt.Sprintf("%s.%d", h, i), fmt.Sprintf("%s.%d", out, i))
			b.net(fmt.Sprintf("%s.%d", v, i+3), fmt.Sprintf("%s.%d", out, i+7))
		}
		for i := 0; i < 4; i++ {
			b.net(fmt.Sprintf("%s.%d", sum, i), fmt.Sprintf("%s.%d", out, i+3))
		}
		b.net(one+".y", out+".10")
		b.out("address", out+".bus")
	})
	cpu := b.part("cpu6502", "", nil, nil)
	rom := b.part("rom", "program", nil, S{"addr": "12", "bits": "8", "language": "6502", "text": boardProgram + boardTexts()})
	mux := b.part("mux", "picture or processor", nil, S{"inputs": "2", "bits": "12"})
	b.tell(mux, "Every cycle first the picture's address, then the processor's.")
	ram := b.part("ram", "", nil, S{"addr": "12", "bits": "8"})
	bus := b.group("whose turn?", "In the picture's half the memory reads, whatever the processor wants. In the other the highest address bit decides: ROM or memory.", func() {
		n := b.gate("not", 1)
		hi := b.part("split", "", nil, bitsS(4))
		b.in("A15-A12", hi+".bus")
		nhi := b.gate("not", 1)
		b.net(hi+".3", nhi+".a")
		cs := b.gate("or", 2)
		b.net(n+".y", cs+".a")
		b.net(nhi+".y", cs+".b")
		rw := b.gate("or", 2)
		b.in("rw", rw+".a")
		b.net(n+".y", rw+".b")
		rc := b.gate("and", 2)
		b.net(hi+".3", rc+".a")
		b.in("clk", n+".a", rc+".b")
		b.out("memory", cs+".y")
		b.out("memory rw", rw+".y")
		b.out("ROM", rc+".y")
	})
	hold := b.part("register", "letter", nil, bitsS(8))
	b.tell(hold, "Holds the code for the picture while the memory works for the processor.")
	dots := b.group("letter to dots", "The lowest 6 bits of the code and the row (0 to 7) are the address in the character ROM. It answers with 7 dots, which the shift register sends out one by one. The highest 2 bits say whether the letter is dark on light, or flashing.", func() {
		sr := b.part("shift", "7 dots", nil, bitsS(8))
		code := b.part("split", "", nil, bitsS(8))
		b.in("letter", code+".bus")
		v := b.part("split", "", nil, bitsS(9))
		b.in("V", v+".bus")
		a := b.part("join", "", nil, bitsS(12))
		for i := 0; i < 3; i++ {
			b.net(fmt.Sprintf("%s.%d", v, i), fmt.Sprintf("%s.%d", a, i))
		}
		for i := 0; i < 6; i++ {
			b.net(fmt.Sprintf("%s.%d", code, i), fmt.Sprintf("%s.%d", a, i+3))
		}
		var s strings.Builder
		s.WriteString("; 8 rows for each of 64 letters, the leftmost dot is the highest bit\n")
		for i, d := range circuit.Font {
			r := 0
			for k := 0; k < 8; k++ {
				r |= int(d>>k&1) << (7 - k)
			}
			fmt.Fprintf(&s, "%02X ", r)
			if i%8 == 7 {
				fmt.Fprintf(&s, " ; %c\n", (i/8)^32+32)
			}
		}
		rom := b.part("rom", "characters", nil, S{"addr": "12", "bits": "8", "language": "hex", "text": s.String()})
		b.net(a+".bus", rom+".addr")
		b.net(rom+".d", sr+".d")
		// dark on light: bit 7 is 0, and bit 6 too, or it is flashing now
		fl := b.part("counter", "pictures", nil, bitsS(5))
		b.in("field", fl+".clk")
		fs := b.part("split", "", nil, bitsS(5))
		b.net(fl+".q", fs+".bus")
		nf := b.gate("not", 1)
		b.net(fs+".4", nf+".a")
		light := b.gate("and", 2)
		b.net(code+".6", light+".a")
		b.net(nf+".y", light+".b")
		inv := b.gate("nor", 2)
		b.net(code+".7", inv+".a")
		b.net(light+".y", inv+".b")
		// goes with the dots, so it waits for them
		two := b.part("join", "", nil, bitsS(2))
		b.net(inv+".y", two+".0")
		b.in("picture", two+".1")
		reg := b.part("register", "", nil, bitsS(2))
		b.net(two+".bus", reg+".d")
		b.in("dots", sr+".clk", reg+".clk")
		b.in("last dot", sr+".load", reg+".load")
		q := b.part("split", "", nil, bitsS(2))
		b.net(reg+".q", q+".bus")
		x := b.gate("xor", 2)
		b.net(sr+".out", x+".a")
		b.net(q+".0", x+".b")
		y := b.gate("and", 2)
		b.net(x+".y", y+".a")
		b.net(q+".1", y+".b")
		b.out("beam", y+".y")
	})
	tv := b.part("tv", "", nil, nil)
	sp := b.part("split", "address", nil, S{"bits": "16", "each": "4"})
	low := b.part("join", "", nil, S{"bits": "12", "each": "4"})

	b.net(ck+".clk", rh+".dots", beam+".dots", dots+".dots")
	b.net(rh+".last dot", beam+".last dot", dots+".last dot")
	b.net(beam+".H", vis+".H", adr+".H")
	b.net(beam+".V", vis+".V", adr+".V", dots+".V")
	b.net(adr+".address", mux+".0")
	b.net(cpu+".addr", sp+".bus")
	b.net(sp+".15..12", bus+".A15-A12")
	for _, p := range []string{"3..0", "7..4", "11..8"} {
		b.net(sp+"."+p, low+"."+p)
	}
	b.net(low+".bus", mux+".1", rom+".addr")
	b.net(mux+".y", ram+".addr")
	b.net(rh+".clk", cpu+".clk", mux+".sel", hold+".clk", bus+".clk")
	b.net(rh+".write", ram+".clk")
	b.net(cpu+".rw", bus+".rw")
	b.net(bus+".memory", ram+".cs")
	b.net(bus+".memory rw", ram+".rw")
	b.net(bus+".ROM", rom+".cs")
	b.net(cpu+".d", ram+".d", rom+".d", hold+".d")
	b.net(hold+".q", dots+".letter")
	b.net(vis+".picture", dots+".picture")
	b.net(vis+".field", dots+".field", tv+".field")
	b.net(vis+".line", tv+".line")
	b.net(dots+".beam", tv+".picture")
}
