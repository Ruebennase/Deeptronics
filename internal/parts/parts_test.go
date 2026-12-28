package parts

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Ruebennase/Deeptronics/internal/graph"
)

// Every part, pin, value and menu is explained in help.md, and nothing
// is explained that doesn't exist.
func TestEverythingIsExplained(t *testing.T) {
	digits := regexp.MustCompile(`[0-9]+`)
	for _, ty := range graph.Types() {
		h, ok := graph.HelpFor(ty.Name)
		if !ok || h.Long == "" {
			t.Errorf("%s: no explanation (add \"## %s\" to help.md)", ty.Name, ty.Name)
			continue
		}
		in, out, err := graph.TypePorts(ty.Name)
		if err != nil {
			t.Fatal(err)
		}
		check := func(kind string, m map[string]graph.Help, ps []graph.Port) {
			seen := map[string]bool{}
			for _, p := range ps {
				seen[p.Name] = true
				if num := digits.FindString(p.Name); num != "" {
					seen[strings.Replace(p.Name, num, "N", 1)] = true
				}
				if e, _ := graph.PortHelp(m, p.Name); e.Short == "" {
					t.Errorf("%s: %q needs an explanation (\"### %s %s\")", ty.Name, p.Name, kind, p.Name)
				}
			}
			for name := range m {
				if !seen[name] {
					t.Errorf("%s: help.md explains %s %q, which doesn't exist", ty.Name, kind, name)
				}
			}
		}
		check("in", h.In, in)
		check("out", h.Out, out)
		for _, c := range ty.Choices {
			if h.UI[c.Name].Short == "" {
				t.Errorf("%s: the menu %q needs an explanation", ty.Name, c.Name)
			}
		}
	}
}

// Every part can be put into a running circuit, with every size its
// menus offer.
func TestEveryPartRuns(t *testing.T) {
	for _, ty := range graph.Types() {
		if ty.Name == graph.CinType || ty.Name == graph.CoutType {
			continue
		}
		try := []map[string]string{nil}
		for _, c := range ty.Choices {
			for _, o := range c.Options {
				try = append(try, map[string]string{c.Name: o})
			}
		}
		for _, set := range try {
			r := graph.NewRuntime(48000)
			id, err := r.AddNodeWith(ty.Name, "", 0, 0, set)
			if err != nil {
				t.Fatalf("%s %v: %v", ty.Name, set, err)
			}
			r.Sim().Run(1e6, 0)
			if l := r.Look(nil); l.Nodes[id] == nil && ty.Name != "note" && ty.Name != graph.ClusterType {
				t.Errorf("%s %v: nothing to see", ty.Name, set)
			}
			if st := r.Sim().Stats(); st.Failing {
				t.Errorf("%s %v alone: no solution", ty.Name, set)
			}
			r.Close()
		}
	}
}
