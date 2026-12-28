// Translates Microsoft's BASIC for the 6502 of 1978 (m6502.asm here, which
// Microsoft published in 2025 under the MIT licence, see LICENSE) into the
// ROM of the circuit e6: internal/demos/basic.hex.
//
//	go run ./tools/msbasic
//
// The source is written for MACRO-10, the assembler of a DEC PDP-10, with
// macros that turn it into one for the 6502. This reads as much of that
// language as the source uses. changes.go holds what is different here.
package main

import (
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/Ruebennase/Deeptronics/internal/circuit"
)

type macro struct {
	params []string
	body   string
}

type asm struct {
	pass   int
	pc     int
	radix  int
	sym    map[string]int
	macros map[string]macro
	mem    map[int]byte
	long   map[int]bool // by place in the program: this address needed two bytes in pass 1
	n      int          // statements so far
	local  int          // for %labels in macros
	errs   []string
}

func main() {
	log.SetFlags(0)
	src, err := os.ReadFile("tools/msbasic/m6502.asm")
	if err != nil {
		log.Fatal(err)
	}
	a := &asm{sym: map[string]int{}, long: map[int]bool{}}
	text := change(strings.ToValidUTF8(strings.ReplaceAll(string(src), "\r", ""), ""))
	text = clean(text)
	for a.pass = 1; a.pass <= 2; a.pass++ {
		a.pc, a.radix, a.n, a.local, a.errs = 0, 10, 0, 0, nil
		a.macros, a.mem = map[string]macro{}, map[int]byte{}
		a.run(text)
	}
	if len(a.errs) > 0 {
		log.Fatal(strings.Join(a.errs, "\n"))
	}
	var b strings.Builder
	b.WriteString("; Microsoft BASIC V1.1 for the 6502, (c) 1978 Microsoft, MIT licence.\n; Made by tools/msbasic from the published source; HOME, GR, PLOT ... are ours.\n@D000\n")
	end := 0
	for at := range a.mem {
		end = max(end, at+1)
	}
	if end > 0xf800 {
		log.Fatalf("too long: up to $%04X", end)
	}
	for at := 0xd000; at < end; at++ {
		fmt.Fprintf(&b, "%02X", a.mem[at])
		if at%32 == 31 || at == end-1 {
			b.WriteByte('\n')
		} else {
			b.WriteByte(' ')
		}
	}
	if err := os.WriteFile("internal/demos/basic.hex", []byte(b.String()), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("$D000 to $%04X, %d bytes; page 0 up to $%02X\n", end-1, end-0xd000, a.sym["RNDX"]+4)
	for _, n := range os.Args[1:] {
		fmt.Printf("%s = $%04X\n", n, a.sym[short(n)])
	}
}

// clean drops comments and writes everything in capitals.
func clean(s string) string {
	for {
		i := strings.Index(s, "\nCOMMENT ") // (up to the next character like the one after it)
		if i < 0 {
			break
		}
		j := strings.IndexByte(s[i+10:], s[i+9])
		s = s[:i] + s[i+10+j+1:]
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		for k := 0; k < len(l); k++ {
			if l[k] == '"' {
				if e := strings.IndexByte(l[k+1:], '"'); e >= 0 {
					k += e + 1
				}
			} else if l[k] == ';' {
				l = l[:k]
			}
		}
		lines[i] = strings.ToUpper(l)
	}
	return strings.Join(lines, "\n")
}

// closing finds the > that belongs to the < at s[i].
func closing(s string, i int) int {
	depth := 0
	for ; i < len(s); i++ {
		switch s[i] {
		case '"':
			e := strings.IndexAny(s[i+1:], "\"\n")
			if e >= 0 && s[i+1+e] == '"' {
				i += e + 1
			}
		case '<':
			depth++
		case '>':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return len(s) - 1
}

func isID(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '$' || c == '.' || c == '%'
}

// short: MACRO-10 looks only at the first six characters of a name.
func short(s string) string { return s[:min(len(s), 6)] }

func (a *asm) fail(f string, x ...any) {
	if a.pass == 2 {
		a.errs = append(a.errs, fmt.Sprintf("$%04X: ", a.pc)+fmt.Sprintf(f, x...))
	}
}

func (a *asm) run(s string) {
	for i := 0; i < len(s); {
		if strings.IndexByte(" \t\n\f,", s[i]) >= 0 {
			i++
			continue
		}
		j := i
		for j < len(s) && isID(s[j]) {
			j++
		}
		id := s[i:j]
		k := j
		for k < len(s) && (s[k] == ' ' || s[k] == '\t') {
			k++
		}
		// a label, a definition
		if id != "" && k < len(s) && s[k] == ':' {
			if v, was := a.sym[short(id)]; a.pass == 2 && was && v != a.pc {
				a.fail("%s has moved from $%04X", id, v)
			}
			a.sym[short(id)] = a.pc
			for k < len(s) && s[k] == ':' {
				k++
			}
			i = k
			continue
		}
		eol := strings.IndexByte(s[k:], '\n')
		if eol < 0 {
			eol = len(s) - k
		}
		eol += k
		if id != "" && k < len(s) && s[k] == '=' {
			if v, ok := a.eval(strings.TrimLeft(s[k:eol], "=")); ok {
				a.sym[short(id)] = v
			} else if a.pass == 2 {
				a.fail("%s: %s", id, s[k:eol])
			}
			i = eol
			continue
		}
		// something with a body in < >
		body := func(from int) (string, int) {
			o := from + strings.IndexByte(s[from:], '<')
			c := closing(s, o)
			return s[o+1 : c], c + 1
		}
		cond := func() (int, int) { // the value, and where the comma is
			depth, c := 0, k
			for ; s[c] != ',' || depth > 0; c++ {
				if s[c] == '<' {
					depth++
				} else if s[c] == '>' {
					depth--
				}
			}
			v, ok := a.eval(s[k:c])
			if !ok {
				a.fail("%s %s", id, s[k:c])
			}
			return v, c
		}
		switch id {
		case "IFE", "IFN", "REPEAT":
			v, c := cond()
			b, end := body(c)
			switch {
			case id == "REPEAT":
				for range v {
					a.run(b)
				}
			case (id == "IFE") == (v == 0):
				a.run(b)
			}
			i = end
			continue
		case "IF1", "IF2", "IFNDEF":
			_, i = body(k)
			continue
		case "DEFINE":
			b, end := body(k)
			head := s[k : k+strings.IndexByte(s[k:], '<')]
			name, params, _ := strings.Cut(head, "(")
			name = strings.Trim(name, " \t,")
			params, _, _ = strings.Cut(params, ")")
			m := macro{body: b}
			if params != "" {
				m.params = strings.Split(params, ",")
			}
			if name != "DT" {
				a.macros[name] = m
			}
			i = end
			continue
		}
		a.statement(id, strings.TrimSpace(s[k:eol]), s[i:eol])
		i = eol
	}
}

func (a *asm) emit(v int) {
	a.mem[a.pc] = byte(v)
	a.pc++
}

func (a *asm) statement(id, rest, whole string) {
	a.n++
	paren := strings.TrimSuffix(strings.TrimPrefix(rest, "("), ")")
	val := func(s string) int {
		v, ok := a.eval(s)
		if !ok {
			a.fail("%s: what is %q?", whole, s)
		}
		return v
	}
	switch id {
	case "TITLE", "SEARCH", "SALL", "PAGE", "SUBTTL", "XLIST", "LIST", "PURGE", "PRINTX", "END", ".XCREF", ".CREF":
		return
	case "RADIX":
		a.radix = 10
		if strings.TrimSpace(rest) == "8" {
			a.radix = 8
		}
		return
	case "ORG":
		a.pc = val(rest)
		return
	case "BLOCK":
		a.pc += val(rest)
		return
	case "ADR":
		v := val(paren)
		a.emit(v)
		a.emit(v >> 8)
		return
	case "XWD": // (a PDP-10 word with the 6502's byte in its lower half)
		_, r, _ := strings.Cut(rest, ",")
		a.emit(val(r))
		return
	case "DT", "DC": // text; DC marks its last character
		t := strings.Trim(paren, "\"")
		for i := range t {
			c := int(t[i])
			if id == "DC" && i == len(t)-1 {
				c |= 128
			}
			a.emit(c)
		}
		return
	case "EXP":
		id, whole = "", rest
	}
	if m, ok := a.macros[id]; ok {
		a.local++
		b := m.body
		args := splitArgs(paren)
		if strings.HasPrefix(rest, "(") == false {
			args = splitArgs(rest)
		}
		for i, p := range m.params {
			arg := ""
			if i < len(args) {
				arg = args[i]
			}
			b = replaceID(b, strings.TrimSpace(p), arg)
		}
		b = strings.ReplaceAll(b, "%Q", fmt.Sprintf("Z%05d", a.local))
		a.run(b)
		return
	}
	if a.instruction(id, rest, val) {
		return
	}
	for _, x := range splitArgs(whole) {
		a.emit(val(x))
	}
}

func splitArgs(s string) (out []string) {
	depth, from := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			if e := strings.IndexByte(s[i+1:], '"'); e >= 0 {
				i += e + 1
			}
		case '<':
			depth++
		case '>':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, s[from:i])
				from = i + 1
			}
		}
	}
	if x := strings.TrimSpace(s[from:]); x != "" {
		out = append(out, x)
	}
	return out
}

func replaceID(s, id, by string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if !isID(s[i]) {
			b.WriteByte(s[i])
			i++
			continue
		}
		j := i
		for j < len(s) && isID(s[j]) {
			j++
		}
		if s[i:j] == id {
			b.WriteString(by)
		} else {
			b.WriteString(s[i:j])
		}
		i = j
	}
	return b.String()
}

// instruction: the addressing mode is in the name (LDAI: #, LDADY: (zero
// page),Y, JMPD: indirect) or after a comma.
func (a *asm) instruction(id, rest string, val func(string) int) bool {
	if len(id) < 3 {
		return false
	}
	op, suffix := id[:3], id[3:]
	args := splitArgs(rest)
	arg := ""
	if len(args) > 0 {
		arg = args[0]
	}
	index := ""
	if len(args) > 1 {
		index = strings.TrimSpace(args[1])
	}
	one := func(mode string) bool {
		o, ok := circuit.OpcodeOf(op, mode)
		if !ok {
			return false
		}
		a.emit(int(o))
		if mode != "" && mode != "A" {
			a.emit(val(arg))
		}
		return true
	}
	switch suffix {
	case "I":
		return one("#")
	case "DY":
		return one("(),Y")
	case "DX":
		return one("(,X)")
	case "D":
		if op != "JMP" {
			return false
		}
		o, _ := circuit.OpcodeOf(op, "()")
		v := val(arg)
		a.emit(int(o))
		a.emit(v)
		a.emit(v >> 8)
		return true
	case "":
	default:
		return false
	}
	if arg == "" {
		return one("")
	}
	if arg == "A" {
		return one("A")
	}
	if o, ok := circuit.OpcodeOf(op, "rel"); ok {
		d := val(arg) - a.pc - 2
		if a.pass == 2 && (d < -128 || d > 127) {
			a.fail("%s %s is too far", id, rest)
		}
		a.emit(int(o))
		a.emit(d)
		return true
	}
	v, known := a.eval(arg)
	if a.pass == 1 && !known {
		a.long[a.n] = true
	}
	if a.pass == 2 && !known {
		a.fail("%s: what is %q?", id, arg)
	}
	if index != "" {
		index = "," + index
	}
	if v >= 0 && v < 256 && !a.long[a.n] {
		if o, ok := circuit.OpcodeOf(op, "zp"+index); ok {
			a.emit(int(o))
			a.emit(v)
			return true
		}
	}
	o, ok := circuit.OpcodeOf(op, "abs"+index)
	if !ok {
		return false
	}
	a.emit(int(o))
	a.emit(v)
	a.emit(v >> 8)
	return true
}

// eval works from left to right with * and / first, ! is OR, & is AND,
// < > are brackets, ^O ^D ^B give a number's base.
func (a *asm) eval(s string) (int, bool) {
	p := &expr{a: a, s: strings.TrimSpace(s), known: true}
	v := p.sum()
	if p.skip(); p.i < len(p.s) {
		return 0, false
	}
	return v, p.known
}

type expr struct {
	a     *asm
	s     string
	i     int
	known bool
}

func (p *expr) skip() {
	for p.i < len(p.s) && strings.IndexByte(" \t\n", p.s[p.i]) >= 0 {
		p.i++
	}
}
func (p *expr) peek() byte {
	if p.skip(); p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}
func (p *expr) sum() int {
	v := p.product()
	for {
		switch p.peek() {
		case '+':
			p.i++
			v += p.product()
		case '-':
			p.i++
			v -= p.product()
		default:
			return v
		}
	}
}
func (p *expr) product() int {
	v := p.bitsOf()
	for {
		switch p.peek() {
		case '*':
			p.i++
			v *= p.bitsOf()
		case '/':
			p.i++
			if d := p.bitsOf(); d != 0 {
				v /= d
			}
		default:
			return v
		}
	}
}
func (p *expr) bitsOf() int {
	v := p.atom()
	for {
		switch p.peek() {
		case '!':
			p.i++
			v |= p.atom()
		case '&':
			p.i++
			v &= p.atom()
		default:
			return v
		}
	}
}
func (p *expr) atom() int {
	c := p.peek()
	switch {
	case c == 0:
		p.known = false
		return 0
	case c == '-':
		p.i++
		return -p.atom()
	case c == '<' || c == '(':
		p.i++
		v := p.sum()
		if e := p.peek(); e == '>' || e == ')' {
			p.i++
		} else {
			p.known = false
		}
		return v
	case c == '"':
		if p.i+2 < len(p.s) && p.s[p.i+2] == '"' {
			p.i += 3
			return int(p.s[p.i-2])
		}
		p.known = false
		p.i = len(p.s)
		return 0
	}
	radix := p.a.radix
	if c == '^' && p.i+1 < len(p.s) {
		radix = map[byte]int{'O': 8, 'D': 10, 'B': 2}[p.s[p.i+1]]
		p.i += 2
		p.skip()
	}
	j := p.i
	for j < len(p.s) && isID(p.s[j]) {
		j++
	}
	t := p.s[p.i:j]
	p.i = j
	if t == "" {
		p.known = false
		p.i = len(p.s)
		return 0
	}
	if t == "." {
		return p.a.pc
	}
	if t[0] >= '0' && t[0] <= '9' {
		v := 0
		for _, d := range []byte(t) {
			v = /* (an 8 among octal numbers is 8) */ v*radix + int(d-'0')
		}
		return v
	}
	v, ok := p.a.sym[short(t)]
	p.known = p.known && ok
	return v
}
