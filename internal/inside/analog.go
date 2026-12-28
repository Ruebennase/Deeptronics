package inside

import (
	"fmt"
	"math"
)

func (p *plan) r(label, a, b string, ohms float64) {
	p.addWith("resistor", label, "a="+a+" b="+b, nil, val{"ohms": ohms})
}

func (p *plan) volts(label, net string, v float64) {
	p.addWith("supply", label, "+="+net, nil, val{"volts": v})
}

func timer555(p *plan) {
	p.speed(1)
	p.r("⅓", "vcc", "ctrl", 5000)
	p.r("⅓", "ctrl", "third", 5000)
	p.r("⅓", "third", "gnd", 5000)
	cmp := val{"volts": p.vdd, "dead band": 0.001}
	p.addWith("comparator", "above ⅔?", "+=thres -=ctrl out=over", nil, cmp)
	p.addWith("comparator", "below ⅓?", "+=third -=trig out=under", nil, cmp)
	// reset: below 0.7 V, or not wired, it holds the timer still.
	p.r("", "reset", "gnd", 1e6)
	p.volts("", "v07", 0.7)
	p.addWith("comparator", "reset?", "+=v07 -=reset out=stop", nil, cmp)
	p.gate("not", "notunder", "under")
	p.gate("and", "end", "over", "notunder") // (trig wins over thres)
	p.gate("or", "off", "end", "stop")
	p.addWith("srlatch", "", "s=under r=off q=q nq=nq", nil, nil)
	// The output reaches up to vcc, whatever the logic runs on.
	m := p.mos()
	p.addWith("nmos", "", "g=q d=lift s=gnd", nil, m)
	p.r("", "vcc", "lift", 2200)
	p.addWith("pmos", "pushes", "g=lift d=out s=vcc", nil, val{"threshold": 1, "gain": 0.007, "gate": 5e-12})
	p.addWith("nmos", "pulls", "g=lift d=out s=gnd", nil, val{"threshold": 1, "gain": 0.014, "gate": 5e-12})
	p.addWith("nmos", "empties", "g=nq d=disch s=gnd", nil, m)
}

// opamp: two stages and an output pair. The bandwidth follows from the
// input pair and the capacitor (gm/2πC), the slew rate from the current
// that has to charge it (I/C).
func opamp(p *plan) {
	v := p.part.Params
	hi, lo := float64(v["supply +"]), float64(v["supply -"])
	const amps = 200e-6 // shared by the input pair
	c := math.Min(math.Max(amps/(float64(v["slew"])*1e6), 1e-12), 100e-9)
	gm := 2 * math.Pi * float64(v["bandwidth"]) * c
	gain := math.Min(math.Max(gm*gm/amps, 1e-5), 0.1)
	fet := func(kind, label, g, d, s string, k float64) {
		p.addWith(kind, label, fmt.Sprintf("g=%s d=%s s=%s", g, d, s), nil, val{"threshold": 0.5, "gain": k, "gate": 2e-13})
	}
	p.volts("supply +", "V+", hi)
	p.volts("supply −", "V-", lo)
	fet("pmos", "sets the current", "bias", "bias", "V+", 5e-3)
	p.r("", "bias", "V-", (hi-lo-0.78)/amps)
	fet("pmos", "shared current", "bias", "tail", "V+", 5e-3)
	fet("pmos", "−", "-", "left", "tail", gain)
	fet("pmos", "+", "+", "right", "tail", gain)
	fet("nmos", "", "left", "left", "V-", 1e-3)
	fet("nmos", "", "left", "right", "V-", 1e-3)
	fet("pmos", "", "bias", "up", "V+", 25e-3)
	fet("nmos", "amplifies", "right", "down", "V-", 10e-3)
	p.addWith("diode", "", "a=up k=mid", nil, nil)
	p.addWith("diode", "", "a=mid k=down", nil, nil)
	p.addWith("capacitor", "slows it", "a=down b=z", nil, val{"farads": c})
	p.r("", "z", "right", 220)
	p.addWith("npn", "pushes", "b=up c=V+ e=e1", nil, nil)
	p.addWith("pnp", "pulls", "b=down c=V- e=e2", nil, nil)
	p.r("", "e1", "out", 22)
	p.r("", "e2", "out", 22)
}

func comparator(p *plan) {
	out := float64(p.part.Params["volts"])
	fet := func(kind, label, g, d, s string, vt, k float64) {
		p.addWith(kind, label, fmt.Sprintf("g=%s d=%s s=%s", g, d, s), nil, val{"threshold": vt, "gain": k, "gate": 5e-13})
	}
	p.volts("own supply +", "V+", 15)
	p.volts("own supply −", "V-", -15)
	p.volts("output high", "high", out)
	p.ground("0")
	fet("nmos", "sets the current", "bias", "bias", "V-", 0.5, 5e-3)
	p.r("", "V+", "bias", 30e3)
	fet("nmos", "shared current", "bias", "tail", "V-", 0.5, 5e-3)
	fet("nmos", "−", "-", "left", "tail", 0.5, 5e-3)
	fet("nmos", "+", "+", "right", "tail", 0.5, 5e-3)
	fet("pmos", "", "left", "left", "V+", 0.5, 2e-3)
	fet("pmos", "", "left", "right", "V+", 0.5, 2e-3)
	fet("pmos", "", "right", "y", "V+", 0.5, 5e-3)
	p.r("", "y", "0", 10e3)
	vt := math.Min(1.5, 0.3*out)
	fet("nmos", "", "y", "z", "0", vt, 0.02)
	p.r("", "high", "z", 2200)
	fet("pmos", "", "z", "out", "high", vt, 0.02)
	fet("nmos", "", "z", "out", "0", vt, 0.02)
}
