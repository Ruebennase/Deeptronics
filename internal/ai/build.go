package ai

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Ruebennase/Deeptronics/internal/graph"
)

// partSpec is a part in a "build" call.
type partSpec struct {
	Name, Type, Label, Note string
	Values                  map[string]float64
	Settings                map[string]string
}

// build places parts and wires them, all in one tool call. What can't be
// done is reported and the rest is done, so the model can mend it.
func (c *Copilot) build(parts []partSpec, wires [][]string, inside string) (string, string, error) {
	ids := map[string]string{}
	var errs []string
	x0, y0 := c.freeSpot(inside)
	for i, p := range parts {
		id, err := c.rt.AddNodeWith(p.Type, inside, x0+float64(i%6)*260, y0+float64(i/6)*200, p.Settings)
		if err != nil {
			errs = append(errs, p.Name+": "+err.Error())
			continue
		}
		ids[p.Name] = id
		if p.Label != "" {
			_ = c.rt.SetLabel(id, p.Label)
		}
		if p.Note != "" {
			_ = c.rt.SetNote(id, p.Note)
		}
		for k, v := range p.Values {
			if _, err := c.setParam(id, k, v); err != nil {
				errs = append(errs, p.Name+": "+err.Error())
			}
		}
	}
	made := 0
	for _, w := range wires {
		if len(w) != 2 {
			errs = append(errs, fmt.Sprintf("wire %v: give exactly two pins", w))
			continue
		}
		a, err1 := pinRef(w[0], ids)
		b, err2 := pinRef(w[1], ids)
		err := errors.Join(err1, err2)
		if err == nil {
			err = c.rt.JoinPins(a, b)
		}
		if err != nil {
			errs = append(errs, fmt.Sprintf("wire %s – %s: %v", w[0], w[1], err))
			continue
		}
		made++
	}
	time.Sleep(60 * time.Millisecond) // (the circuit runs a moment, so that the check sees it)
	res := toJSON(map[string]any{"ids": ids, "errors": errs, "check": c.rt.Check()})
	return res, fmt.Sprintf("built %d part(s) and %d wire(s)", len(ids), made), nil
}

// pinRef reads "name.pin" (pin names may contain dots: the first counts).
func pinRef(s string, ids map[string]string) (graph.PortEnd, error) {
	node, pin, ok := strings.Cut(s, ".")
	if !ok {
		return graph.PortEnd{}, fmt.Errorf("%q: write a pin as name.pin", s)
	}
	if id, ok := ids[node]; ok {
		node = id
	}
	return graph.PortEnd{Node: node, Port: pin}, nil
}

func (c *Copilot) measure(pins []string, seconds *float64) (string, string, error) {
	if len(pins) == 0 || len(pins) > 24 {
		return "", "measure", errors.New("name 1 to 24 pins")
	}
	d := 0.1
	if seconds != nil && *seconds > 0 {
		d = min(*seconds, 1000)
	}
	var ps []graph.Probe
	want := map[string]bool{}
	for _, s := range pins {
		e, err := pinRef(s, nil)
		if err != nil {
			return "", "measure", err
		}
		ps = append(ps, graph.Probe{Node: e.Node, Port: e.Port})
		want[e.Node] = true
	}
	res, ran, err := c.rt.Measure(ps, d, 8*time.Second)
	if err != nil {
		return "", "measure", err
	}
	sig := func(x float64) float64 { // four figures are plenty to read
		if x == 0 || math.IsNaN(x) || math.IsInf(x, 0) {
			return 0
		}
		m := math.Pow(10, 3-math.Floor(math.Log10(math.Abs(x))))
		return math.Round(x*m) / m
	}
	out := map[string]any{"ran_seconds": sig(ran)}
	volts := map[string]any{}
	for i, r := range res {
		v := map[string]any{"now": sig(r.Last), "mean": sig(r.Mean)}
		if r.Max-r.Min > 1e-3*math.Max(1, math.Abs(r.Mean)) {
			v["min"], v["max"], v["rms"] = sig(r.Min), sig(r.Max), sig(r.RMS)
			if r.Freq > 0 {
				v["hertz"] = sig(r.Freq)
			}
		}
		volts[pins[i]] = v
	}
	out["volts"] = volts
	now := c.rt.Look(want).Nodes // v: volts at each pin, i: amperes into each pin
	for _, n := range now {      // (an X-Y scope's thousand points say little as numbers: its ranges do)
		if m, ok := n.(map[string]any); ok {
			if x, ok := m["x"].(map[string]any); ok && x["xrange"] != nil {
				delete(x, "p")
			}
		}
	}
	out["parts_now"] = now
	s := fmt.Sprintf("measured %s", strings.Join(pins, ", "))
	if ran < 0.99*d {
		out["note"] = "the computer reached only ran_seconds in the time allowed"
	}
	return toJSON(out), clip(s, 70), nil
}
