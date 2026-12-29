package demos

import "testing"

// The analog Mandelbrot set was built in the studio, not by a program of
// this package: circuits/f4_analog_mandelbrot_set.json is the original.
// A whole picture takes 14 s of its time; the test moves the view so that
// the first two rows cross the body of the set, and compares them with
// the formula.
func TestAnalogMandelbrot(t *testing.T) {
	t.Parallel()
	l := load(t, "f4_analog_mandelbrot_set")
	if dead := l.rt.State().Dead; len(dead) > 0 {
		t.Errorf("dead wires: %+v", dead)
	}
	const width, top = 3.2, 0.4           // (not 0: there the set ends in a needle too thin for any voltage)
	l.set("Center real", "position", 0.4) // −0.5
	l.set("Center imaginary", "position", 0.5+(top-width/2)/5)
	l.set("Zoom width", "position", 0.88)
	const row = 64 * 34 / 10e3
	l.run(1e-3 + 2.05*row) // (the first millisecond: power-on reset)
	for _, f := range l.rt.Check() {
		t.Errorf("check: %+v", f)
	}
	pix := l.view("Mandelbrot Screen")["pix"].(string)
	inside, same := 0, 0
	for i := range 128 {
		a, b := -0.5+(float64(i%64)/63-0.5)*width, top-float64(i/64)/63*width
		x, y, n := 0.0, 0.0, 0
		for ; n < 32 && x*x+y*y <= 4; n++ {
			x, y = x*x-y*y+a, 2*x*y+b
		}
		if n == 32 {
			inside++
		}
		if (n == 32) == (pix[i] == '0') {
			same++
		}
	}
	t.Logf("%d of 128 points agree, %d are in the set", same, inside)
	if inside < 30 || same < 118 {
		t.Errorf("%d of 128 points agree with the formula (%d in the set)\n%s\n%s", same, inside, pix[:64], pix[64:128])
	}
}
