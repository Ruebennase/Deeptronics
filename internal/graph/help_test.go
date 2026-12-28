package graph

import "testing"

func TestParseHelp(t *testing.T) {
	h, err := ParseHelp(`# Intro, ignored

## sine
A pure sine.

More about it.

### in freq
How often, in Hz,
on two lines.

A mains socket has 50.

Really.

### out out
The voltage.

### ui knob
A knob.
`)
	if err != nil {
		t.Fatal(err)
	}
	s := h["sine"]
	if s.Long != "A pure sine.\n\nMore about it." {
		t.Errorf("node text %q", s.Long)
	}
	if f := s.In["freq"]; f.Short != "How often, in Hz, on two lines." || f.Long != "A mains socket has 50.\n\nReally." {
		t.Errorf("freq %+v", f)
	}
	if s.Out["out"].Short != "The voltage." || s.Out["out"].Long != "" || s.UI["knob"].Short != "A knob." {
		t.Errorf("out/ui %+v %+v", s.Out, s.UI)
	}
	for _, bad := range []string{"## a\n### in x\n", "## a\n### sideways x\ntext", "### in x\ntext", "## a\n## a\n", "## a\n### in x\nt\n### in x\nt"} {
		if _, err := ParseHelp(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// Ports named by the user are explained once with *; numbered ones with N.
func TestPortHelpNamesAndNumbers(t *testing.T) {
	m := map[string]Help{"pin *": {Short: `The pin "*".`, Long: "*: start to end"}, "input N": {Short: "Input N plays."}, "input 1": {Short: "First."}}
	if h, ok := PortHelp(m, "pin iron sky"); !ok || h.Short != `The pin "iron sky".` || h.Long != "iron sky: start to end" {
		t.Errorf("pin: %+v", h)
	}
	if h, _ := PortHelp(m, "input 12"); h.Short != "Input 12 plays." {
		t.Errorf("input 12: %+v", h)
	}
	if h, _ := PortHelp(m, "input 1"); h.Short != "First." {
		t.Errorf("input 1: %+v", h)
	}
	if _, ok := PortHelp(m, "pin"); ok {
		t.Error("a bare word is no named port")
	}
}
