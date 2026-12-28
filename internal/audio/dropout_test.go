package audio

import "testing"

// run feeds a tracker callbacks of 128 frames at 48 kHz, at the times
// at(i) gives (ns), and returns how many dropouts it counted.
func runDropouts(n int, at func(i int) int64) uint64 {
	d := newDropouts(48000)
	for i := range n {
		d.tick(at(i), 128)
	}
	return d.n
}

const buf = int64(128) * 1_000_000_000 / 48000 // one buffer: 2.67 ms

func TestDropoutsSteady(t *testing.T) {
	if n := runDropouts(100000, func(i int) int64 { return 1e9 + int64(i)*buf }); n != 0 {
		t.Fatalf("steady calls: %d dropouts", n)
	}
}

// Bluetooth-like: three calls in quick succession, then a pause of three
// buffers. Old "late" counted one in three; there's no dropout.
func TestDropoutsBunchedCallsAreFine(t *testing.T) {
	n := runDropouts(100000, func(i int) int64 { return 1e9 + int64(i/3)*3*buf + int64(i%3)*100_000 })
	if n != 0 {
		t.Fatalf("bunched calls: %d dropouts", n)
	}
}

// A device clock 100 ppm slow for an hour: the balance creeps up 360 ms,
// never all at once.
func TestDropoutsSlowDeviceClock(t *testing.T) {
	calls := int(3600 * 48000 / 128)
	n := runDropouts(calls, func(i int) int64 { return 1e9 + int64(float64(i)*float64(buf)*1.0001) })
	if n != 0 {
		t.Fatalf("drifting clock: %d dropouts", n)
	}
}

// Real gaps: the stream stalls for 30 ms twice, minutes apart.
func TestDropoutsRealGaps(t *testing.T) {
	n := runDropouts(200000, func(i int) int64 {
		t := 1e9 + int64(i)*buf
		if i >= 50000 {
			t += 30e6
		}
		if i >= 150000 {
			t += 30e6
		}
		return t
	})
	if n != 2 {
		t.Fatalf("two stalls: %d dropouts", n)
	}
}

// A stall while bunched: still found.
func TestDropoutsGapWhileBunched(t *testing.T) {
	n := runDropouts(100000, func(i int) int64 {
		t := 1e9 + int64(i/3)*3*buf + int64(i%3)*100_000
		if i >= 60000 {
			t += 20e6
		}
		return t
	})
	if n != 1 {
		t.Fatalf("a stall among bunched calls: %d dropouts", n)
	}
}

// A device clock 100 ppm fast: the balance sinks 36 ms in ten minutes.
// A stall then must still count (the highest swing forgets, leak).
func TestDropoutsGapAfterFastClock(t *testing.T) {
	calls := int(600 * 48000 / 128)
	n := runDropouts(calls+1000, func(i int) int64 {
		t := 1e9 + int64(float64(i)*float64(buf)*0.9999)
		if i >= calls {
			t += 15e6
		}
		return t
	})
	if n != 1 {
		t.Fatalf("a stall after a fast clock: %d dropouts", n)
	}
}
