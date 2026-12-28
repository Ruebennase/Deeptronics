package circuit

import "testing"

func TestMultiplier(t *testing.T) {
	for _, c := range [][3]float64{{5, 4, 2}, {-5, 4, -2}, {-6, -5, 3}, {10, 10, 10}, {20, 20, 11}, {0, 7, 0}} {
		b := newBench(t)
		b.add("x", NewSupply(), []string{"x"}, c[0])
		b.add("y", NewSupply(), []string{"y"}, c[1])
		b.add("m", NewMultiplier(), []string{"x", "y", "p"}, 10, 11, 1e6)
		b.add("r", NewResistor(), []string{"p", "0"}, 1e6)
		b.start()
		b.run(1e-3)
		b.near("product", b.v("p"), c[2], 2e-3)
	}
}

// A sine squared is half as high, twice as fast and never below 0.
func TestMultiplierSquare(t *testing.T) {
	b := newBench(t)
	b.add("g", NewGenerator(), []string{"0", "x"}, 0, 1000, 10, 0, 0.5, 1)
	b.add("m", NewMultiplier(), []string{"x", "x", "p"}, 10, 11, 1e6)
	b.add("r", NewResistor(), []string{"p", "0"}, 1e6)
	b.start()
	b.run(2e-3)
	r := b.freq("p", 5e-3)
	b.near("frequency", r.Freq, 2000, 5)
	b.near("mean", r.Mean, 5, 0.05)
	b.near("lowest", r.Min, 0, 0.1)
}

func TestAnalogSwitch(t *testing.T) {
	for _, c := range [][3]float64{{5, 0, 1}, {0, 0, 0}, {5, 1, 0}, {0, 1, 1}} { // control, closed when 0, is it closed
		b := newBench(t)
		b.add("v", NewSupply(), []string{"in"}, 3)
		b.add("c", NewSupply(), []string{"c"}, c[0])
		b.add("s", NewAnalogSwitch(), []string{"in", "c", "out"}, 100, 2, c[1])
		b.add("r", NewResistor(), []string{"out", "0"}, 900)
		b.start()
		b.run(1e-3)
		b.near("behind the switch", b.v("out"), 2.7*c[2], 1e-3)
	}
}
