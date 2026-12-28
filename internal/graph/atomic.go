package graph

import (
	"math"
	"sync/atomic"
)

// AtomicFloat is a float32 that one goroutine can write while another
// reads it, without locks.
type AtomicFloat struct{ bits atomic.Uint32 }

func (a *AtomicFloat) Load() float32   { return math.Float32frombits(a.bits.Load()) }
func (a *AtomicFloat) Store(v float32) { a.bits.Store(math.Float32bits(v)) }

// Finite replaces NaN and infinities with 0.
func Finite(x float32) float32 {
	if d := x - x; d != 0 { // NaN − NaN and Inf − Inf are NaN
		return 0
	}
	return x
}
