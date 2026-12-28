package demos

import (
	"fmt"

	"github.com/Ruebennase/Deeptronics/internal/graph"
)

// Library is the groups the studio comes with ("Saved clusters" in the
// finder): blocks taken out of the shipped circuits. from: the circuit,
// label: the group's name there.
var Library = []struct{ Name, from, label string }{ // (THAT's elements are added in that.go)
	{"NAND from transistors", "b2_nand_from_transistors", "NAND from 4 transistors"},
	{"Half adder", "e1_adder_from_gates", "half adder"},
	{"Full adder", "e1_adder_from_gates", "ones"},
	{"ALU 8 bit from gates", "e2_alu_from_gates", "ALU from gates"},
	{"Decimal digit", "d1_counter_00_to_99", "ones"},
	{"Divide by 32768", "d2_quartz_watch", "÷ 32 768"},
	{"Watch motor driver", "d2_quartz_watch", "motor driver"},
	{"AM transmitter", "a8_radio", "transmitter"},
}

// MakeGroup takes library group i out of its circuit.
func MakeGroup(i int) (graph.Doc, error) {
	l := Library[i]
	if build := analogParts[l.Name]; build != nil {
		b := &B{rt: graph.NewRuntime(48000), y: map[string]float64{}}
		defer b.rt.Close()
		id := build(b, l.Name)
		if b.Err != nil {
			return graph.Doc{}, b.Err
		}
		g, err := b.rt.Export(id)
		g.Name = l.Name
		return g, err
	}
	for _, d := range All {
		if d.Name != l.from {
			continue
		}
		doc, err := Make(d)
		if err != nil {
			return graph.Doc{}, err
		}
		rt := graph.NewRuntime(48000)
		defer rt.Close()
		if err := rt.Load(doc); err != nil {
			return graph.Doc{}, err
		}
		for _, n := range doc.Nodes {
			if n.Type == graph.ClusterType && n.Label == l.label {
				if err := rt.SetLabel(n.ID, l.Name); err != nil {
					return graph.Doc{}, err
				}
				g, err := rt.Export(n.ID)
				g.Name = l.Name
				return g, err
			}
		}
	}
	return graph.Doc{}, fmt.Errorf("%s: no group %q in %s", l.Name, l.label, l.from)
}
