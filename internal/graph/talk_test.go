package graph

import "testing"

func TestTalkRecordsTheMic(t *testing.T) {
	r := NewRuntime(48000)
	in, l, rr := make([]float32, 128), make([]float32, 128), make([]float32, 128)
	for i := range in {
		in[i] = float32(i) / 128
	}
	r.Process(in, l, rr)
	buf := make([]float32, 1024)
	if n := r.ReadTalk(buf); n != 0 {
		t.Fatalf("recorded %d samples while not talking", n)
	}
	r.SetTalk(true)
	r.Process(in, l, rr)
	r.Process(in, l, rr)
	if n := r.ReadTalk(buf); n != 256 || buf[5] != in[5] || buf[133] != in[5] {
		t.Fatalf("recorded %d samples (%v, %v)", n, buf[5], buf[133])
	}
	if n := testing.AllocsPerRun(100, func() { r.Process(in, l, rr); r.ReadTalk(buf) }); n != 0 {
		t.Fatalf("%v allocations on the audio thread", n)
	}
}
