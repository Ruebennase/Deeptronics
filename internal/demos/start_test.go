package demos

import (
	"fmt"
	"testing"
)

// A circuit starts the same way every time (nothing rebuilds it in the
// background just after it was loaded).
func TestSameStart(t *testing.T) {
	first := ""
	for i := range 20 {
		l := load(t, "f4_analog_mandelbrot_set")
		l.run(3e-4)
		s := ""
		for _, n := range []string{"Pixel timing", "Pixel column", "Pixel row", "Escape time", "Next x", "Next y"} {
			s += fmt.Sprint(n, l.volts(n), " ")
		}
		if first == "" {
			first = s
		}
		if s != first {
			t.Fatalf("start %d differs:\n%s\n%s", i, first, s)
		}
	}
}
