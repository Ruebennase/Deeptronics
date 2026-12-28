package inside

import (
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"time"

	"github.com/Ruebennase/Deeptronics/internal/circuit"
	"github.com/Ruebennase/Deeptronics/internal/graph"
)

// analogPart: these parts are compared by their own tests (inside_test.go).
var analogPart = map[string]bool{"timer555": true, "opamp": true, "comparator": true,
	"crystal": true, "analogswitch": true, "multiplier": true}

// Compare runs a group side by side with the part it is meant to be, both
// given the same inputs, changed at random one at a time, and says where
// they differ first ("" nowhere). It is for digital parts.
func Compare(group graph.Doc, part graph.NodeDoc, vdd float64, steps int) (string, error) {
	if part.Type == "seven" {
		return "", fmt.Errorf("a display has no outputs to compare: look at its bars")
	}
	if analogPart[part.Type] {
		return "", fmt.Errorf("only digital parts can be compared this way: measure both")
	}
	in, out, err := graph.TypePortsWith(part.Type, part.Settings)
	if err != nil {
		return "", err
	}
	if len(group.Nodes) == 0 || group.Nodes[0].Type != graph.ClusterType {
		return "", fmt.Errorf("the first node must be the group")
	}
	// A bench: one input part per pin, both circuits on it.
	d := graph.Doc{Sim: graph.SimDoc{Vdd: vdd}}
	inGroup := map[string]bool{}
	g := group.Nodes[0].ID
	for i, nd := range group.Nodes {
		if i > 0 && nd.Parent == "" {
			return "", fmt.Errorf("a part lies outside the group")
		}
		if nd.Parent == g && nd.Type == graph.CinType {
			inGroup[nd.Label] = true
		}
		if nd.Parent == g && nd.Type == graph.CoutType {
			inGroup["out:"+nd.Label] = true
		}
		nd.ID, nd.Closed = "g"+nd.ID, nil
		if i == 0 {
			nd.Parent = ""
		} else {
			nd.Parent = "g" + nd.Parent
		}
		d.Nodes = append(d.Nodes, nd)
	}
	for _, w := range group.Wires {
		d.Wires = append(d.Wires, graph.Wire{From: "g" + w.From, Out: w.Out, To: "g" + w.To, In: w.In})
	}
	g = "g" + g
	part.ID, part.Parent, part.Off = "part", "", nil
	d.Nodes = append(d.Nodes, part)
	type pin struct {
		name, id string
		bits     int
		v        uint32
	}
	add := func(typ, id string, bits int) {
		d.Nodes = append(d.Nodes, graph.NodeDoc{ID: id, Type: typ, Settings: set{"bits": strconv.Itoa(bits)}})
	}
	var ins, outs []pin
	missing := []string{}
	for _, q := range in {
		if q.Kind != graph.Pin {
			continue
		}
		if !inGroup[q.Name] {
			missing = append(missing, q.Name+" (left)")
			continue
		}
		id := "in" + strconv.Itoa(len(ins))
		add("input", id, q.Width())
		ins = append(ins, pin{q.Name, id, q.Width(), 0})
		d.Wires = append(d.Wires, graph.Wire{From: id, Out: "y", To: g, In: q.Name}, graph.Wire{From: id, Out: "y", To: "part", In: q.Name})
	}
	for _, q := range out {
		if !inGroup["out:"+q.Name] {
			missing = append(missing, q.Name+" (right)")
			continue
		}
		id := strconv.Itoa(len(outs))
		for _, side := range [][2]string{{"p", "part"}, {"q", g}} {
			add("hexdisplay", side[0]+id, q.Width())
			add("pulldown", side[0]+"down"+id, q.Width()) // (what lets go of the wire reads 0)
			d.Wires = append(d.Wires, graph.Wire{From: side[1], Out: q.Name, To: side[0] + id, In: "a"}, graph.Wire{From: side[1], Out: q.Name, To: side[0] + "down" + id, In: "y"})
			if part.Type == "ram" { // d goes both ways: written through a buffer
				add("tristate", side[0]+"write", q.Width())
				d.Wires = append(d.Wires, graph.Wire{From: side[0] + "write", Out: "y", To: side[0] + id, In: "a"}, graph.Wire{From: "data", Out: "y", To: side[0] + "write", In: "a"},
					graph.Wire{From: "towrite", Out: "y", To: side[0] + "write", In: "en"})
			}
		}
		outs = append(outs, pin{q.Name, id, q.Width(), 0})
		if part.Type == "ram" {
			add("input", "data", q.Width())
			add("input", "towrite", 1)
		}
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("the group has no pin %s", strings.Join(missing, ", "))
	}
	rt := graph.NewRuntime(48000)
	defer rt.Close()
	if err := rt.Load(d); err != nil {
		return "", err
	}
	delay := float64(part.Params["delay"])
	if delay <= 0 {
		delay = 10e-9
	}
	limit := time.Now().Add(20 * time.Second)
	settle := func() { rt.Sim().Run(circuit.FromSeconds(12*delay+300e-9), time.Until(limit)) }
	read := func(id string) uint32 {
		x, _ := rt.Look(map[string]bool{id: true}).Nodes[id].(map[string]any)["x"].(map[string]any)
		v, _ := x["v"].(uint32)
		return v
	}
	change := func(q *pin, v uint32) {
		q.v = v
		_ = rt.SetParam(q.id, "value", float32(v))
		settle()
	}
	at := map[string]*pin{}
	for i := range ins {
		at[ins[i].name] = &ins[i]
	}
	// A known start: cleared, or for a latch without that a 0 written.
	settle()
	for _, n := range []string{"clr", "r", "en"} {
		if q := at[n]; q != nil && q.bits == 1 && (n == "clr" || part.Type == "srlatch" || part.Type == "dlatch") {
			change(q, 1)
			change(q, 0)
			break
		}
	}
	rnd := rand.New(rand.NewSource(1))
	did := []string{}
	for k := 0; k < steps; k++ {
		if time.Now().After(limit) {
			if k < 20 {
				return "", fmt.Errorf("the circuit runs too slowly to compare it")
			}
			break
		}
		q := &ins[rnd.Intn(len(ins))]
		if c := at["clk"]; c != nil && rnd.Intn(2) == 0 {
			q = c
		}
		v := rnd.Uint32() & (1<<q.bits - 1)
		switch {
		case q.bits > 24: // (values travel as float32)
			v &= 0xffffff << (rnd.Intn(q.bits-24) + 1)
		case q.name == "clk" || q.bits == 1 && v == q.v && rnd.Intn(2) == 0:
			v = 1 - q.v
		}
		switch q.name {
		case "clr", "set", "load":
			if rnd.Intn(4) > 0 {
				v = 0
			}
		case "s", "r": // (both 1 is not allowed)
			if part.Type == "srlatch" && at["s"].v+at["r"].v > 0 {
				v = 0
			}
		}
		if part.Type == "ram" {
			change(at["clk"], 0)
			w := rnd.Intn(2)
			if q.name == "rw" || q.name == "clk" {
				q = at["addr"]
				v = rnd.Uint32() & (1<<q.bits - 1)
			}
			change(at["rw"], 1)
			change(q, v)
			if w == 1 {
				change(at["rw"], 0)
				_ = rt.SetParam("data", "value", float32(rnd.Uint32()&(1<<outs[0].bits-1)))
				_ = rt.SetParam("towrite", "value", 1)
				settle()
				change(at["clk"], 1)
				change(at["clk"], 0)
				_ = rt.SetParam("towrite", "value", 0)
				change(at["rw"], 1)
			}
		} else {
			change(q, v)
		}
		did = append(did, fmt.Sprintf("%s=%d", q.name, q.v))
		for _, o := range outs {
			if a, b := read("p"+o.id), read("q"+o.id); a != b {
				var now []string
				for _, i := range ins {
					now = append(now, fmt.Sprintf("%s=%d", i.name, i.v))
				}
				return fmt.Sprintf("after %d changes, with %s (the last: %s), %s is %d but should be %d", k+1, strings.Join(now, " "), strings.Join(did[max(0, len(did)-4):], ", "), o.name, b, a), nil
			}
		}
	}
	return "", nil
}

// OpenAll opens the parts of a group too, and theirs, down to the
// transistors (levels: how far at most).
func OpenAll(d graph.Doc, vdd float64, levels int) (graph.Doc, error) {
	return openLevels(d, vdd, levels, func(graph.NodeDoc) bool { return true })
}
func openLevels(d graph.Doc, vdd float64, levels int, want func(graph.NodeDoc) bool) (graph.Doc, error) {
	for l := 0; l < levels; l++ {
		var next graph.Doc
		any := false
		wired := map[string]map[string]bool{}
		for _, w := range d.Wires {
			for _, e := range [2][2]string{{w.To, w.In}, {w.From, "out:" + w.Out}} {
				if wired[e[0]] == nil {
					wired[e[0]] = map[string]bool{}
				}
				wired[e[0]][e[1]] = true
			}
		}
		next.Sim, next.Wires = d.Sim, d.Wires
		for _, nd := range d.Nodes {
			if _, ok := plans[nd.Type]; !ok || !want(nd) {
				next.Nodes = append(next.Nodes, nd)
				continue
			}
			if wired[nd.ID] == nil {
				wired[nd.ID] = map[string]bool{}
			}
			g, err := Open(nd, wired[nd.ID], vdd)
			if err != nil {
				return d, fmt.Errorf("%s: %w", nd.Type, err)
			}
			any = true
			for i, x := range g.Nodes {
				if i == 0 {
					x.ID, x.Parent = nd.ID, nd.Parent
				} else {
					x.ID = nd.ID + "/" + x.ID
					if x.Parent == root {
						x.Parent = nd.ID
					}
				}
				next.Nodes = append(next.Nodes, x)
			}
			for _, w := range g.Wires {
				next.Wires = append(next.Wires, graph.Wire{From: nd.ID + "/" + w.From, Out: w.Out, To: nd.ID + "/" + w.To, In: w.In})
			}
		}
		d = next
		if !any {
			break
		}
	}
	return d, nil
}
