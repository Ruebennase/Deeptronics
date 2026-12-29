package demos

import (
	"math"
	"strings"
	"testing"

	"github.com/Ruebennase/Deeptronics/internal/circuit"
)

// typed sends keys to e6 (a text waits until the computer is ready).
func (l lab) typed(s string) {
	l.t.Helper()
	for _, c := range []byte(s) {
		if c == '\n' {
			c = 13
		}
		if err := l.rt.Event(l.id("keyboard"), "text", map[string]float64{"code": float64(c)}); err != nil {
			l.t.Fatal(err)
		}
	}
}

// screen is e6's text, without the spaces at the lines' ends.
func (l lab) screen() string {
	lines := l.view("picture")["lines"].([]string)
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// says: the screen has these lines, one after the other.
func (l lab) says(want string) {
	l.t.Helper()
	if s := l.screen(); !strings.Contains(s, want) {
		l.t.Errorf("the screen lacks %q:\n%s", want, s)
	}
}

func TestHomeComputer(t *testing.T) {
	const name = "e6_home_computer_1977"
	t.Run("start and BASIC", func(t *testing.T) {
		t.Parallel()
		l := load(t, name)
		if f := l.rt.Check(); len(f) > 0 {
			t.Errorf("Check: %v", f)
		}
		l.run(0.7)
		l.says("DEEPTRONICS")
		l.says("47103 BYTES FREE\n\nMICROSOFT BASIC V1.1\nCOPYRIGHT 1978 MICROSOFT")
		l.typed("HOME\n10 FOR I=1 TO 3\n20 PRINT I,I*I:NEXT\n30 A$=\"X\"+STR$(SQR(2)):PRINT A$;LEN(A$)\nLIST\nRUN\nPOKE -32768,40:?PEEK(32768):?1/0\n")
		l.run(2.4)
		l.says("LIST\n\n 10 FOR I=1 TO 3\n 20 PRINT I,I*I:NEXT\n 30 A$=\"X\"+STR$(SQR(2)):PRINT A$;LEN(A$)\nOK\nRUN\n 1             1\n 2             4\n 3             9\nX 1.41421356 12\n\nOK")
		l.says("POKE -32768,40:?PEEK(32768):?1/0\n 40\n\n?/0 ERROR\nOK")
	})
	t.Run("stop, reset, long lines", func(t *testing.T) {
		t.Parallel()
		l := load(t, name)
		l.run(0.7)
		l.typed("HOME\n10 N=N+1:GOTO 10\nRUN\n")
		l.run(0.8)
		l.rt.Event(l.id("keyboard"), "key", map[string]float64{"code": 3})
		l.run(0.3)
		l.says("BREAK IN  10\nOK")
		l.typed("?" + strings.Repeat("0", 25) + strings.Repeat("1", 25) + "\x08\x08\n" + "SAVE\n")
		l.run(0.9)
		l.says("?" + strings.Repeat("0", 25) + strings.Repeat("1", 14) + "\n" + strings.Repeat("1", 9) + "\n 1.11111111E+22\n\nOK\nSAVE\nNO CASSETTE RECORDER HERE\n\nOK")
		l.set("reset", "pressed", 1)
		l.run(0.01)
		l.set("reset", "pressed", 0)
		l.run(0.1)
		l.typed("LIST\n")
		l.run(0.4)
		l.says("LIST\n\n 10 N=N+1:GOTO 10\nOK")
	})
	t.Run("a longer program", func(t *testing.T) {
		t.Parallel()
		l := load(t, name)
		l.run(0.7)
		l.typed(`HOME
10 DIM A$(2):DEF FN Q(X)=X*X+1
20 FOR I=0 TO 2:READ A$(I):NEXT
30 INPUT "WHO";N$:GET K$
40 GOSUB 100:IF RND(1)>=1 THEN 60
50 PRINT TAB(5);FN Q(3);INT(7.9);MID$(N$,2,2);K$:INVERSE:?"I":NORMAL:END
60 STOP
100 FOR I=2 TO 0 STEP -1:PRINT A$(I);:NEXT:PRINT:RETURN
110 DATA UN,DEUX,"TR,OIS"
RUN
ANNA
Z`)
		l.run(3.5)
		l.says("WHO? ANNA\nTR,OISDEUXUN\n      10  7 NNZ\nI\n\nOK")
	})
	t.Run("coarse graphics", func(t *testing.T) {
		t.Parallel()
		l := load(t, name)
		l.run(0.7)
		l.typed("GR:COLOR=9:PLOT 3,5:COLOR=12:PLOT 3,4:VTAB 21:HTAB 5:PRINT \"HERE\"\n")
		l.run(1.2)
		v := l.view("picture")
		pix, lines := v["pix"].(string), v["lines"].([]string)
		at := func(x, y int) byte { return pix[y*280+x] }
		if at(3*7, 5*4) != '9' || at(3*7+6, 4*4+3) != 'c' || at(4*7, 5*4) != '0' || at(3*7, 6*4) != '0' {
			t.Errorf("blocks: %c %c %c %c", at(21, 20), at(27, 19), at(28, 20), at(21, 24))
		}
		if !strings.HasPrefix(lines[20], "    HERE ") {
			t.Errorf("the text below: %q", lines[19:])
		}
	})
	t.Run("fine graphics", func(t *testing.T) {
		t.Parallel()
		l := load(t, name)
		l.run(0.7)
		l.typed("HGR:HCOLOR=3\nHPLOT 0,0 TO 279,90 TO 100,150\nHCOLOR=5:HPLOT 11,100\nHCOLOR=2:HPLOT 20,120\nHPLOT 280,0\n")
		l.run(2.8)
		l.says("?FC ERROR") // (outside)
		pix := l.view("picture")["pix"].(string)
		// Both lines pass within a dot of where the ruler draws them.
		for _, s := range [][4]float64{{0, 0, 279, 90}, {279, 90, 100, 150}} {
			n := math.Abs(s[2] - s[0])
			for i := 0.0; i <= n; i++ {
				x, y := s[0]+(s[2]-s[0])*i/n, s[1]+(s[3]-s[1])*i/n
				ok := false
				for d := -1; d <= 1; d++ {
					if yy := int(math.Round(y)) + d; yy >= 0 && pix[yy*280+int(x)] != '0' {
						ok = true
					}
				}
				if !ok {
					t.Fatalf("no dot near %.0f, %.0f", x, y)
				}
			}
		}
		if a, b := pix[100*280+11], pix[120*280+20]; a != '9' || b != '3' {
			t.Errorf("orange and violet: %c %c", a, b)
		}
		if strings.Count(pix[:160*280], "0") < 160*280-1000 {
			t.Error("the rest should be black")
		}
	})
	t.Run("sound", func(t *testing.T) {
		t.Parallel()
		l := load(t, name)
		l.run(0.7)
		l.typed("PRINT \"\x07\"\n") // (as a string holds no bell, this one is typed)
		l.run(0.3)
		l.typed("CALL -1059\n") // $FBDD, the bell
		// It sounds for a tenth of a second at 1 kHz.
		best := 0.0
		for i := 0; i < 20; i++ {
			if r := l.measure("cone in or out", "q", 0.02); math.Abs(r.Freq-1000) < math.Abs(best-1000) {
				best = r.Freq
			}
		}
		l.want("the bell", best, 1000, 30)
	})
}

// The picture made from chips is the same, dot by dot, as the one the
// "picture" part of e6 makes from the same memory.
func TestPictureFromChips(t *testing.T) {
	l := load(t, "e7_picture_from_chips")
	if f := l.rt.Check(); len(f) > 0 {
		t.Errorf("Check: %v", f)
	}
	l.run(0.07)
	// The memory: the texts of the program (what counts is left out).
	mem := make([]uint32, 0x800)
	for i := 0x400; i < 0x800; i++ {
		mem[i] = 0xa0
	}
	words, err := circuit.Assemble(boardProgram+boardTexts(), 12)
	if err != nil {
		t.Fatal(err)
	}
	tab := strings.Index(asText(words), "\x04\x0a\xc1\xa0") // "A PICTURE …" at $40A
	for i := tab; words[i] != 0; i++ {
		at := int(words[i])<<8 | int(words[i+1])
		for i += 2; words[i] != 0; i++ {
			mem[at] = words[i]
			at++
		}
	}
	want := circuit.PictureOf(mem, false)
	tv := l.view("tv")
	pix, w := tv["pix"].(string), tv["w"].(int)
	h := len(pix) / w
	// Where on the television is it? Its first line of text tells.
	diff := func(x0, y0 int) (n int) {
		for y := 0; y < 192; y++ {
			line := y / 8
			if line == 10 { // (the flashing)
				continue
			}
			for x := 0; x < 280; x++ {
				if line == 13 && x >= 24*7 && x < 30*7 { // (the number that counts)
					continue
				}
				if (want[y*280+x] != 0) != (pix[(y+y0)*w+x+x0] != '0') {
					n++
				}
			}
		}
		return
	}
	best, bx, by := 1<<30, 0, 0
	for y0 := 0; y0 <= h-192; y0++ {
		for x0 := 30; x0 < 66; x0++ {
			if n := diff(x0, y0); n < best {
				best, bx, by = n, x0, y0
			}
		}
	}
	if best != 0 {
		t.Errorf("%d dots differ (picture at %d, %d)", best, bx, by)
	}
	if left, right := bx, w-280-bx; left < 40 || right < 40 || by < 15 || h-192-by < 15 {
		t.Errorf("the picture isn't in the middle: at %d, %d of %d x %d", bx, by, w, h)
	}
	// Nothing outside it.
	n := 0
	for i := range pix {
		if x, y := i%w, i/w; pix[i] != '0' && (x < bx || x >= bx+280 || y < by || y >= by+192) {
			n++
		}
	}
	if n > 0 {
		t.Errorf("%d dots outside the picture", n)
	}
	if r := l.measure("tv", "field", 0.12); math.Abs(r.Freq-60) > 0.2 {
		t.Errorf("%.2f pictures a second", r.Freq)
	}
	if r := l.measure("tv", "line", 0.002); math.Abs(r.Freq-15734) > 30 {
		t.Errorf("%.0f lines a second", r.Freq)
	}
}

func asText(w []uint32) string {
	b := make([]byte, len(w))
	for i, v := range w {
		b[i] = byte(v)
	}
	return string(b)
}
