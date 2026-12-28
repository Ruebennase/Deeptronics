package audio

import "sync/atomic"

// Ring is a lock-free single-producer / single-consumer queue of float32
// samples. Exactly one goroutine (usually the audio thread) may Write and
// exactly one other goroutine may Read.
//
// How it stays safe without locks: the writer fills slots first and only
// then publishes the new write position with an atomic store; the reader
// loads that position atomically before touching the slots. Go's memory
// model guarantees the reader then sees the finished samples. Same idea in
// the other direction for the read position, so the writer never
// overwrites unread data. When the ring is full, new samples are dropped
// rather than blocking the audio thread.
type Ring struct {
	buf  []float32
	mask uint64        // len(buf)-1; len is a power of two so we can mask instead of modulo
	w    atomic.Uint64 // total samples ever written
	r    atomic.Uint64 // total samples ever read
}

// NewRing makes a ring holding at least size samples (rounded up to a
// power of two).
func NewRing(size int) *Ring {
	n := 1
	for n < size {
		n <<= 1
	}
	return &Ring{buf: make([]float32, n), mask: uint64(n - 1)}
}

// Write appends as many samples as fit and returns how many were taken.
// Safe for the audio thread: no allocation, no locks.
func (q *Ring) Write(src []float32) int {
	w, r := q.w.Load(), q.r.Load()
	free := uint64(len(q.buf)) - (w - r)
	n := min(uint64(len(src)), free)
	for i := range n {
		q.buf[(w+i)&q.mask] = src[i]
	}
	q.w.Store(w + n) // publish
	return int(n)
}

// Read moves up to len(dst) samples into dst and returns how many.
func (q *Ring) Read(dst []float32) int {
	r, w := q.r.Load(), q.w.Load()
	n := min(uint64(len(dst)), w-r)
	for i := range n {
		dst[i] = q.buf[(r+i)&q.mask]
	}
	q.r.Store(r + n) // hand the slots back to the writer
	return int(n)
}

// Free reports how many samples can be written without dropping any.
// Only meaningful to the writer (the reader can only make it grow).
func (q *Ring) Free() int { return len(q.buf) - int(q.w.Load()-q.r.Load()) }

// Available reports how many samples are waiting to be read.
func (q *Ring) Available() int { return int(q.w.Load() - q.r.Load()) }
