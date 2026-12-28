package circuit

// Parts of a home computer of 1977: the picture made from the main memory,
// its character shapes, and the keyboard.

import (
	"fmt"
	"strings"
)

// letterDots are the characters "@" to "_" and then space to "?", eight side by
// side, 5 x 7 dots each. Drawn for Deeptronics, with square corners.
const letterDots = `
##### .#### ####. .#### ####. ##### ##### .####
#...# #...# #..#. #.... #...# #.... #.... #....
#.### #...# #..#. #.... #...# #.... #.... #....
#.#.# #...# ##### #.... #...# ####. ####. #..##
#.### ##### #...# #.... #...# #.... #.... #...#
#.... #...# #...# #.... #...# #.... #.... #...#
##### #...# ##### .#### ####. ##### #.... #####

#...# ##### ..### #...# #.... #...# #...# #####
#...# ..#.. ....# #..#. #.... ##.## ##..# #...#
#...# ..#.. ....# #.#.. #.... ##### ###.# #...#
##### ..#.. ....# ###.. #.... #.#.# #.### #...#
#...# ..#.. ....# #..#. #.... #...# #..## #...#
#...# ..#.. #...# #...# #.... #...# #...# #...#
#...# ##### ##### #...# ##### #...# #...# #####

##### ##### ##### .#### ##### #...# #...# #...#
#...# #...# #...# #.... ..#.. #...# #...# #...#
#...# #...# #...# ##... ..#.. #...# #...# #...#
##### #...# ##### .###. ..#.. #...# #...# #.#.#
#.... #.#.# #.#.. ...## ..#.. #...# ##.## #####
#.... #..#. #..#. ....# ..#.. #...# .###. ##.##
#.... ###.# #...# ####. ..#.. ##### ..#.. #...#

#...# #...# ##### .###. #.... .###. ..#.. .....
##.## #...# ...## .#... ##... ...#. .###. .....
.###. ##.## ...#. .#... .#... ...#. ##.## .....
..#.. .###. ..#.. .#... ..#.. ...#. ..... .....
.###. ..#.. .#... .#... ...#. ...#. ..... .....
##.## ..#.. ##... .#... ...## ...#. ..... .....
#...# ..#.. ##### .###. ....# .###. ..... #####

..... .##.. ##.## .#.#. ..#.. ##..# .##.. ..##.
..... .##.. ##.## ##### ##### ##.#. #..#. ..##.
..... .##.. #..#. .#.#. #.#.. ...#. #.#.. ..#..
..... .##.. ..... .#.#. ##### ..#.. .#... .....
..... ..... ..... .#.#. ..#.# .#... #.#.# .....
..... .##.. ..... ##### ##### .#.## #..#. .....
..... .##.. ..... .#.#. ..#.. #..## ###.# .....

...## ##... ..... ..... ..... ..... ..... ....#
..#.. ..#.. #.#.# ..#.. ..... ..... ..... ...##
.#... ...#. .###. ..#.. ..... ..... ..... ...#.
.#... ...#. ##### ##### ..... .###. ..... ..#..
.#... ...#. .###. ..#.. ..##. ..... ..... .#...
..#.. ..#.. #.#.# ..#.. ..##. ..... ..##. ##...
...## ##... ..... ..... .##.. ..... ..##. #....

.###. ..#.. ####. ####. #..#. ##### .###. #####
#...# ###.. ....# ....# #..#. #.... #.... ....#
#...# ..#.. ....# ....# #..#. #.... #.... ...##
#.#.# ..#.. .###. .###. ##### ####. ####. ...#.
#...# ..#.. #.... ....# ...#. ....# #...# ..##.
#...# ..#.. #.... ....# ...#. ....# #...# ..#..
.###. ##### ##### ####. ...#. ####. .###. ..#..

.###. .###. ..... ..... ...## ..... ##... ####.
#...# #...# .##.. ..##. ..##. ..... .##.. ....#
#...# #...# .##.. ..##. .##.. ##### ..##. ....#
.###. .#### ..... ..... ##... ..... ...## ..##.
#...# ....# .##.. ..##. .##.. ##### ..##. ..#..
#...# ....# .##.. ..##. ..##. ..... .##.. .....
.###. .###. ..... .##.. ...## ..... ##... ..#..
`

// Font is these characters as eight bytes each: a row per byte, its lowest
// bit the leftmost dot (it leaves the shift register first), with an empty
// dot at the left and an empty row below.
var Font = func() (out [512]byte) {
	for i, row := range strings.Fields(letterDots) {
		// (a row of dots has eight characters, seven rows are a line of them)
		ch, y := i/56*8+i%8, i/8%7
		for x, c := range row {
			if c == '#' {
				out[ch*8+y] |= 1 << (x + 1)
			}
		}
	}
	return
}()

// TextLine is where line n (0 to 23) of the text begins, as Steve Wozniak
// laid it out: three lines in 128 bytes, so that one small adder and no
// further chips make the address.
func TextLine(n int) int { return n&7<<7 + n>>3*40 }

// Picture is a computer's main memory with the circuit that makes a
// picture from it, as in the Apple II: the program writes characters,
// coarse blocks or dots into certain places of the memory.
type Picture struct {
	Memory
	text, mixed, page2, fine bool
}

const (
	pText = mData + 1 + iota
	pMixed
	pPage2
	pFine
)

// NewPicture: 64 KB (what is above belongs to others: see cs).
func NewPicture() *Picture {
	e := &Picture{Memory: *NewMemory(16, 8, false, nil)}
	p := append(append([]Pin{}, e.pins[:mData]...), e.pins[mData], din("text", 1), din("mixed", 1), din("page2", 1), din("fine", 1))
	e.chip = newChip(p...)
	e.after = 4
	return e
}
func (e *Picture) Eval(l *Logic) {
	e.Memory.Eval(l)
	e.text, e.mixed, e.page2, e.fine = yes(l, pText), l.Bit(pMixed), l.Bit(pPage2), l.Bit(pFine)
}

const picW, picH = 280, 192

// Dots draws the picture: 280 x 192 dots in 16 colours.
func (e *Picture) Dots(now Time) []byte {
	out := make([]byte, picW*picH)
	base := 0x400
	if e.page2 {
		base = 0x800
	}
	flash := now/FromSeconds(0.27)&1 == 1
	for y := 0; y < picH; y++ {
		row := out[y*picW:]
		line := y / 8
		text := e.text || e.mixed && line >= 20
		from := base + TextLine(line)
		switch {
		case text:
			for x := 0; x < 40; x++ {
				c := byte(e.data[from+x])
				d := Font[int(c&63)*8+y&7]
				if c < 64 || c < 128 && flash {
					d ^= 127
				}
				for i := 0; i < 7; i++ {
					row[x*7+i] = d >> i & 1 * 15
				}
			}
		case !e.fine:
			for x := 0; x < 40; x++ {
				c := byte(e.data[from+x])
				if y&4 != 0 {
					c >>= 4
				}
				for i := 0; i < 7; i++ {
					row[x*7+i] = c & 15
				}
			}
		default:
			fineRow(row, e.data[base<<3+y&7<<10+TextLine(line):])
		}
	}
	return out
}

// fineRow: 7 dots a byte, the lowest bit first. A television takes dots
// that come at the rhythm of its colour signal for colour: a dot alone is
// violet or green, by its column, or with the byte's highest bit (half a
// dot later) blue or orange; two side by side are white.
func fineRow(row []byte, d []uint32) {
	on := func(x int) bool { return x >= 0 && x < picW && d[x/7]>>(x%7)&1 != 0 }
	for x := 0; x < picW; x++ {
		// (colour spreads into the gap between two dots of the same one)
		at := x
		if !on(x) {
			if !on(x-1) || !on(x+1) {
				continue
			}
			at = x - 1
		} else if on(x-1) || on(x+1) {
			row[x] = 15
			continue
		}
		row[x] = [4]byte{3, 12, 6, 9}[at&1|int(d[at/7]>>7&1)<<1]
	}
}

// Text gives the lines of text in the picture ("" in a line of graphics).
func (e *Picture) Text() []string {
	base := 0x400
	if e.page2 {
		base = 0x800
	}
	out := make([]string, 24)
	for n := range out {
		if !e.text && !(e.mixed && n >= 20) {
			continue
		}
		b := make([]byte, 40)
		for x := range b {
			b[x] = byte(e.data[base+TextLine(n)+x]&63) ^ 32 + 32
		}
		out[n] = string(b)
	}
	return out
}

// PictureOf draws a memory's text (or its fine graphics), for tests.
func PictureOf(mem []uint32, fine bool) []byte {
	e := NewPicture()
	copy(e.data, mem)
	e.text, e.fine = !fine, fine
	return e.Dots(0)
}

func (e *Picture) View(now Time) any {
	pix := e.Dots(now)
	for i, v := range pix {
		pix[i] = "0123456789abcdef"[v]
	}
	return map[string]any{"w": picW, "h": picH, "pix": string(pix), "pal": 1, "lines": e.Text(), "graphics": !e.text}
}

// Keyboard sends the code of each key (ASCII, capitals only) with a pulse
// on "new". Text that is pasted waits while "wait" is 1.
type Keyboard struct {
	chip
	queue []byte
	press []byte // typed by hand: these don't wait, a new key replaces the old
	code  uint32
	begun Time // when the key being sent began (-1: none)
	last  byte
}

const (
	kWait = iota
	kCode
	kNew
	keySetup = 5e-6   // the code is there this long before the pulse
	keyPulse = 20e-6  // how long that is
	keyGap   = 0.5e-3 // until the next key
	keySlow  = 40e-3  // with nothing at "wait"
)

func NewKeyboard() *Keyboard {
	return &Keyboard{chip: newChip(din("wait", 1), dout("key", 7), dout("new", 1)), begun: -1}
}
func (e *Keyboard) Set([]float64) { e.delay = 1 }
func (e *Keyboard) Eval(l *Logic) {
	now := l.Now()
	gap := FromSeconds(keyGap)
	if l.Open(kWait) {
		gap = FromSeconds(keySlow)
	}
	if e.begun >= 0 && now >= e.begun+gap {
		e.begun = -1
	}
	if e.begun < 0 {
		switch {
		case len(e.press) > 0:
			e.last, e.press = e.press[0], e.press[1:]
			e.begun = now
		case len(e.queue) > 0 && !l.Bit(kWait):
			e.last, e.queue = e.queue[0], e.queue[1:]
			e.begun = now
		}
	}
	on := false
	if e.begun >= 0 {
		e.code = uint32(e.last)
		up, down := e.begun+FromSeconds(keySetup), e.begun+FromSeconds(keySetup+keyPulse)
		on = now >= up && now < down
		switch {
		case now < up:
			l.Wake(up)
		case now < down:
			l.Wake(down)
		default:
			l.Wake(e.begun + gap)
		}
	}
	l.Out(kCode, e.code, 1)
	l.Out(kNew, b2u(on), 1)
}

// Event: "key" is a key pressed now (it drops what was still to be sent),
// "text" one character of a longer text.
func (e *Keyboard) Event(name string, args map[string]float64) error {
	c := byte(args["code"])
	if c >= 'a' && c <= 'z' {
		c -= 32
	}
	if c == '\n' {
		c = '\r'
	}
	switch {
	case c > 95 || c == 0:
		return fmt.Errorf("this keyboard has no such key")
	case name == "key":
		e.queue = nil
		if len(e.press) < 16 {
			e.press = append(e.press, c)
		}
	case name == "text":
		if len(e.queue) < 1<<15 {
			e.queue = append(e.queue, c)
		}
	default:
		return fmt.Errorf("a keyboard knows no %q", name)
	}
	return nil
}
func (e *Keyboard) View(Time) any {
	return map[string]any{"last": int(e.last), "left": len(e.queue)}
}

// TV is a black and white television (green, as computer screens were):
// its beam runs over the picture by itself, line by line, bright while
// "picture" is 1. A pulse at "line" sends it back to the left, one at
// "field" to the top. Without them it does so by itself, a little late:
// the picture runs away.
type TV struct {
	chip
	pix        [tvW * tvH]byte
	lineAt     Time // when the present line began
	line       int
	done       int // dots of it already painted
	bright     bool
	hWas, vWas bool
}

const (
	tvW, tvH = 376, 240
	tvDot    = 1 / 7.15909e6 // seconds
	tvLeft   = 9.5e-6        // from the line pulse to the first dot seen
	tvTop    = 16            // lines from the field pulse to the first one seen
	tvLate   = 68e-6         // a line's length without pulses (63.5 with them)
	tvLines  = 290           // lines without field pulses (262 with them)
)

func NewTV() *TV { return &TV{chip: newChip(din("picture", 1), din("line", 1), din("field", 1))} }

func (e *TV) Set([]float64) {}
func (e *TV) Eval(l *Logic) {
	now := l.Now()
	e.paint(now)
	e.bright = l.Bit(0)
	h, v := l.Bit(1), l.Bit(2)
	if h && !e.hWas && !l.Start() {
		e.next(now)
	}
	if v && !e.vWas && !l.Start() {
		e.line = 0
	}
	e.hWas, e.vWas = h, v
	l.Wake(e.lineAt + FromSeconds(tvLate))
}

// paint moves the beam on to time t.
func (e *TV) paint(t Time) {
	for t-e.lineAt >= FromSeconds(tvLate) {
		end := e.lineAt + FromSeconds(tvLate)
		e.paintLine(end)
		e.next(end)
	}
	e.paintLine(t)
}
func (e *TV) paintLine(t Time) {
	x := int(((t - e.lineAt).Seconds() - tvLeft) / tvDot)
	y := e.line - tvTop
	v := byte(0)
	if e.bright {
		v = 15
	}
	for ; e.done < min(x, tvW); e.done++ {
		if y >= 0 && y < tvH {
			e.pix[y*tvW+e.done] = v
		}
	}
}
func (e *TV) next(t Time) {
	e.lineAt, e.done = t, 0
	if e.line++; e.line >= tvLines {
		e.line = 0
	}
}
func (e *TV) View(now Time) any {
	e.paint(now)
	out := make([]byte, len(e.pix))
	for i, v := range e.pix {
		out[i] = "0123456789abcdef"[v]
	}
	return map[string]any{"w": tvW, "h": tvH, "pix": string(out), "pal": 2, "beam": []int{e.done, e.line - tvTop}}
}
