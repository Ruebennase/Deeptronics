package circuit

import (
	"strings"
	"testing"
)

func TestFont(t *testing.T) {
	draw := func(ch int) (out []string) {
		for _, d := range Font[ch*8 : ch*8+8] {
			s := ""
			for x := 0; x < 7; x++ {
				s += string(".#"[d>>x&1])
			}
			out = append(out, s)
		}
		return
	}
	for ch, want := range map[int]string{'A' - 64: "..####. .#...#. .#...#. .#...#. .#####. .#...#. .#...#. .......",
		'7': ".#####. .....#. ....##. ....#.. ...##.. ...#... ...#... ......."} {
		if got := strings.Join(draw(ch), " "); got != want {
			t.Errorf("character %d: %s", ch, got)
		}
	}
	if s := strings.Join(draw(' '), ""); strings.Contains(s, "#") {
		t.Error("the space has dots")
	}
}

func TestPicture(t *testing.T) {
	// The first and last address of the known lines of text.
	for n, at := range map[int]int{0: 0, 1: 0x80, 7: 0x380, 8: 0x28, 16: 0x50, 23: 0x3d0} {
		if TextLine(n) != at {
			t.Errorf("line %d at %x, want %x", n, TextLine(n), at)
		}
	}
	b := newBench(t)
	p := NewPicture()
	b.add("addr", NewLogicIn(16), []string{"a"}, 0x7d0) // line 23
	b.add("d", NewLogicIn(8), []string{"d"}, 0xc1)
	b.add("rw", NewLogicIn(1), []string{"rw"}, 0)
	b.add("text", NewLogicIn(1), []string{"t"}, 1)
	b.add("on", NewLogicIn(1), []string{"on"}, 1)
	pins := make([]string, len(p.Pins()))
	for i, d := range p.Pins() {
		pins[i] = map[string]string{"addr": "a", "rw": "rw", "text": "t", "d": "d", "fine": "on"}[d.Name]
	}
	b.add("p", p, pins, 100e-9)
	b.start()
	b.run(1e-6)
	if l := p.Text(); l[23] != "A"+strings.Repeat("@", 39) {
		t.Errorf("text: %q", l[23])
	}
	// Fine graphics: line 1 of dots is at $2400. Violet, green, blue,
	// orange alone; two together white.
	p.text, p.fine = false, true
	copy(p.data[0x2400:], []uint32{0x01, 0x01, 0x81, 0x81, 0x06})
	row := p.Dots(0)[picW:]
	for x, c := range map[int]byte{0: 3, 7: 12, 14: 6, 21: 9, 28: 0, 29: 15, 30: 15, 31: 0, 1: 0} {
		if row[x] != c {
			t.Errorf("dot %d has the colour %d, want %d", x, row[x], c)
		}
	}
}

func TestKeyboard(t *testing.T) {
	b := newBench(t)
	k := NewKeyboard()
	b.add("wait", NewLogicIn(1), []string{"w"}, 0)
	b.add("k", k, []string{"w", "key", "new"})
	b.start()
	send := func(name, s string) {
		t.Helper()
		for _, c := range []byte(s) {
			if err := k.Event(name, map[string]float64{"code": float64(c)}); err != nil {
				t.Error(err)
			}
		}
	}
	if k.Event("text", map[string]float64{"code": 200}) == nil {
		t.Error("code 200 should be refused")
	}
	send("text", "aB\n")
	if string(k.queue) != "AB\r" {
		t.Errorf("queue %q", k.queue)
	}
	send("key", "\x03")
	if len(k.queue) != 0 || string(k.press) != "\x03" {
		t.Error("a key pressed by hand should drop the text still waiting")
	}
}

// Without pulses the picture runs; with them it stands: a dot that is
// bright at the same time in each line makes a vertical line.
func TestTV(t *testing.T) {
	b := newBench(t)
	tv := NewTV()
	b.add("line", NewClockGen(), []string{"h"}, 15734, 0.05, 1)
	b.add("dot", NewClockGen(), []string{"p"}, 15734, 0.4, 1)
	b.add("tv", tv, []string{"p", "h", ""})
	b.start()
	b.run(0.04)
	pix := tv.View(FromSeconds(0.04)).(map[string]any)["pix"].(string)
	// A clock is low first: the pulse comes after 95 % of a cycle, "dot" is
	// bright from 60 % of the next on, (41.3 - 9.5) us later at 0.14 us each.
	for y := 50; y < 200; y++ {
		if x := strings.Index(pix[y*tvW:(y+1)*tvW], "f"); x < 226 || x > 230 {
			t.Fatalf("line %d is bright from %d, want 228", y, x)
		}
	}
}

func TestAssemblerOverlap(t *testing.T) {
	_, err := Assemble(" .org $FF10\n NOP\n NOP\n .org $FF11\n NOP\n", 8)
	if err == nil || !strings.Contains(err.Error(), "already taken") {
		t.Errorf("got %v", err)
	}
	if c, ok := OpcodeOf("LDA", "#"); !ok || c != 0xa9 {
		t.Errorf("LDA #: %x %v", c, ok)
	}
}
