package demos

import "testing"

// The circuit with three scrolls was built in the studio, not by a program
// of this package: circuits/c2_three_scrolls.json is the original.
func TestThreeScrolls(t *testing.T) {
	const name = "c2_three_scrolls"
	// visits runs it and counts how often the point comes to each of the three
	// centres (within 0.5 V of −2, 0 and +2 V), and how far it goes.
	visits := func(l lab, seconds float64) (n [3]int, lo, hi float64) {
		last, lo, hi := -1, 99.0, -99.0
		for range int(seconds * 1000) {
			l.run(1e-3)
			p := l.view("Three Scrolls")["p"].([]float32)
			for k := 0; k < len(p); k += 3 {
				if p[k+2] > 1e-3 {
					continue // (seen before)
				}
				x := float64(p[k])
				lo, hi = min(lo, x), max(hi, x)
				for i, c := range []float64{-2, 0, 2} {
					if i != last && x > c-0.5 && x < c+0.5 {
						n[i]++
						last = i
					}
				}
			}
		}
		return n, lo, hi
	}
	t.Run("three", func(t *testing.T) {
		l := load(t, name)
		if dead := l.rt.State().Dead; len(dead) > 0 {
			t.Errorf("dead wires: %+v", dead)
		}
		n, lo, hi := visits(l, 1)
		t.Logf("visits %v, X from %.2f to %.2f V", n, lo, hi)
		if n[0] < 5 || n[1] < 5 || n[2] < 5 || lo < -4 || hi > 4 {
			t.Errorf("visits %v, X from %.2f to %.2f V: want all three centres again and again", n, lo, hi)
		}
		for _, f := range l.rt.Check() {
			t.Errorf("check: %+v", f)
		}
	})
	// What the note says to try.
	t.Run("two", func(t *testing.T) {
		l := load(t, name)
		l.set("Left Threshold", "volts", -10)
		n, lo, hi := visits(l, 1)
		t.Logf("visits %v, X from %.2f to %.2f V", n, lo, hi)
		if n[0] != 0 || n[1] < 5 || n[2] < 5 {
			t.Errorf("visits %v: want only the middle and the right", n)
		}
	})
	t.Run("at rest", func(t *testing.T) {
		l := load(t, name)
		l.set("the knob", "ohms", 80e3)
		l.run(0.3)
		if _, lo, hi := visits(l, 0.05); hi-lo > 0.05 {
			t.Errorf("still moves from %.2f to %.2f V", lo, hi)
		}
	})
}
