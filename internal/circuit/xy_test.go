package circuit

import (
	"math"
	"testing"
)

func xyPts(e *XYScope, now Time) [][3]float64 {
	p := e.View(now).(map[string]any)["p"].([]float32)
	var out [][3]float64
	for i := 0; i < len(p); i += 3 {
		out = append(out, [3]float64{float64(p[i]), float64(p[i+1]), float64(p[i+2])})
	}
	return out
}

// Two sines a quarter apart make a circle, although the two pins are
// sampled at different times (parts of a circuit solved apart).
func TestXYCircle(t *testing.T) {
	e := NewXYScope()
	const w = 2 * math.Pi * 1000
	end := FromSeconds(5e-3)
	for f := 0; f < 5; f++ { // five runs of 1 ms
		a, b := FromSeconds(float64(f)*1e-3), FromSeconds(float64(f+1)*1e-3)
		for x := a; x <= b; x += FromSeconds(3e-6) {
			e.Sample(0, x, 2*math.Cos(w*x.Seconds()), false)
		}
		for x := a; x <= b; x += FromSeconds(7.1e-6) {
			e.Sample(1, x, 2*math.Sin(w*x.Seconds()), false)
		}
		e.Flush(b)
	}
	pts := xyPts(e, end)
	if len(pts) < 300 {
		t.Fatalf("only %d points", len(pts))
	}
	for _, p := range pts {
		if r := math.Hypot(p[0], p[1]); math.Abs(r-2) > 0.01 {
			t.Fatalf("radius %.4f at %v, want 2", r, p)
		}
	}
	if n := e.seq; n > 5*1000 {
		t.Errorf("%d points for 5 rounds: too many", n)
	}
}

// Dots: one per rising Z, at the place before a jump that Z itself causes.
func TestXYDots(t *testing.T) {
	e := NewXYScope()
	e.Set([]float64{1, 2.5, 1})
	for pin := 0; pin < 3; pin++ {
		e.Sample(pin, 0, 0, true)
	}
	for k := 1; k <= 10; k++ {
		at := Time(k) * Millisecond
		e.Sample(2, at, 5, true)
		e.Sample(0, at, float64(k), true) // jumps with the clock
		e.Sample(1, at, float64(-k), true)
		e.Sample(2, at+Millisecond/2, 0, true)
		e.Flush(at + Millisecond*3/4)
	}
	pts := xyPts(e, 11*Millisecond)
	if len(pts) != 10 {
		t.Fatalf("%d dots, want 10", len(pts))
	}
	for i, p := range pts {
		if p[0] != float64(i) || p[1] != float64(-i) {
			t.Errorf("dot %d at %v, want %d, %d", i, p, i, -i)
		}
	}
}
