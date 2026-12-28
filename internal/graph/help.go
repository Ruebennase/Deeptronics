package graph

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
)

// Help is the explanation of one thing in the UI: Short is the tooltip
// (one sentence), Long the full explanation (shown with Shift).
type Help struct {
	Short string `json:"short"`
	Long  string `json:"long,omitempty"`
}

// TypeHelp explains a node type: the node itself, its inputs and
// outputs, and the controls its widget draws (UI, keyed by a name the
// widget uses).
type TypeHelp struct {
	Long string          `json:"long"`
	In   map[string]Help `json:"in"`
	Out  map[string]Help `json:"out"`
	UI   map[string]Help `json:"ui"`
}

var help = struct {
	sync.RWMutex
	m map[string]TypeHelp
}{m: map[string]TypeHelp{}}

// AddHelp registers explanations for node types (see ParseHelp).
func AddHelp(h map[string]TypeHelp) {
	help.Lock()
	defer help.Unlock()
	for k, v := range h {
		help.m[k] = v
	}
}

// PortHelp finds the explanation of a port in m (In or Out). Numbered ports
// that come and go, like a gate's "in 7", are explained
// once with N for the number ("### in in N", "Input N"): the
// number is put back into the text.
//
// Ports named by the user, like "pin iron", are explained once
// with * for the name ("### in pin *"): the name is put back in.
func PortHelp(m map[string]Help, name string) (Help, bool) {
	if h, ok := m[name]; ok {
		return h, true
	}
	if word, rest, ok := strings.Cut(name, " "); ok {
		if h, ok := m[word+" *"]; ok {
			put := func(s string) string { return strings.ReplaceAll(s, "*", rest) }
			return Help{Short: put(h.Short), Long: put(h.Long)}, true
		}
	}
	num := digits.FindString(name)
	if num == "" {
		return Help{}, false
	}
	h, ok := m[strings.Replace(name, num, "N", 1)]
	if !ok {
		return Help{}, false
	}
	put := func(s string) string { return wordN.ReplaceAllString(s, "${1}"+num) }
	return Help{Short: put(h.Short), Long: put(h.Long)}, true
}

var (
	digits = regexp.MustCompile(`[0-9]+`)
	wordN  = regexp.MustCompile(`(^|[^A-Za-z0-9_])N\b`)
)

// HelpFor returns a node type's explanations.
func HelpFor(typ string) (TypeHelp, bool) {
	help.RLock()
	defer help.RUnlock()
	h, ok := help.m[typ]
	return h, ok
}

// ParseHelp reads explanations written as Markdown:
//
//	## sine                 a node type (its registry name)
//	What the node is for…   the node's explanation, up to the first ###
//
//	### in freq             an input; also "out <name>" and "ui <name>"
//	The tooltip: the first paragraph.
//
//	The full explanation: every paragraph after it.
//
// Text before the first "## " is ignored (an introduction for people).
func ParseHelp(md string) (map[string]TypeHelp, error) {
	out := map[string]TypeHelp{}
	var typ string
	var th TypeHelp
	var section, name string // "" while in the node's own text
	var buf []string
	lineNo := 0
	flush := func() error {
		text := strings.TrimSpace(strings.Join(buf, "\n"))
		buf = nil
		if typ == "" {
			return nil
		}
		if section == "" {
			th.Long = text
			return nil
		}
		short, long, _ := strings.Cut(text, "\n\n")
		h := Help{Short: unwrap(short), Long: strings.TrimSpace(long)}
		if h.Short == "" {
			return fmt.Errorf("line %d: %s %s %q has no text", lineNo, typ, section, name)
		}
		m := map[string]map[string]Help{"in": th.In, "out": th.Out, "ui": th.UI}[section]
		if _, dup := m[name]; dup {
			return fmt.Errorf("line %d: %s: %s %q explained twice", lineNo, typ, section, name)
		}
		m[name] = h
		return nil
	}
	for _, line := range strings.Split(md, "\n") {
		lineNo++
		switch {
		case strings.HasPrefix(line, "## "):
			if err := flush(); err != nil {
				return nil, err
			}
			if typ != "" {
				out[typ] = th
			}
			typ = strings.TrimSpace(line[3:])
			if _, dup := out[typ]; dup {
				return nil, fmt.Errorf("line %d: node %q explained twice", lineNo, typ)
			}
			th = TypeHelp{In: map[string]Help{}, Out: map[string]Help{}, UI: map[string]Help{}}
			section, name = "", ""
		case strings.HasPrefix(line, "### "):
			if err := flush(); err != nil {
				return nil, err
			}
			kind, rest, _ := strings.Cut(strings.TrimSpace(line[4:]), " ")
			if kind != "in" && kind != "out" && kind != "ui" || rest == "" || typ == "" {
				return nil, fmt.Errorf("line %d: want \"### in|out|ui <name>\" under a \"## type\", got %q", lineNo, line)
			}
			section, name = kind, strings.TrimSpace(rest)
		default:
			buf = append(buf, line)
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}
	if typ != "" {
		out[typ] = th
	}
	return out, nil
}

// unwrap joins a paragraph's lines into one (tooltips are one line).
func unwrap(s string) string { return strings.Join(strings.Fields(s), " ") }
