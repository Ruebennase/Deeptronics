package parts

import (
	_ "embed"
	"log"

	"github.com/Ruebennase/Deeptronics/internal/graph"
)

//go:embed help.md
var helpMD string

// The explanations in help.md. Pins and values that mean the same on many
// parts (clk, en, delay …) are explained once, under "## common", unless
// the part has its own words for them. (Called once the parts are registered.)
func loadHelp() {
	h, err := graph.ParseHelp(helpMD)
	if err != nil {
		log.Fatalf("internal/parts/help.md: %v", err)
	}
	common := h["common"]
	delete(h, "common")
	fill := func(to, from map[string]graph.Help, ps []graph.Port) {
		for _, p := range ps {
			if _, ok := graph.PortHelp(to, p.Name); ok {
				continue
			}
			if x, ok := from[p.Name]; ok {
				to[p.Name] = x
			}
		}
	}
	for _, t := range graph.Types() {
		th, ok := h[t.Name]
		if !ok {
			continue
		}
		in, out, err := graph.TypePorts(t.Name)
		if err != nil {
			continue
		}
		fill(th.In, common.In, in)
		fill(th.Out, common.Out, out)
		for _, c := range t.Choices {
			if _, ok := th.UI[c.Name]; !ok {
				if x, ok := common.UI[c.Name]; ok {
					th.UI[c.Name] = x
				}
			}
		}
	}
	graph.AddHelp(h)
}
