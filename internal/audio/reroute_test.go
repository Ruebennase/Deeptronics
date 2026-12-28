package audio

import (
	"testing"
	"unsafe"
)

// tone fills the output with a constant, so silence is easy to see.
type tone struct{}

func (tone) Process(in, outL, outR []float32) {
	for i := range outL {
		outL[i], outR[i] = 0.5, 0.5
	}
}

func testEngine() *Engine {
	return &Engine{
		proc: tone{}, outCh: 2, SampleRate: 48000,
		outL: make([]float32, MaxFrames), outR: make([]float32, MaxFrames), silence: make([]float32, MaxFrames),
		seenReroutes: rerouteCount(), drops: newDropouts(48000),
	}
}

// run calls the audio callback the way malgo does and returns the output.
func run(e *Engine, frames int) []float32 {
	out := make([]float32, frames*2)
	in := make([]float32, frames)
	outB := unsafe.Slice((*byte)(unsafe.Pointer(&out[0])), len(out)*4)
	inB := unsafe.Slice((*byte)(unsafe.Pointer(&in[0])), len(in)*4)
	e.callback(outB, inB, uint32(frames))
	return out
}

func loudest(x []float32) float32 {
	var m float32
	for _, v := range x {
		m = max(m, v, -v)
	}
	return m
}

func TestDeviceChangeMutesUntilUnmute(t *testing.T) {
	e := testEngine()
	if got := loudest(run(e, 256)); got != 0.5 {
		t.Fatalf("before a device change the output plays: peak %v, want 0.5", got)
	}
	simulateReroute() // e.g. the headset was unplugged
	if got := loudest(run(e, 256)); got != 0 {
		t.Fatalf("right after a device change the output must be silent: peak %v", got)
	}
	if !e.Stats().Muted {
		t.Fatal("Stats should report the mute")
	}
	if got := loudest(run(e, 2048)); got != 0 { // longer than MaxFrames: every chunk
		t.Fatalf("still muted later: peak %v", got)
	}
	e.Unmute()
	if got := loudest(run(e, 256)); got != 0.5 || e.Stats().Muted {
		t.Fatalf("after Unmute the output plays again: peak %v, muted %v", got, e.Stats().Muted)
	}
}

func TestMutedCallbackDoesNotAllocate(t *testing.T) {
	e := testEngine()
	out := make([]float32, 512)
	in := make([]float32, 256)
	outB := unsafe.Slice((*byte)(unsafe.Pointer(&out[0])), len(out)*4)
	inB := unsafe.Slice((*byte)(unsafe.Pointer(&in[0])), len(in)*4)
	simulateReroute()
	if n := testing.AllocsPerRun(100, func() { e.callback(outB, inB, 256) }); n != 0 {
		t.Fatalf("callback allocates %v times", n)
	}
}
