package circuit

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCounterTo1Hz(t *testing.T) {
	// The heart of a quartz watch: 32768 Hz halved fifteen times.
	b := newBench(t)
	b.add("x", NewClockGen(), []string{"f0"}, 32768, 0.5, 1)
	for i := 0; i < 15; i++ {
		b.add(fmt.Sprint("t", i), NewFlip("tff"), []string{"", fmt.Sprint("f", i), "", "", "", fmt.Sprint("f", i+1)}, 10e-9)
	}
	b.start()
	t0 := time.Now()
	b.run(4)
	t.Logf("4 s took %v, %d events", time.Since(t0), b.s.events)
	b.near("output", b.freq("f15", 5).Freq, 1, 1e-6)
}

func TestLatchFromGates(t *testing.T) {
	b := newBench(t)
	s, r := NewLogicIn(1), NewLogicIn(1)
	vs, vr := val(1), val(1)
	b.nl.Parts = append(b.nl.Parts,
		Part{ID: "s", El: s, Values: []Value{&vs}, Nets: [][]int32{{b.net("s")}}},
		Part{ID: "r", El: r, Values: []Value{&vr}, Nets: [][]int32{{b.net("r")}}})
	b.add("n1", NewGate("nand", 2, 1), []string{"s", "nq", "q"}, 10e-9)
	b.add("n2", NewGate("nand", 2, 1), []string{"r", "q", "nq"}, 10e-9)
	b.start()
	b.run(1e-6)
	if b.v("q") == b.v("nq") {
		t.Error("the latch didn't fall to a side at power-on")
	}
	pulse := func(v *val) { *v = 0; b.run(1e-6); *v = 1; b.run(1e-6) }
	pulse(&vs)
	b.near("set", b.v("q"), 5, 0)
	pulse(&vr)
	b.near("reset", b.v("q"), 0, 0)
	pulse(&vs)
	b.start() // rewiring keeps what it remembers
	b.run(1e-6)
	b.near("after reload", b.v("q"), 5, 0)
}

func TestRingOfGates(t *testing.T) {
	b := newBench(t)
	for i := 0; i < 3; i++ {
		b.add(fmt.Sprint("n", i), NewGate("not", 1, 1), []string{fmt.Sprint("w", i), fmt.Sprint("w", (i+1)%3)}, 10e-9)
	}
	b.start()
	b.run(1e-6)
	b.near("1/(6 delays)", b.freq("w0", 1e-6).Freq, 1/(6*10e-9), 6e5)
}

func TestLogicDrivesLED(t *testing.T) {
	b := newBench(t)
	v := val(1)
	b.nl.Parts = append(b.nl.Parts, Part{ID: "in", El: NewLogicIn(1), Values: []Value{&v}, Nets: [][]int32{{b.net("a")}}})
	b.add("r", NewResistor(), []string{"a", "k"}, 330)
	b.add("d", NewLED(), []string{"k", "0"}, 0)
	b.add("n", NewGate("not", 1, 1), []string{"a", "y"}, 10e-9)
	b.start()
	b.run(1e-3)
	b.s.Read(func(r Reading) {
		b.near("LED current", r.Amps("r")[0], (5-1.8)/355, 5e-4)
		b.near("output current", r.Amps("in")[0], -(5-1.8)/355, 5e-4)
	})
	b.near("not", b.v("y"), 0, 0)
	v = 0
	b.run(1e-3)
	b.near("off", b.v("k"), 0, 1e-3)
	b.near("not", b.v("y"), 5, 0)
}

func TestSchmittOscillator(t *testing.T) {
	// A gate, a resistor and a capacitor: logic and analog in one loop.
	b := newBench(t)
	b.add("n", NewGate("not", 1, 1), []string{"c", "y"}, 10e-9)
	b.add("r", NewResistor(), []string{"y", "c"}, 10e3)
	b.add("c", NewCapacitor(), []string{"c", "0"}, 1e-7, 0)
	b.start()
	b.run(0.01)
	// between 45 % and 55 %: T = 2·RC·ln(0.55/0.45)
	b.near("frequency", b.freq("c", 0.02).Freq, 1/(2*1e-3*0.20067), 40)
}

func TestTristateBus(t *testing.T) {
	b := newBench(t)
	b.add("a", NewLogicIn(4), []string{"a"}, 5)
	b.add("c", NewLogicIn(4), []string{"c"}, 9)
	b.add("en", NewLogicIn(1), []string{"en"}, 1)
	b.add("ne", NewGate("not", 1, 1), []string{"en", "ne"}, 10e-9)
	b.add("t1", NewTriState(4), []string{"a", "en", "bus"}, 10e-9)
	b.add("t2", NewTriState(4), []string{"c", "ne", "bus"}, 10e-9)
	b.start()
	b.run(1e-6)
	if v := b.bus("bus", 4); v != 5 {
		t.Errorf("bus = %d", v)
	}
}

// An enable that is not driven counts as 1. When a gate then takes hold of
// it with a 0 the level stays 0, but the part must notice all the same.
func TestEnableTakenHoldOf(t *testing.T) {
	b := newBench(t)
	hold := val(0)
	b.nl.Parts = append(b.nl.Parts, Part{ID: "hold", El: NewLogicIn(1), Values: []Value{&hold}, Nets: [][]int32{{b.net("hold")}}})
	b.add("zero", NewLogicIn(1), []string{"zero"}, 0)
	b.add("t", NewTriState(1), []string{"zero", "hold", "en"}, 10e-9)
	b.add("dec", NewDecoder(1), []string{"zero", "en", "y0", "y1"}, 10e-9)
	b.start()
	for _, c := range []struct{ hold, y0 float64 }{{0, 5}, {1, 0}, {0, 5}, {1, 0}} {
		hold = val(c.hold)
		b.run(1e-6)
		b.near(fmt.Sprint("y0 with hold = ", c.hold), b.v("y0"), c.y0, 0)
	}
}

func TestChips(t *testing.T) {
	b := newBench(t)
	b.add("a", NewLogicIn(8), []string{"a"}, 200)
	b.add("b", NewLogicIn(8), []string{"b"}, 100)
	b.add("add", NewAdder(8), []string{"a", "b", "", "sum", "c"}, 10e-9)
	b.add("one", NewLogicIn(1), []string{"one"}, 1)
	b.add("op", NewLogicIn(3), []string{"op"}, 1)
	b.add("alu", NewALU(8), []string{"a", "b", "op", "one", "y", "ac", "z", "n", "v"}, 10e-9)
	b.add("cmp", NewCompare(8), []string{"a", "b", "lt", "eq", "gt"}, 10e-9)
	b.add("ck", NewClockGen(), []string{"ck"}, 1e6, 0.5, 1)
	b.add("cnt", NewCounter(4), []string{"ck", "", "", "", "", "", "q", "cy"}, 10e-9, 10)
	b.add("sr", NewShiftRegister(4), []string{"one", "ck", "", "", "", "", "s", "so"}, 10e-9)
	b.add("dec", NewDecoder(2), []string{"sum", "", "y0", "y1", "y2", "y3"}[:6], 10e-9)
	b.start()
	b.run(23.7e-6) // 24 rising edges
	if v := b.bus("sum", 8); v != 44 || b.v("c") != 5 {
		t.Errorf("200+100 = %d carry %v", v, b.v("c"))
	}
	if v := b.bus("y", 8); v != 100 || b.v("ac") != 5 || b.v("v") != 5 {
		t.Errorf("200−100 = %d", v)
	}
	if b.v("gt") != 5 || b.v("eq") != 0 {
		t.Error("compare")
	}
	if v := b.bus("q", 4); v != 4 {
		t.Errorf("counter mod 10 after 24: %d", v)
	}
	if v := b.bus("s", 4); v != 15 {
		t.Errorf("shift register %b", v)
	}
	if b.v("y0") != 5 || b.v("y1") != 0 {
		t.Error("decoder")
	}
}

// machine runs the 6502 on 64 KB without a circuit.
func machine(mem []byte, pc uint16, steps int, each func(c *CPU6502) bool) *CPU6502 {
	c := NewCPU6502()
	mem[0xfffc], mem[0xfffd] = byte(pc), byte(pc>>8)
	for i := 0; i < steps; i++ {
		a, d, w, sync := c.Bus()
		if sync && each != nil && !each(c) {
			break
		}
		if w {
			mem[a] = d
		}
		c.Tick(mem[a])
	}
	return c
}

// Klaus Dormann's functional test goes through every official instruction
// with every kind of operand. The file isn't part of this project (GPL);
// give its path to run it.
func Test6502Functional(t *testing.T) {
	path := os.Getenv("TEST6502")
	if path == "" {
		t.Skip("set TEST6502 to 6502_functional_test.bin")
	}
	mem, err := os.ReadFile(path)
	if err != nil || len(mem) != 65536 {
		t.Fatal(err, len(mem))
	}
	var last uint16
	c := machine(mem, 0x400, 200e6, func(c *CPU6502) bool {
		if c.PC == last && c.Instr > 10 {
			return false // it stops by jumping to itself
		}
		last = c.PC
		return true
	})
	defer c.Close()
	if last != 0x3469 {
		t.Fatalf("stuck at %04X after %d instructions (success is 3469)", last, c.Instr)
	}
	t.Logf("passed: %d instructions, %d cycles", c.Instr, c.Cycles)
}

func Test6502Timing(t *testing.T) {
	// LDX #0; loop: STA $1000,X; INX; BNE loop; BRK: 2 + 256·(5+2+3) − 1
	mem := make([]byte, 65536)
	copy(mem[0x200:], []byte{0xa2, 0, 0x9d, 0, 0x10, 0xe8, 0xd0, 0xfa, 0x00})
	var at uint64
	c := machine(mem, 0x200, 10000, func(c *CPU6502) bool { at = c.Cycles; return c.PC != 0x208 })
	defer c.Close()
	if at-7 != 2+2560-1 {
		t.Errorf("%d cycles", at-7)
	}
}

// A whole computer: processor, ROM, RAM, clock, address decoding.
func TestComputer(t *testing.T) {
	b := newBench(t)
	// Sum 1..10 into $10, then stop: LDA #0; LDX #10; loop: STX $11; CLC; ADC $11; DEX; BNE loop; STA $10; JMP self
	prog := []uint32{0xa9, 0, 0xa2, 10, 0x86, 0x11, 0x18, 0x65, 0x11, 0xca, 0xd0, 0xf8, 0x85, 0x10, 0x4c, 0x0e, 0xff}
	rom := make([]uint32, 256)
	copy(rom, prog)
	rom[0xfc], rom[0xfd] = 0x00, 0xff
	cpu := NewCPU6502()
	defer cpu.Close()
	b.add("ck", NewClockGen(), []string{"clk"}, 1e6, 0.5, 1)
	b.add("cpu", cpu, []string{"clk", "", "", "", "", "a", "d", "rw", ""}, 20e-9)
	b.net("a.0")
	b.add("inv", NewGate("not", 1, 1), []string{"a.15", "lo"}, 10e-9)
	low := func(id string, el Element, nets ...string) { // address pins on the low 8 lines
		b.add(id, el, append([]string{"a"}, nets...), 50e-9)
	}
	low("rom", NewMemory(8, 8, true, rom), "a.15", "d")
	ram := NewMemory(8, 8, false, nil)
	low("ram", ram, "lo", "rw", "clk", "d")
	b.start()
	t0 := time.Now()
	b.run(1e-3)
	t.Logf("1000 cycles took %v, %d events", time.Since(t0), b.s.events)
	if ram.Data()[0x10] != 55 {
		t.Errorf("1+…+10 = %d", ram.Data()[0x10])
	}
}

func TestAssembler(t *testing.T) {
	m, err := Assemble(`
OUT = $8000
start:  LDX #0
loop:   LDA text,X   ; a letter
        BEQ done
        STA OUT
        INX
        BNE loop
done:   JMP done
text:   .byte "Hi; you", 13, 0
`, 8)
	if err != nil {
		t.Fatal(err)
	}
	mem := make([]byte, 65536)
	for i, v := range m {
		mem[0xff00+i] = byte(v)
	}
	var out []byte
	c := NewCPU6502()
	defer c.Close()
	for i := 0; i < 500; i++ {
		a, d, w, _ := c.Bus()
		if w && a == 0x8000 {
			out = append(out, d)
		}
		c.Tick(mem[a])
	}
	if string(out) != "Hi; you\r" {
		t.Errorf("printed %q", out)
	}
	for _, bad := range []string{"LDA", "FOO #1", "BNE nowhere", "LDA #", "x: NOP\nx: NOP", ".org $10\nNOP"} {
		if _, err := Assemble(bad, 8); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// The screen shows what is written at its next frame, not before, and
// calls 60 times a second; once time (nearly) stands still it shows the
// memory as it is.
func TestVideo(t *testing.T) {
	b := newBench(t)
	v := NewVideo(32)
	b.add("addr", NewLogicIn(10), []string{"a"}, 33)
	b.add("d", NewLogicIn(8), []string{"d"}, 0x1e)
	b.add("rw", NewLogicIn(1), []string{"rw"}, 0)
	b.add("v", v, []string{"a", "", "rw", "", "d", "frame"}, 100e-9)
	b.start()
	pic := func() string { return v.View(0).(map[string]any)["pix"].(string) }
	black, dot := strings.Repeat("0", 1024), strings.Repeat("0", 33)+"e"+strings.Repeat("0", 990)
	b.run(1.0 / 60 * 0.9)
	v.at = time.Now() // (as if a frame had just been: real time)
	if pic() != black {
		t.Error("a pixel shows before the frame is over")
	}
	v.at = time.Time{}
	if pic() != dot {
		t.Error("in slow motion the pixel should show at once")
	}
	b.run(1.0 / 60 * 0.2)
	if pic() != dot {
		t.Error("the pixel should show in the next frame")
	}
	b.near("frames per second", b.freq("frame", 0.5).Freq, 60, 0.1)
}
