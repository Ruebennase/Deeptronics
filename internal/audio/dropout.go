package audio

// dropouts counts real gaps in the sound: moments when less audio has
// reached the device than time has passed.
//
// Some devices (Bluetooth above all) take audio in big chunks and call us
// several times quickly, then pause: the time between two calls says
// nothing then. What matters is the running balance: the time since the
// stream started minus the length of all the audio we were asked for.
// Bunched calls make it swing back and forth by up to a chunk; a real
// dropout (the system starved us, a device hiccup) pushes it up and it
// stays up. So a dropout is the balance rising above its highest swing so
// far by more than allow. The highest swing slowly forgets (leak), so a
// device clock running a little slower than the computer's (it drifts
// by a few ms an hour) is never counted.
//
// Only arithmetic: safe on the audio thread. One goroutine (the audio
// callback) calls tick; reset only while no callback can run.
type dropouts struct {
	sr     int64 // sample rate
	allow  int64 // ns above the highest swing that count as a dropout
	leak   int64 // ns the highest swing forgets per second
	t0     int64 // when the stream (re)started
	frames int64 // frames asked for since t0
	top    int64 // highest balance seen (leaking)
	last   int64 // previous tick (for the leak)
	n      uint64
}

func newDropouts(sampleRate uint32) dropouts {
	return dropouts{sr: int64(sampleRate), allow: 5e6, leak: 1e6}
}

// reset starts over (a new device stream).
func (d *dropouts) reset() { d.t0, d.frames, d.top, d.last = 0, 0, 0, 0 }

// tick is called at the start of each callback: now in ns, frames asked
// for. It reports whether a dropout happened since the previous call.
func (d *dropouts) tick(now int64, frames uint32) bool {
	if d.t0 == 0 {
		d.t0, d.last = now, now
		d.frames = int64(frames)
		return false
	}
	bal := (now - d.t0) - d.frames*1_000_000_000/d.sr
	d.frames += int64(frames)
	d.top -= (now - d.last) * d.leak / 1_000_000_000
	d.last = now
	out := false
	if bal > d.top+d.allow {
		d.n++
		out = true
	}
	d.top = max(d.top, bal)
	return out
}
