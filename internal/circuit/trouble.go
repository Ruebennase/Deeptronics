package circuit

import (
	"fmt"
	"math"
)

// What real parts stand. Nothing breaks here: a part that would says so.

func amps(i float64) string {
	i = math.Abs(i)
	if i < 1 {
		return fmt.Sprintf("%.3g mA", i*1e3)
	}
	return fmt.Sprintf("%.3g A", i)
}

func (e *Resistor) Trouble() string {
	if p := e.i * e.i / e.g; p > 1.05*e.watts {
		return fmt.Sprintf("too hot: %.2g W, it stands %.2g W", p, e.watts)
	}
	return ""
}

func (e *Diode) Trouble() string {
	switch {
	case e.light && e.avg > 0.031:
		return amps(e.avg) + " would burn out this LED (20 mA is plenty): put a resistor in series"
	case !e.light && e.i > 1:
		return amps(e.i) + " is too much for a small diode (1 A)"
	case e.zener && -e.i*e.vz > 0.5:
		return fmt.Sprintf("too hot: %.2g W, it stands 0.5 W", -e.i*e.vz)
	}
	return ""
}

func (e *BJT) Trouble() string {
	if math.Abs(e.ic) > 0.5 {
		return amps(e.ic) + " is too much for a small transistor (500 mA)"
	}
	if math.Abs(e.ib) > 0.1 {
		return amps(e.ib) + " into the base: it needs a resistor in series"
	}
	return ""
}

func (e *Battery) Trouble() string {
	if math.Abs(e.i) > 4 {
		return "nearly a short circuit: " + amps(e.i)
	}
	return ""
}

func (e *Supply) Trouble() string {
	if math.Abs(e.i) > 10 {
		return "a short circuit: " + amps(e.i)
	}
	return ""
}

func (e *Lamp) Trouble() string {
	if e.heat > 1.7 {
		return "too bright: the filament would burn out soon"
	}
	return ""
}

// Which pins have no path between them (see Isolated).

func (e *Transformer) Groups() [][]int { return [][]int{{0, 1}, {2, 3}} }
func (e *Transformer) Refers() []int   { return nil }
func (e *Relay) Groups() [][]int       { return [][]int{{0, 1}, {2, 3, 4}} }
func (e *Relay) Refers() []int         { return nil }
func (e *OpAmp) Groups() [][]int       { return [][]int{{0}, {1}, {2}} }
func (e *OpAmp) Refers() []int         { return []int{2} }
func (e *Comparator) Groups() [][]int  { return [][]int{{0}, {1}, {2}} }
func (e *Comparator) Refers() []int    { return []int{2} }
func (e *Supply) Groups() [][]int      { return [][]int{{0}} }
func (e *Supply) Refers() []int        { return []int{0} }
