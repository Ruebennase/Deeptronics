package graph_test

import (
	"sync"
	"testing"
	"time"

	"github.com/Ruebennase/Deeptronics/internal/graph"
)

// Wires come and go while the display reads and the tutor measures: the
// readings always belong to the circuit that is running. (Only wires
// change here, so the number of parts stays the same. This once crashed
// the program.)
func TestReadingWhileWiring(t *testing.T) {
	k := newKit(t)
	var rs []string
	for i := 0; i < 30; i++ {
		rs = append(rs, k.add("resistor", nil, nil))
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	loop := func(f func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
					f()
				}
			}
		}()
	}
	loop(func() { k.Look(nil) })
	loop(func() {
		if k.Look(map[string]bool{rs[29]: true}).Nodes[rs[29]] == nil {
			t.Error("the part was there all the time, but nothing was read")
		}
	})
	loop(func() { k.Check() })
	loop(func() {
		if _, _, err := k.Measure([]graph.Probe{{Node: rs[29], Port: "out:b"}}, 1e-6, time.Second); err != nil {
			t.Error(err)
		}
	})
	for stop := time.Now().Add(1500 * time.Millisecond); time.Now().Before(stop); {
		for i := 1; i < len(rs); i++ {
			k.ok(k.Connect(graph.Wire{From: rs[i-1], Out: "b", To: rs[i], In: "a"}))
		}
		for i := 1; i < len(rs); i++ {
			k.ok(k.Disconnect(graph.Wire{From: rs[i-1], Out: "b", To: rs[i], In: "a"}))
		}
	}
	close(done)
	wg.Wait()
}
