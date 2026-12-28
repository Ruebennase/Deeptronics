package circuit

import (
	"fmt"
	"iter"
)

// CPU6502 is the processor of the Apple II, the Commodore 64 and the NES
// as one chip, true to the clock cycle: every cycle it puts an address on
// its bus and reads or writes one byte, also the idle ones.
//
// The program below is written as if it ran freely; each read or write
// hands control back (a coroutine) until the clock has made a cycle.
type CPU6502 struct {
	chip
	A, X, Y, S, P byte
	PC            uint16
	Op            byte
	Cycles        uint64
	Instr         uint64

	next                      func() (busOp, bool)
	stop                      func()
	cur                       busOp
	got                       byte
	nmi                       bool // seen, waiting
	nmiWas, irqNow, resetting bool
	ready                     bool
}

type busOp struct {
	addr  uint16
	data  byte
	write bool
	sync  bool
}

// The 6502's pins.
const (
	cClk = iota
	cReset
	cIrq
	cNmi
	cRdy
	cAddr
	cData
	cRW
	cSync
)

// The bits of the status register P.
const (
	flagC = 1 << iota
	flagZ
	flagI
	flagD
	flagB
	flagU
	flagV
	flagN
)

func NewCPU6502() *CPU6502 {
	return &CPU6502{resetting: true, chip: newChip(din("clk", 1), din("reset", 1), din("irq", 1), din("nmi", 1), din("rdy", 1),
		dout("addr", 16), Pin{Name: "d", Class: Bidir, Bits: 8, Right: true, Lazy: true}, dout("rw", 1), dout("sync", 1))}
}

func (c *CPU6502) Close() {
	if c.stop != nil {
		c.stop()
		c.next, c.stop = nil, nil
	}
}

func (c *CPU6502) begin() {
	c.Close()
	c.next, c.stop = iter.Pull(func(yield func(busOp) bool) {
		defer func() {
			if e := recover(); e != nil && e != errStopped {
				panic(e)
			}
		}()
		(&core{c: c, yield: yield}).run()
	})
	c.cur, _ = c.next()
}

// Eval: a cycle ends when the clock falls. The byte on the bus is taken
// then, and the next cycle's address goes out; what is written goes out
// while the clock is high.
func (c *CPU6502) Eval(l *Logic) {
	clk := l.Bit(cClk)
	fell := c.clk && !clk && !l.Start()
	c.clk = clk
	if l.Bit(cReset) {
		if !c.resetting || c.next == nil {
			c.resetting = true
		}
		c.Close()
	} else if c.next == nil {
		c.resetting = false
		c.begin()
	}
	n := l.Bit(cNmi)
	if n && !c.nmiWas {
		c.nmi = true
	}
	c.nmiWas = n
	c.irqNow = l.Bit(cIrq)
	if fell && c.next != nil && (yes(l, cRdy) || c.cur.write) {
		c.Tick(byte(l.In(cData)))
	}
	l.Out(cAddr, uint32(c.cur.addr), c.delay)
	l.Out(cRW, b2u(!c.cur.write), c.delay)
	l.Out(cSync, b2u(c.cur.sync), c.delay)
	oe := uint32(0)
	if c.cur.write && clk {
		oe = 0xff
	}
	l.OutZ(cData, uint32(c.cur.data), oe, c.delay)
}

// Tick ends the present bus cycle with the byte read and begins the next.
func (c *CPU6502) Tick(data byte) {
	c.got = data
	c.Cycles++
	c.cur, _ = c.next()
}

// Bus is the cycle under way (for running it without a circuit).
func (c *CPU6502) Bus() (addr uint16, data byte, write, sync bool) {
	if c.next == nil {
		c.begin()
	}
	return c.cur.addr, c.cur.data, c.cur.write, c.cur.sync
}

func (c *CPU6502) View(Time) any {
	f := []byte("nv-bdizc")
	for i := range f {
		if c.P>>(7-i)&1 != 0 && f[i] != '-' {
			f[i] -= 32
		}
	}
	return map[string]any{"a": c.A, "x": c.X, "y": c.Y, "s": c.S, "pc": c.PC, "p": string(f), "op": opNames[c.Op], "cycles": c.Cycles, "reset": c.resetting}
}

var errStopped = fmt.Errorf("stopped")

// core is the running program of the processor.
type core struct {
	c     *CPU6502
	yield func(busOp) bool
}

func (k *core) bus(op busOp) byte {
	if !k.yield(op) {
		panic(errStopped)
	}
	return k.c.got
}
func (k *core) rd(a uint16) byte    { return k.bus(busOp{addr: a}) }
func (k *core) wr(a uint16, v byte) { k.bus(busOp{addr: a, data: v, write: true}) }
func (k *core) fetch() byte         { v := k.rd(k.c.PC); k.c.PC++; return v }
func (k *core) push(v byte)         { k.wr(0x100|uint16(k.c.S), v); k.c.S-- }
func (k *core) pull() byte          { k.c.S++; return k.rd(0x100 | uint16(k.c.S)) }

func (k *core) flag(f byte, on bool) {
	k.c.P &^= f
	if on {
		k.c.P |= f
	}
}
func (k *core) nz(v byte) byte { k.flag(flagZ, v == 0); k.flag(flagN, v&0x80 != 0); return v }

func (k *core) run() {
	c := k.c
	// Reset: like an interrupt whose three pushes only read.
	k.rd(c.PC)
	k.rd(c.PC)
	for i := 0; i < 3; i++ {
		k.rd(0x100 | uint16(c.S))
		c.S--
	}
	c.P |= flagI | flagU
	c.PC = uint16(k.rd(0xfffc)) | uint16(k.rd(0xfffd))<<8
	c.nmi = false
	for {
		nmi, irq := c.nmi, c.irqNow && c.P&flagI == 0
		if nmi || irq {
			k.bus(busOp{addr: c.PC, sync: true})
			k.rd(c.PC)
			vec := uint16(0xfffe)
			if nmi {
				vec, c.nmi = 0xfffa, false
			}
			k.interrupt(vec, 0)
			continue
		}
		c.Op = k.bus(busOp{addr: c.PC, sync: true})
		c.PC++
		k.exec(c.Op)
		c.Instr++
	}
}

func (k *core) interrupt(vec uint16, b byte) {
	c := k.c
	k.push(byte(c.PC >> 8))
	k.push(byte(c.PC))
	k.push(c.P&^flagB | flagU | b)
	c.P |= flagI
	c.PC = uint16(k.rd(vec)) | uint16(k.rd(vec+1))<<8
}

// Addressing. The ways to say where the operand is.
const (
	imp = iota
	acc
	imm
	zp
	zpx
	zpy
	abs
	abx
	aby
	izx
	izy
	rel
	ind
)

// addr works out the operand's address with all the cycles that takes.
// write: also the extra cycle that stores and shifts always need.
func (k *core) addr(mode int, write bool) uint16 {
	c := k.c
	idx := func(base uint16, i byte) uint16 {
		a := base + uint16(i)
		if write || a&0xff00 != base&0xff00 { // the high byte is put right a cycle later
			k.rd(base&0xff00 | a&0xff)
		}
		return a
	}
	switch mode {
	case imm:
		c.PC++
		return c.PC - 1
	case zp:
		return uint16(k.fetch())
	case zpx, zpy:
		a := k.fetch()
		k.rd(uint16(a))
		if mode == zpx {
			return uint16(a + c.X)
		}
		return uint16(a + c.Y)
	case abs:
		lo := k.fetch()
		return uint16(k.fetch())<<8 | uint16(lo)
	case abx, aby:
		lo := k.fetch()
		b := uint16(k.fetch())<<8 | uint16(lo)
		if mode == abx {
			return idx(b, c.X)
		}
		return idx(b, c.Y)
	case izx:
		a := k.fetch()
		k.rd(uint16(a))
		a += c.X
		lo := k.rd(uint16(a))
		return uint16(k.rd(uint16(a+1)))<<8 | uint16(lo)
	case izy:
		a := k.fetch()
		lo := k.rd(uint16(a))
		return idx(uint16(k.rd(uint16(a+1)))<<8|uint16(lo), c.Y)
	}
	return 0
}

func (k *core) branch(on bool) {
	c := k.c
	d := int8(k.fetch())
	if !on {
		return
	}
	k.rd(c.PC)
	to := c.PC + uint16(int16(d))
	if to&0xff00 != c.PC&0xff00 {
		k.rd(c.PC&0xff00 | to&0xff)
	}
	c.PC = to
}

func (k *core) adc(v byte) {
	c := k.c
	ci := int(c.P & flagC)
	s := int(c.A) + int(v) + ci
	if c.P&flagD == 0 {
		k.flag(flagV, (int(c.A)^s)&(int(v)^s)&0x80 != 0)
		k.flag(flagC, s > 255)
		c.A = k.nz(byte(s))
		return
	}
	// Decimal: each half byte is a digit 0–9 (flags as in the real chip).
	lo := int(c.A&15) + int(v&15) + ci
	if lo > 9 {
		lo = (lo+6)&15 + 16
	}
	t := int(c.A&0xf0) + int(v&0xf0) + lo
	k.flag(flagZ, byte(s) == 0)
	k.flag(flagN, t&0x80 != 0)
	k.flag(flagV, (int(c.A)^t)&(int(v)^t)&0x80 != 0)
	if t >= 0xa0 {
		t += 0x60
	}
	k.flag(flagC, t > 255)
	c.A = byte(t)
}
func (k *core) sbc(v byte) {
	c := k.c
	a, ci := int(c.A), int(c.P&flagC)
	d := c.P&flagD != 0
	c.P &^= flagD
	k.adc(^v)
	if !d {
		return
	}
	c.P |= flagD
	lo := a&15 - int(v&15) + ci - 1
	if lo < 0 {
		lo = (lo-6)&15 - 16
	}
	t := a&0xf0 - int(v&0xf0) + lo
	if t < 0 {
		t -= 0x60
	}
	c.A = byte(t)
}
func (k *core) cmp(r, v byte) { k.flag(flagC, r >= v); k.nz(r - v) }

type opcode struct {
	name string
	mode int
}

var opNames = func() (n [256]string) {
	mode := []string{"", " A", " #", " zp", " zp,X", " zp,Y", " abs", " abs,X", " abs,Y", " (zp,X)", " (zp),Y", "", " (abs)"}
	for i, o := range opcodes {
		n[i] = "???"
		if o.name != "" {
			n[i] = o.name + mode[o.mode]
		}
	}
	return
}()

// opcodes: the 151 official instructions. The empty ones do nothing here
// (on a real 6502 they do odd things by accident).
var opcodes = func() (t [256]opcode) {
	set := func(name string, m map[int]byte) {
		for mode, op := range m {
			t[op] = opcode{name, mode}
		}
	}
	// The eight that work with A share one pattern.
	for i, n := range []string{"ORA", "AND", "EOR", "ADC", "STA", "LDA", "CMP", "SBC"} {
		b := byte(i << 5)
		set(n, map[int]byte{izx: b | 0x01, zp: b | 0x05, imm: b | 0x09, abs: b | 0x0d, izy: b | 0x11, zpx: b | 0x15, aby: b | 0x19, abx: b | 0x1d})
	}
	t[0x89] = opcode{}
	for i, n := range []string{"ASL", "ROL", "LSR", "ROR"} {
		b := byte(i << 5)
		set(n, map[int]byte{zp: b | 0x06, acc: b | 0x0a, abs: b | 0x0e, zpx: b | 0x16, abx: b | 0x1e})
	}
	set("DEC", map[int]byte{zp: 0xc6, abs: 0xce, zpx: 0xd6, abx: 0xde})
	set("INC", map[int]byte{zp: 0xe6, abs: 0xee, zpx: 0xf6, abx: 0xfe})
	set("STX", map[int]byte{zp: 0x86, abs: 0x8e, zpy: 0x96})
	set("STY", map[int]byte{zp: 0x84, abs: 0x8c, zpx: 0x94})
	set("LDX", map[int]byte{imm: 0xa2, zp: 0xa6, abs: 0xae, zpy: 0xb6, aby: 0xbe})
	set("LDY", map[int]byte{imm: 0xa0, zp: 0xa4, abs: 0xac, zpx: 0xb4, abx: 0xbc})
	set("CPX", map[int]byte{imm: 0xe0, zp: 0xe4, abs: 0xec})
	set("CPY", map[int]byte{imm: 0xc0, zp: 0xc4, abs: 0xcc})
	set("BIT", map[int]byte{zp: 0x24, abs: 0x2c})
	set("JMP", map[int]byte{abs: 0x4c, ind: 0x6c})
	set("JSR", map[int]byte{abs: 0x20})
	for i, n := range []string{"BPL", "BMI", "BVC", "BVS", "BCC", "BCS", "BNE", "BEQ"} {
		t[i<<5|0x10] = opcode{n, rel}
	}
	for op, n := range map[byte]string{0x00: "BRK", 0x08: "PHP", 0x18: "CLC", 0x28: "PLP", 0x38: "SEC", 0x40: "RTI", 0x48: "PHA", 0x58: "CLI",
		0x60: "RTS", 0x68: "PLA", 0x78: "SEI", 0x88: "DEY", 0x8a: "TXA", 0x98: "TYA", 0x9a: "TXS", 0xa8: "TAY", 0xaa: "TAX", 0xb8: "CLV",
		0xba: "TSX", 0xc8: "INY", 0xca: "DEX", 0xd8: "CLD", 0xe8: "INX", 0xea: "NOP", 0xf8: "SED"} {
		t[op] = opcode{n, imp}
	}
	return
}()

// Opcode finds an instruction's number; ok false if there is none.
func Opcode(name string, mode int) (byte, bool) {
	for i, o := range opcodes {
		if o.name == name && o.mode == mode {
			return byte(i), true
		}
	}
	return 0, false
}

func (k *core) exec(op byte) {
	c, o := k.c, opcodes[op]
	if o.name == "" {
		k.rd(c.PC)
		return
	}
	load := func() byte { return k.rd(k.addr(o.mode, false)) }
	// change: read, write back as it was, write changed.
	change := func(f func(byte) byte) {
		if o.mode == acc {
			k.rd(c.PC)
			c.A = f(c.A)
			return
		}
		a := k.addr(o.mode, true)
		v := k.rd(a)
		k.wr(a, v)
		k.wr(a, f(v))
	}
	idle := func() { k.rd(c.PC) }
	switch o.name {
	case "LDA":
		c.A = k.nz(load())
	case "LDX":
		c.X = k.nz(load())
	case "LDY":
		c.Y = k.nz(load())
	case "STA":
		k.wr(k.addr(o.mode, true), c.A)
	case "STX":
		k.wr(k.addr(o.mode, true), c.X)
	case "STY":
		k.wr(k.addr(o.mode, true), c.Y)
	case "ORA":
		c.A = k.nz(c.A | load())
	case "AND":
		c.A = k.nz(c.A & load())
	case "EOR":
		c.A = k.nz(c.A ^ load())
	case "ADC":
		k.adc(load())
	case "SBC":
		k.sbc(load())
	case "CMP":
		k.cmp(c.A, load())
	case "CPX":
		k.cmp(c.X, load())
	case "CPY":
		k.cmp(c.Y, load())
	case "BIT":
		v := load()
		k.flag(flagZ, c.A&v == 0)
		k.flag(flagN, v&0x80 != 0)
		k.flag(flagV, v&0x40 != 0)
	case "ASL":
		change(func(v byte) byte { k.flag(flagC, v&0x80 != 0); return k.nz(v << 1) })
	case "LSR":
		change(func(v byte) byte { k.flag(flagC, v&1 != 0); return k.nz(v >> 1) })
	case "ROL":
		change(func(v byte) byte { ci := c.P & flagC; k.flag(flagC, v&0x80 != 0); return k.nz(v<<1 | ci) })
	case "ROR":
		change(func(v byte) byte { ci := c.P & flagC; k.flag(flagC, v&1 != 0); return k.nz(v>>1 | ci<<7) })
	case "INC":
		change(func(v byte) byte { return k.nz(v + 1) })
	case "DEC":
		change(func(v byte) byte { return k.nz(v - 1) })
	case "INX":
		idle()
		c.X = k.nz(c.X + 1)
	case "INY":
		idle()
		c.Y = k.nz(c.Y + 1)
	case "DEX":
		idle()
		c.X = k.nz(c.X - 1)
	case "DEY":
		idle()
		c.Y = k.nz(c.Y - 1)
	case "TAX":
		idle()
		c.X = k.nz(c.A)
	case "TAY":
		idle()
		c.Y = k.nz(c.A)
	case "TXA":
		idle()
		c.A = k.nz(c.X)
	case "TYA":
		idle()
		c.A = k.nz(c.Y)
	case "TSX":
		idle()
		c.X = k.nz(c.S)
	case "TXS":
		idle()
		c.S = c.X
	case "CLC":
		idle()
		c.P &^= flagC
	case "SEC":
		idle()
		c.P |= flagC
	case "CLI":
		idle()
		c.P &^= flagI
	case "SEI":
		idle()
		c.P |= flagI
	case "CLD":
		idle()
		c.P &^= flagD
	case "SED":
		idle()
		c.P |= flagD
	case "CLV":
		idle()
		c.P &^= flagV
	case "NOP":
		idle()
	case "PHA":
		idle()
		k.push(c.A)
	case "PHP":
		idle()
		k.push(c.P | flagB | flagU)
	case "PLA":
		idle()
		k.rd(0x100 | uint16(c.S))
		c.A = k.nz(k.pull())
	case "PLP":
		idle()
		k.rd(0x100 | uint16(c.S))
		c.P = k.pull()&^flagB | flagU
	case "JMP":
		lo := k.fetch()
		a := uint16(k.fetch())<<8 | uint16(lo)
		if o.mode == ind { // (its famous bug: no carry into the high byte)
			lo = k.rd(a)
			a = uint16(k.rd(a&0xff00|(a+1)&0xff))<<8 | uint16(lo)
		}
		c.PC = a
	case "JSR":
		lo := k.fetch()
		k.rd(0x100 | uint16(c.S))
		k.push(byte(c.PC >> 8))
		k.push(byte(c.PC))
		c.PC = uint16(k.rd(c.PC))<<8 | uint16(lo)
	case "RTS":
		idle()
		k.rd(0x100 | uint16(c.S))
		lo := k.pull()
		c.PC = uint16(k.pull())<<8 | uint16(lo)
		k.rd(c.PC)
		c.PC++
	case "RTI":
		idle()
		k.rd(0x100 | uint16(c.S))
		c.P = k.pull()&^flagB | flagU
		lo := k.pull()
		c.PC = uint16(k.pull())<<8 | uint16(lo)
	case "BRK":
		k.fetch()
		k.interrupt(0xfffe, flagB)
	case "BPL":
		k.branch(c.P&flagN == 0)
	case "BMI":
		k.branch(c.P&flagN != 0)
	case "BVC":
		k.branch(c.P&flagV == 0)
	case "BVS":
		k.branch(c.P&flagV != 0)
	case "BCC":
		k.branch(c.P&flagC == 0)
	case "BCS":
		k.branch(c.P&flagC != 0)
	case "BNE":
		k.branch(c.P&flagZ == 0)
	case "BEQ":
		k.branch(c.P&flagZ != 0)
	}
}
