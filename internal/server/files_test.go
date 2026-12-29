package server

import "testing"

func TestCircuitNames(t *testing.T) {
	for _, n := range []string{"analog Mandelbrot 2.0", "Apfelmännchen", "with_underline", "a-b (copy)"} {
		if !validPatch.MatchString(n) {
			t.Errorf("%q refused", n)
		}
	}
	for _, n := range []string{"", ".hidden", "..", "../x", "a/b", `a\b`, "a:b", "a\nb"} {
		if validPatch.MatchString(n) {
			t.Errorf("%q accepted", n)
		}
	}
}
