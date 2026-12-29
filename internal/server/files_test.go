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

func TestOwnName(t *testing.T) {
	for host, want := range map[string]bool{"localhost:8770": true, "127.0.0.1:8770": true, "[::1]:8770": true, "192.168.1.5:80": true, "mac.local:8770": true, "evil.example:8770": false, "localhost.evil.example": false} {
		if ownName(host) != want {
			t.Errorf("%s: %v", host, !want)
		}
	}
	if !loopback("127.0.0.1:5") || !loopback("[::1]:5") || loopback("192.168.1.5:5") {
		t.Error("loopback")
	}
}
