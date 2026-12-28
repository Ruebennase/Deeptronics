package audio

import "testing"

func TestRingOrderAndFull(t *testing.T) {
	q := NewRing(5) // rounds up to 8
	if n := q.Write([]float32{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}); n != 8 {
		t.Fatalf("wrote %d, want 8 (full ring drops the rest)", n)
	}
	dst := make([]float32, 3)
	if n := q.Read(dst); n != 3 || dst[0] != 1 || dst[2] != 3 {
		t.Fatalf("read %d %v", n, dst)
	}
	q.Write([]float32{11, 12}) // wraps around the end of the buffer
	all := make([]float32, 16)
	n := q.Read(all)
	want := []float32{4, 5, 6, 7, 8, 11, 12}
	if n != len(want) {
		t.Fatalf("read %d, want %d", n, len(want))
	}
	for i, v := range want {
		if all[i] != v {
			t.Fatalf("at %d got %v want %v", i, all[i], v)
		}
	}
}

// Run with -race: one writer goroutine, one reader, values must arrive
// complete and in order.
func TestRingConcurrent(t *testing.T) {
	q := NewRing(64)
	const total = 200000
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]float32, 7)
		next := float32(0)
		for next < total {
			for i := range buf {
				buf[i] = next + float32(i)
			}
			next += float32(q.Write(buf))
		}
	}()
	got := float32(0)
	dst := make([]float32, 13)
	for got < total {
		n := q.Read(dst)
		for i := range n {
			if dst[i] != got {
				t.Fatalf("got %v want %v", dst[i], got)
			}
			got++
		}
	}
	<-done
}
