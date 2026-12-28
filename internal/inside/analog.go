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

// crystal: the same mass, spring and friction the part works with. The
// small capacitor gets the part's nudge, or it would never begin.
func crystal(p *plan) {
	v := p.part.Params
	w, c := 2*math.Pi*float64(v["hertz"]), float64(v["motion"])
	l := 1 / (w * w * c)
	p.addWith("inductor", "mass", "a=a b=1", nil, val{"henries": l, "ohms": 0})
	p.addWith("capacitor", "stiffness", "a=1 b=2", nil, val{"farads": c, "start": 0.02})
	p.r("friction", "2", "b", w*l/float64(v["quality"]))
	p.addWith("capacitor", "the plates", "a=a b=b", nil, val{"farads": float64(v["plates"])})
}

// analogSwitch: at ±15 V on the gates the two transistors' conductances
// add up to gain·(30 V − 2·threshold), whatever the signal.
func analogSwitch(p *plan) {
	v := p.part.Params
	const vt = 1.0
	p.volts("own supply +", "V+", 15)
	p.volts("own supply −", "V-", -15)
	p.volts("threshold", "level", float64(v["threshold"]))
	p.addWith("comparator", "1 or 0?", "+=on -=level out=high", nil, val{"volts": 15, "dead band": 0.1})
	small := val{"threshold": vt, "gain": 0.01, "gate": 1e-13}
	fet := func(kind, label, g, d, s string, v val) {
		p.addWith(kind, label, fmt.Sprintf("g=%s d=%s s=%s", g, d, s), nil, v)
	}
	fet("pmos", "shifts to ±15 V", "high", "not", "V+", small)
	p.r("", "not", "V-", 22e3)
	fet("pmos", "", "not", "yes", "V+", small)
	fet("nmos", "turns it round", "not", "yes", "V-", small)
	n, q := "yes", "not"
	if v["closed"] >= 0.5 {
		n, q = q, n
	}
	pass := val{"threshold": vt, "gain": 1 / (float64(v["ohms"]) * (30 - 2*vt)), "gate": 1e-13}
	fet("nmos", "low voltages", n, "a", "b", pass)
	fet("pmos", "high voltages", q, "a", "b", pass)
}

// multiplier: a Gilbert cell. With x = X/(R·I) the share X shifts, and y
// likewise, the outer currents differ by 2·I·x·y.
func multiplier(p *plan) {
	v := p.part.Params
	const (
		amps  = 1e-3
		re    = 22e3 // turns X and Y into currents
		rc    = 3e3
		r1    = 30e3
		trims = 1.034 // what base currents and the like take away: set as at the factory, by measuring
	)
	p.volts("own supply +", "V+", 18)
	p.volts("own supply −", "V-", -18)
	p.volts("a quiet voltage", "top", 13.5)
	p.ground("0")
	npn := func(label, b, c, e string) {
		p.addWith("npn", label, fmt.Sprintf("b=%s c=%s e=%s", b, c, e), nil, val{"beta": 1000})
	}
	for _, s := range []string{"X", "Y"} {
		x := s == "X"
		in, zero := s, "0"
		if !p.wired(s) {
			p.r("", in, "0", 1000)
		}
		npn(s, in, map[bool]string{true: "log1", false: "tail1"}[x], s+"e1")
		npn("0", zero, map[bool]string{true: "log2", false: "tail2"}[x], s+"e2")
		p.r(s+" shifts the current", s+"e1", s+"e2", re)
		for _, e := range []string{"e1", "e2"} {
			p.addWith("current", "", "-="+s+e+" +=V-", nil, val{"amps": amps})
		}
	}
	npn("log", "top", "top", "log1")
	npn("log", "top", "top", "log2")
	npn("", "log2", "c1", "tail1")
	npn("", "log1", "c2", "tail1")
	npn("", "log1", "c1", "tail2")
	npn("", "log2", "c2", "tail2")
	p.r("", "V+", "c1", rc)
	p.r("", "V+", "c2", rc)
	p.r("", "c1", "m", r1)
	p.r("", "c2", "p", r1)
	const all = re + 2*0.02585/amps
	r2 := all * all * amps * (r1 + rc) / (2 * rc * float64(v["unit"])) * trims
	c := 1 / (2 * math.Pi * r2 * float64(v["bandwidth"]))
	p.r("sets the unit", "m", "out", r2)
	p.r("", "p", "0", r2)
	p.addWith("capacitor", "", "a=m b=out", nil, val{"farads": math.Max(c, 1e-15)})
	p.addWith("capacitor", "", "a=p b=0", nil, val{"farads": math.Max(c, 1e-15)})
	lim := float64(v["limit"])
	p.addWith("opamp", "the difference", "+=p -=m out=out", nil, val{"supply +": lim, "supply -": -lim,
		"bandwidth": math.Min(1e9, 10*(1+r2/(r1+rc))*float64(v["bandwidth"])), "slew": 1000})
}
