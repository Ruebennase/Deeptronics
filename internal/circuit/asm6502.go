package circuit

import (
	"fmt"
	"strconv"
	"strings"
)

// Assemble translates 6502 assembly into bytes for a ROM of 2^addr bytes
// that ends at $FFFF (so the reset vector at $FFFC is in it). It knows
// labels ("loop:"), "name = value", ".org $F000", ".byte 1, $20, "text"",
// ".word label", < and > for the low and high byte, and + and −. Without
// a ".org" at $FFFC the reset vector points to the label "start", or to
// the program's first byte.
func Assemble(src string, addr int) ([]uint32, error) {
	size := 1 << addr
	base := 0x10000 - size
	mem := make([]uint32, size)
	sym := map[string]int{}
	first, hasVec := -1, false
	for pass := 1; pass <= 2; pass++ {
		pc := base
		used := make([]bool, size)
		for ln, line := range strings.Split(src, "\n") {
			fail := func(f string, a ...any) error {
				return fmt.Errorf("line %d: %s", ln+1, fmt.Sprintf(f, a...))
			}
			line = strings.TrimSpace(cutRemark(line))
			if i := strings.Index(line, ":"); i > 0 && isName(line[:i]) {
				if pass == 1 {
					if _, dup := sym[strings.ToLower(line[:i])]; dup {
						return nil, fail("%q is defined twice", line[:i])
					}
				}
				sym[strings.ToLower(line[:i])] = pc
				line = strings.TrimSpace(line[i+1:])
			}
			if line == "" {
				continue
			}
			value := func(s string) (int, error) {
				v, known, err := evalExpr(s, sym, pc)
				if err != nil {
					return 0, fail("%v", err)
				}
				if !known && pass == 2 {
					return 0, fail("%q is not defined", s)
				}
				if !known {
					v = 0xffff // (an address still to come: assume a long one)
				}
				return v, nil
			}
			if name, v, ok := strings.Cut(line, "="); ok && isName(strings.TrimSpace(name)) {
				x, err := value(v)
				if err != nil {
					return nil, err
				}
				sym[strings.ToLower(strings.TrimSpace(name))] = x
				continue
			}
			put := func(b int) error {
				if pc < base || pc > 0xffff {
					return fail("address $%04X is outside this ROM ($%04X to $FFFF)", pc, base)
				}
				if used[pc-base] {
					return fail("address $%04X is already taken", pc)
				}
				used[pc-base] = true
				if first < 0 {
					first = pc
				}
				if pc == 0xfffc {
					hasVec = true
				}
				mem[pc-base] = uint32(b & 255)
				pc++
				return nil
			}
			word, rest, _ := strings.Cut(line, " ")
			rest = strings.TrimSpace(rest)
			switch w := strings.ToUpper(word); w {
			case ".ORG":
				v, err := value(rest)
				if err != nil {
					return nil, err
				}
				pc = v
			case ".BYTE", ".WORD":
				for _, x := range splitList(rest) {
					if len(x) >= 2 && x[0] == '"' && x[len(x)-1] == '"' {
						for _, c := range []byte(x[1 : len(x)-1]) {
							if err := put(int(c)); err != nil {
								return nil, err
							}
						}
						continue
					}
					v, err := value(x)
					if err != nil {
						return nil, err
					}
					if err := put(v); err != nil {
						return nil, err
					}
					if w == ".WORD" {
						if err := put(v >> 8); err != nil {
							return nil, err
						}
					}
				}
			default:
				mode, arg := operand(rest)
				v := 0
				if arg != "" {
					var err error
					if v, err = value(arg); err != nil {
						return nil, err
					}
				}
				op, m, ok := pick(w, mode, v)
				if !ok {
					return nil, fail("%q is no 6502 instruction", line)
				}
				n := 1
				switch m {
				case rel:
					d := v - (pc + 2)
					if pass == 2 && (d < -128 || d > 127) {
						return nil, fail("the branch is too far (%d bytes)", d)
					}
					v, n = d, 2
				case abs, abx, aby, ind:
					n = 3
				case imp, acc:
				default:
					if m != imm && v > 255 {
						return nil, fail("%q needs an address below $100", line)
					}
					n = 2
				}
				for i, b := range []int{int(op), v, v >> 8}[:n] {
					_ = i
					if err := put(b); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	if !hasVec && addr >= 3 {
		start := max(first, base)
		if s, ok := sym["start"]; ok {
			start = s
		}
		mem[size-4], mem[size-3] = uint32(start&255), uint32(start>>8)
	}
	return mem, nil
}

func cutRemark(s string) string {
	q := false
	for i, r := range s {
		if r == '"' {
			q = !q
		}
		if r == ';' && !q {
			return s[:i]
		}
	}
	return s
}

func isName(s string) bool {
	for i, r := range s {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return s != ""
}

func splitList(s string) []string {
	var out []string
	q, at := false, 0
	for i, r := range s {
		if r == '"' {
			q = !q
		}
		if r == ',' && !q {
			out = append(out, strings.TrimSpace(s[at:i]))
			at = i + 1
		}
	}
	return append(out, strings.TrimSpace(s[at:]))
}

// operand reads how the operand is written: (…,X) (…),Y (…) …,X …,Y #…
func operand(s string) (mode int, arg string) {
	u := strings.ToUpper(strings.ReplaceAll(s, " ", ""))
	t := strings.ReplaceAll(s, " ", "")
	if strings.HasPrefix(s, "#'") {
		return imm, s[1:]
	}
	switch {
	case u == "":
		return imp, ""
	case u == "A":
		return acc, ""
	case u[0] == '#':
		if len(t) == 1 {
			return imm, " " // (evalExpr says what is missing)
		}
		return imm, t[1:]
	case u[0] == '(' && strings.HasSuffix(u, ",X)"):
		return izx, t[1 : len(t)-3]
	case u[0] == '(' && strings.HasSuffix(u, "),Y"):
		return izy, t[1 : len(t)-3]
	case u[0] == '(' && strings.HasSuffix(u, ")"):
		return ind, t[1 : len(t)-1]
	case strings.HasSuffix(u, ",X"):
		return abx, t[:len(t)-2]
	case strings.HasSuffix(u, ",Y"):
		return aby, t[:len(t)-2]
	}
	return abs, t
}

// pick finds the instruction, the short (zero page) form if it fits.
func pick(name string, mode, v int) (byte, int, bool) {
	try := []int{mode}
	switch mode {
	case imp:
		try = []int{imp, acc}
	case abs:
		try = []int{rel, abs}
		if v < 256 {
			try = []int{rel, zp, abs}
		}
	case abx:
		if v < 256 {
			try = []int{zpx, abx}
		}
	case aby:
		if v < 256 {
			try = []int{zpy, aby}
		}
	}
	for _, m := range try {
		if op, ok := Opcode(name, m); ok {
			return op, m, true
		}
	}
	return 0, 0, false
}

// evalExpr reads numbers ($1F, %101, 12, 'A'), names and * (here) joined
// by + and −, with < or > in front for one half.
func evalExpr(s string, sym map[string]int, pc int) (v int, known bool, err error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false, fmt.Errorf("a value is missing")
	}
	if s[0] == '<' || s[0] == '>' {
		v, known, err = evalExpr(s[1:], sym, pc)
		if s[0] == '>' {
			v >>= 8
		}
		return v & 255, true, err // (one byte in either case)
	}
	if len(s) == 3 && s[0] == '\'' && s[2] == '\'' {
		return int(s[1]), true, nil
	}
	known = true
	sign := 1
	for s != "" {
		i := strings.IndexAny(s[1:], "+-")
		t, rest := s, ""
		if i >= 0 {
			t, rest = s[:i+1], s[i+1:]
		}
		if t[0] == '+' || t[0] == '-' {
			sign = 1
			if t[0] == '-' {
				sign = -1
			}
			t = t[1:]
		}
		t = strings.TrimSpace(t)
		var n int64
		switch {
		case t == "":
			return 0, false, fmt.Errorf("a value is missing in %q", s)
		case t == "*":
			n = int64(pc)
		case t[0] == '$':
			n, err = strconv.ParseInt(t[1:], 16, 32)
		case t[0] == '%':
			n, err = strconv.ParseInt(t[1:], 2, 32)
		case t[0] >= '0' && t[0] <= '9':
			n, err = strconv.ParseInt(t, 10, 32)
		case isName(t):
			x, ok := sym[strings.ToLower(t)]
			known = known && ok
			n = int64(x)
		default:
			err = fmt.Errorf("can't read %q", t)
		}
		if err != nil {
			return 0, false, fmt.Errorf("can't read %q", t)
		}
		v += sign * int(n)
		s = rest
	}
	return v, known, nil
}

// OpcodeOf finds an instruction by the way its operand is written: "",
// "A", "#", "zp", "zp,X", "abs", "abs,Y", "(,X)", "(),Y", "()", "rel"
// (for other assemblers: tools/msbasic).
func OpcodeOf(name, mode string) (byte, bool) {
	m, ok := map[string]int{"": imp, "A": acc, "#": imm, "zp": zp, "zp,X": zpx, "zp,Y": zpy, "abs": abs, "abs,X": abx, "abs,Y": aby, "(,X)": izx, "(),Y": izy, "()": ind, "rel": rel}[mode]
	if !ok {
		return 0, false
	}
	return Opcode(name, m)
}
