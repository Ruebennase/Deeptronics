package graph

import "sync/atomic"

// Push-to-talk for spoken copilot commands. While talk is on, the audio
// thread copies the mic into a lock-free ring for the speech recorder,
// from where it goes to the transcription.

const talkRingLen = 1 << 16 // samples: over a second at 48 kHz, drained every few ms

// talkRing is a single-producer (audio thread) / single-consumer queue.
type talkRing struct {
	buf  [talkRingLen]float32
	w, r atomic.Uint64
}

func (q *talkRing) write(src []float32) {
	w, r := q.w.Load(), q.r.Load()
	n := min(uint64(len(src)), talkRingLen-(w-r)) // full: drop the rest
	for i := range n {
		q.buf[(w+i)&(talkRingLen-1)] = src[i]
	}
	q.w.Store(w + n)
}

func (q *talkRing) read(dst []float32) int {
	r, w := q.r.Load(), q.w.Load()
	n := min(uint64(len(dst)), w-r)
	for i := range n {
		dst[i] = q.buf[(r+i)&(talkRingLen-1)]
	}
	q.r.Store(r + n)
	return int(n)
}

type talker struct {
	on   atomic.Bool
	ring talkRing
}

// SetTalk switches push-to-talk on or off (safe from any goroutine).
func (r *Runtime) SetTalk(on bool) { r.talk.on.Store(on) }

// Talking reports whether push-to-talk is on.
func (r *Runtime) Talking() bool { return r.talk.on.Load() }

// NeedsInput reports whether push-to-talk is held. The engine opens the mic only then.
func (r *Runtime) NeedsInput() bool { return r.talk.on.Load() }

// ReadTalk moves recorded mic samples into dst and returns how many.
// One reader at a time.
func (r *Runtime) ReadTalk(dst []float32) int { return r.talk.ring.read(dst) }

// SampleRate is the rate the runtime runs at.
func (r *Runtime) SampleRate() float64 { return r.sr }
