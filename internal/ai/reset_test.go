package ai

import (
	"context"
	"testing"
	"time"

	"github.com/Ruebennase/Deeptronics/internal/graph"
)

// slowModel answers its first question only when it is stopped.
type slowModel struct {
	fakeModel
	asked chan bool
}

func (f *slowModel) Chat(ctx context.Context, model, system string, msgs []Message, tools []Tool, p func(Progress)) (Message, error) {
	f.mu.Lock()
	first := len(f.seen) == 0
	f.mu.Unlock()
	m, err := f.fakeModel.Chat(ctx, model, system, msgs, tools, p)
	if first {
		f.asked <- true
		<-ctx.Done()
		return Message{Role: "assistant", Text: "half an answer", Usage: Usage{In: longTalk, Size: longTalk}}, ctx.Err()
	}
	return m, err
}

// New chat while the tutor works: nothing of the old conversation comes back,
// neither for the model nor in the chat.
func TestNewChatWhileWorking(t *testing.T) {
	f := &slowModel{asked: make(chan bool, 1)}
	rt := graph.NewRuntime(48000)
	defer rt.Close()
	idle := make(chan bool, 4)
	c := New(rt, []Provider{f}, func(m map[string]any) {
		if m["kind"] == "busy" && m["busy"] == false {
			idle <- true
		}
	})
	wait := func(ch chan bool) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatal("waited too long")
		}
	}
	if err := c.Ask("fake", "", "old question", Place{}); err != nil {
		t.Fatal(err)
	}
	wait(f.asked)
	c.Reset()
	wait(idle)
	if log := c.Info()["log"].([]map[string]any); len(log) != 0 {
		t.Errorf("the new chat shows %v", log)
	}
	if c.last != nil || c.warned {
		t.Error("something is remembered")
	}
	if err := c.Ask("fake", "", "new question", Place{}); err != nil {
		t.Fatal(err)
	}
	wait(idle)
	if got := f.seen[1]; len(got) != 1 {
		t.Errorf("the model was sent %d messages, want the new question alone: %+v", len(got), got)
	}
	if log := c.Info()["log"].([]map[string]any); len(log) != 2 {
		t.Errorf("the chat shows %v, want question and answer", log)
	}
}
