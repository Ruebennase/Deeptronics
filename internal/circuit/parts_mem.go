package circuit

import (
	"fmt"
	"math/bits"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Memory is a RAM or a ROM. The data pin is a bus that the chip drives
// only while it is being read, so many chips can share it.
type Memory struct {
	chip
	addr, width int
	rom         bool
	after       int // how many pins come after the data (a screen's)
	data        []uint32
	last        uint32
	wrote       bool
}

// Pins of a Memory.
const (
	mAddr = iota
	mCS
	mRW
	mClk
	mData
)

// NewMemory: 2^addr words of width bits; init fills the start.
func NewMemory(addr, width int, rom bool, init []uint32) *Memory {
	m := &Memory{addr: addr, width: width, rom: rom, data: make([]uint32, 1<<addr)}
	copy(m.data, init)
	if rom {
		m.chip = newChip(din("addr", addr), din("cs", 1), dout("d", width))
	} else {
		m.chip = newChip(din("addr", addr), din("cs", 1), din("rw", 1), din("clk", 1), Pin{Name: "d", Class: Bidir, Bits: width, Right: true, Lazy: true})
	}
	return m
}
func (m *Memory) Eval(l *Logic) {
	cs := yes(l, mCS)
	l.Listen(cs && !m.rom && !yes(l, mRW) && yes(l, mClk))
	if !cs {
		l.OutZ(len(m.pins)-m.after-1, 0, 0, m.delay)
		return
	}
	a := l.In(mAddr)
	if m.rom {
		oe := uint32(0)
		if cs {
			oe = ^oe
			m.last = a
		}
		l.OutZ(2, m.data[a], oe, m.delay)
		return
	}
	read := yes(l, mRW)
	// Written while rw is 0 and the clock is 1 (or not wired): the last
	// value on the bus stays.
	if cs && !read && yes(l, mClk) {
		m.data[a] = l.In(mData)
		m.last, m.wrote = a, true
	}
	oe := uint32(0)
	if cs && read {
		oe = ^oe
		m.last, m.wrote = a, false
	}
	l.OutZ(mData, m.data[a], oe, m.delay)
}

// View shows the 64 words around the last one used.
func (m *Memory) View(Time) any {
	at := int(m.last) &^ 63
	if m.width > 8 {
		at = int(m.last) &^ 15
	}
	n := min(len(m.data), 64)
	if m.width > 8 {
		n = min(len(m.data), 16)
	}
	at = min(at, len(m.data)-n)
	return map[string]any{"at": at, "last": m.last, "wrote": m.wrote, "bits": m.width, "w": m.data[at : at+n : at+n]}
}

// Data gives the contents (for tests and for loading programs).
func (m *Memory) Data() []uint32 { return m.data }

// ParseWords reads memory contents: hexadecimal numbers separated by
// spaces or lines, "@1F0" moves to an address, ";" or "#" starts a remark.
func ParseWords(text string) ([]uint32, error) {
	var out []uint32
	at := 0
	for ln, line := range strings.Split(text, "\n") {
		if i := strings.IndexAny(line, ";#"); i >= 0 {
			line = line[:i]
		}
		for _, w := range strings.Fields(strings.ReplaceAll(line, ",", " ")) {
			if a, ok := strings.CutPrefix(w, "@"); ok {
				n, err := strconv.ParseUint(a, 16, 20)
				if err != nil {
					return nil, fmt.Errorf("line %d: %q is no address", ln+1, w)
				}
				at = int(n)
				continue
			}
			n, err := strconv.ParseUint(strings.TrimPrefix(w, "0x"), 16, 32)
			if err != nil {
				return nil, fmt.Errorf("line %d: %q is no hexadecimal number", ln+1, w)
			}
			for len(out) <= at {
				out = append(out, 0)
			}
			out[at] = uint32(n)
			at++
		}
	}
	return out, nil
}

// Terminal is a screen and keyboard on a computer's bus. Address 0:
// writing prints a character, reading takes the key typed next; address
// 1 reads 1 while a key is waiting.
type Terminal struct {
	chip
	text  []rune
	keys  []byte
	wrote bool
	took  bool
	pend  uint32
}

func NewTerminal() *Terminal {
	return &Terminal{chip: newChip(din("addr", 1), din("cs", 1), din("rw", 1), din("clk", 1), Pin{Name: "d", Class: Bidir, Bits: 8, Right: true})}
}
func (e *Terminal) Eval(l *Logic) {
	cs, read, on := yes(l, 1), yes(l, 2), yes(l, 3)
	// It acts at the end of the clock's high half, when the data is sure.
	if e.edgeDown(on) && !l.Start() {
		if e.wrote {
			e.print(rune(e.pend))
		}
		if e.took && len(e.keys) > 0 {
			e.keys = e.keys[1:]
		}
	}
	e.wrote = cs && !read && on && !l.Bit(0)
	e.took = cs && read && on && !l.Bit(0)
	if e.wrote {
		e.pend = l.In(4) & 0x7f
	}
	oe, v := uint32(0), uint32(0)
	if cs && read {
		oe = 0xff
		if l.Bit(0) {
			v = b2u(len(e.keys) > 0)
		} else if len(e.keys) > 0 {
			v = uint32(e.keys[0])
		}
	}
	l.OutZ(4, v, oe, e.delay)
}
func (e *Terminal) edgeDown(on bool) bool {
	down := e.clk && !on
	e.clk = on
	return down
}
func (e *Terminal) print(r rune) {
	switch {
	case r == '\r':
		r = '\n'
	case r == 12:
		e.text = e.text[:0]
		return
	case r == 8:
		if n := len(e.text); n > 0 {
			e.text = e.text[:n-1]
		}
		return
	case r != '\n' && r < 32:
		return
	}
	e.text = append(e.text, r)
	if len(e.text) > 2000 {
		e.text = append(e.text[:0], e.text[1000:]...)
	}
}
func (e *Terminal) Event(name string, args map[string]float64) error {
	if name != "key" {
		return fmt.Errorf("a terminal knows no %q", name)
	}
	if len(e.keys) < 64 {
		e.keys = append(e.keys, byte(args["code"]))
	}
	return nil
}
func (e *Terminal) View(Time) any {
	t := string(e.text)
	if !utf8.ValidString(t) {
		t = "?"
	}
	return map[string]any{"text": t}
}

// Video is a screen with its own memory: a RAM of one byte per pixel that
// the computer writes like any other, and that is shown as a picture. The
// low four bits are the colour, row by row from the top left.
//
// 60 times a second it takes over the finished picture and raises "frame":
// from then on a program has until the next one to change things, and
// nobody sees it half done.
type Video struct {
	Memory
	side  int
	shown []uint32 // the picture as of the last frame
	next  Time
	at    time.Time // when that was, by the clock on the wall
}

const (
	vFrame    = mData + 1
	framesPer = 60 // a second
	frameHigh = 1.5e-3
)

// NewVideo: side (32, 64, 128) pixels in both directions.
func NewVideo(side int) *Video {
	addr := bits.Len(uint(side*side - 1))
	e := &Video{Memory: *NewMemory(addr, 8, false, nil), side: side, shown: make([]uint32, side*side)}
	e.chip = newChip(append(e.pins, dout("frame", 1))...)
	e.after = 1
	return e
}
func (e *Video) Eval(l *Logic) {
	e.Memory.Eval(l)
	now, period := l.Now(), FromSeconds(1.0/framesPer)
	if e.next == 0 {
		e.next = now + period
	}
	for e.next <= now {
		e.next += period
		copy(e.shown, e.data)
		e.at = time.Now()
	}
	// The pulse stands at the beginning of each frame but the first.
	fall := e.next - period + FromSeconds(frameHigh)
	on := !e.at.IsZero() && now < fall
	l.Out(vFrame, b2u(on), 1)
	if on {
		l.Wake(fall)
	} else {
		l.Wake(e.next)
	}
}

// View gives the colours as one hexadecimal digit per pixel. In slow
// motion or paused a frame takes ages: then it is the memory as it is now,
// so that you see each pixel appear as it is written.
func (e *Video) View(Time) any {
	from := e.shown
	if time.Since(e.at) > 150*time.Millisecond {
		from = e.data
	}
	pix := make([]byte, len(from))
	for i, v := range from {
		pix[i] = "0123456789abcdef"[v&15]
	}
	return map[string]any{"w": e.side, "h": e.side, "pix": string(pix)}
}
