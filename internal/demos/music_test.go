package demos

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Ruebennase/Deeptronics/internal/inside"
)

const synthScope = "A saw, B filtered, C envelope"

func cents(got, want float64) float64 { return 1200 * math.Log2(got/want) }
func halfTone(n int) float64          { return 261.6256 * math.Pow(2, float64(n)/12) }

// The synthesizer plays its tune, in tune, and falls silent at the rests.
func TestSynthTune(t *testing.T) {
	t.Parallel()
	l := load(t, "g1_synthesizer")
	const beat = 1.0 / 7
	l.run(beat * 1.3) // (into the second word)
	start := time.Now()
	for i, s := range strings.Fields(tune)[1:] {
		r := l.measure(synthScope, "A", 0.4*beat)
		if s == "." {
			l.want(fmt.Sprint("rest at ", i+1), r.Max-r.Min, 0, 0.05)
		} else {
			var half int
			fmt.Sscan(s, &half)
			l.want(fmt.Sprint("cents off at ", i+1), cents(r.Freq, halfTone(half)), 0, 10)
		}
		l.run(0.6 * beat)
	}
	t.Logf("%.1f s of music took %v", 31*beat, time.Since(start).Round(time.Millisecond))
}

// Every key of the computer keyboard gives its note; others give none.
func TestSynthKeys(t *testing.T) {
	t.Parallel()
	l := load(t, "g1_synthesizer")
	l.set("you play", "value", 1)
	l.run(4) // (what the tune struck dies away)
	press := func(k byte) {
		if err := l.rt.Event(l.id("keyboard"), "key", map[string]float64{"code": float64(k)}); err != nil {
			t.Fatal(err)
		}
		l.run(0.03)
	}
	press('Q')
	l.want("Q is no note", l.measure(synthScope, "C", 0.02).Max, 0, 0.3)
	for i, k := range []byte(pianoKeys) {
		press(k)
		l.want("cents off at "+string(k), cents(l.measure(synthScope, "A", 0.06).Freq, halfTone(i)), 0, 10)
		l.want("90 ms after the strike", l.measure(synthScope, "C", 0.01).Max, 5.5, 0.3)
	}
	loud := l.measure("speaker", "a", 0.05)
	l.run(4)
	quiet := l.measure("speaker", "a", 0.05)
	if a, b := loud.Max-loud.Min, quiet.Max-quiet.Min; a < 1 || b > 0.05*a {
		t.Errorf("struck %.3f V, four seconds later %.3f V", a, b)
	}
}

// The filter takes away the overtones: a low cutoff leaves little of a
// sawtooth, a high one nearly all.
func TestSynthFilter(t *testing.T) {
	t.Parallel()
	var was float64
	for _, x := range []float32{0.02, 0.1, 0.9} {
		l := load(t, "g1_synthesizer")
		l.set("sweep", "position", 0)
		l.set("resonance", "position", 0)
		l.set("cutoff", "position", x)
		l.set("you play", "value", 1)
		l.run(0.1)
		l.rt.Event(l.id("keyboard"), "key", map[string]float64{"code": 'K'})
		l.run(0.1)
		r := l.measure(synthScope, "B", 0.05)
		if d := r.Max - r.Min; d < 1.3*was {
			t.Errorf("cutoff %g leaves %.2f V, the one before %.2f V", x, d, was)
		} else {
			t.Logf("cutoff %g: %.2f V", x, d)
			was = d
		}
	}
}

// And it still plays when its parts are opened.
func TestSynthOpened(t *testing.T) {
	t.Parallel()
	for _, typ := range []string{"rom", "multiplier", "opamp"} {
		l := load(t, "g1_synthesizer")
		n := 0
		for _, nd := range l.rt.State().Nodes {
			if nd.Type == typ && nd.Label != "letter → note" {
				if _, err := inside.Look(l.rt, nd.ID); err != nil {
					t.Fatal(err)
				}
				if n++; typ == "opamp" {
					break // (one is enough)
				}
			}
		}
		l.run(1.25 / 7 * 1)
		l.run(1.05 / 7) // (the third word)
		start := time.Now()
		r := l.measure(synthScope, "A", 0.05)
		l.want(typ+" opened: cents off", cents(r.Freq, halfTone(4)), 0, 12)
		f := l.measure(synthScope, "B", 0.02)
		if f.Max-f.Min < 1 {
			t.Errorf("%s opened: the filter gives %.2f V", typ, f.Max-f.Min)
		}
		t.Logf("%d × %s opened: 0.07 s took %v", n, typ, time.Since(start).Round(time.Millisecond))
	}
}
