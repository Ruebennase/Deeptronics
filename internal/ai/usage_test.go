package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Ruebennase/Deeptronics/internal/graph"
)

// Claude sums a long conversation up: the summary goes back as it came, and
// what writing it took is counted.
func TestAnthropicShortens(t *testing.T) {
	sum := sse{`{"type":"content_block_start","index":#,"content_block":{"type":"compaction","content":null}}`,
		`{"type":"content_block_delta","index":#,"delta":{"type":"compaction_delta","content":"A lamp was built.","new":1}}`, `{"type":"content_block_stop","index":#}`}
	fin := sse{`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"input_tokens":900,"output_tokens":50,"iterations":[` +
		`{"type":"compaction","input_tokens":1000,"cache_read_input_tokens":50000,"output_tokens":700},{"type":"message","input_tokens":900,"cache_creation_input_tokens":8000,"output_tokens":50}]}}`, `{"type":"message_stop"}`}
	var doing []string
	m, err := askClaude(t, stream(sum, thought, block("tool_use", `"id":"t1","name":"get_patch","input":{}`, "", ""), fin), func(p Progress) { doing = append(doing, p.Doing) })
	if err != nil {
		t.Fatal(err)
	}
	if want := (Usage{In: 59900, Cached: 50000, Out: 750, Size: 8950, Short: true}); m.Usage != want {
		t.Errorf("usage %+v, want %+v", m.Usage, want)
	}
	if doing[0] != "summing up" {
		t.Errorf("progress %v", doing)
	}
	for model, want := range map[string]bool{"claude-opus-5-6": true, "claude-haiku-4-5": false} {
		var body map[string]any
		var beta string
		srv := fakeAPI(t, func(r *http.Request, b map[string]any) { body, beta = b, r.Header.Get("anthropic-beta") }, stream(block("text", "", "text_delta", "text", "Done."), end("end_turn")))
		if _, err := (&Anthropic{Key: "k", BaseURL: srv.URL}).Chat(context.Background(), model, "", []Message{{Role: "user", Text: "hi"}, m, {Role: "tool", CallID: "t1", Text: "{}"}}, nil, nil); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(body["messages"])
		if strings.Contains(string(b), `{"content":"A lamp was built.","new":1,"type":"compaction"}`) != want || (body["context_management"] != nil) != want || (beta != "") != want {
			t.Errorf("%s: beta %q, sent %s", model, beta, b)
		}
	}
}

// OpenAI: what the summary replaces is no longer sent; a call keeps its answer.
func TestOpenAIShortens(t *testing.T) {
	var body map[string]any
	srv := fakeAPI(t, func(_ *http.Request, b map[string]any) { body = b },
		`{"output":[{"type":"compaction","id":"cmp_1","encrypted_content":"xx"},{"type":"function_call","call_id":"c9","name":"get_patch","arguments":"{}"}],
		"usage":{"input_tokens":52000,"input_tokens_details":{"cached_tokens":40000},"output_tokens":300}}`)
	o := &OpenAI{Key: "k", BaseURL: srv.URL}
	m, err := o.Chat(context.Background(), "", "", convo, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Usage{In: 52000, Cached: 40000, Out: 300, Size: 52300, Short: true}); m.Usage != want {
		t.Errorf("usage %+v, want %+v", m.Usage, want)
	}
	if body["context_management"] == nil {
		t.Error("shortening not asked for")
	}
	if _, err := o.Chat(context.Background(), "", "", append(append([]Message(nil), convo...), m, Message{Role: "tool", CallID: "c9", Text: "{}"}), nil, nil); err != nil {
		t.Fatal(err)
	}
	in := body["input"].([]any)
	if len(in) != 3 || in[0].(map[string]any)["encrypted_content"] != "xx" || in[2].(map[string]any)["call_id"] != "c9" {
		t.Errorf("sent %v", in)
	}
	// a call before the summary whose answer comes after it: nothing is cut
	odd := []any{map[string]any{"type": "function_call", "call_id": "a"}, map[string]any{"type": "compaction"}, map[string]any{"type": "function_call_output", "call_id": "a"}}
	if got := afterSummary(odd); len(got) != 3 {
		t.Errorf("cut to %v", got)
	}
}

// A model that doesn't know shortening is asked without it, from then on.
func TestCantShorten(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if b, _ := io.ReadAll(r.Body); strings.Contains(string(b), "context_management") {
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"Unsupported parameter: context_management"}}`)
			return
		}
		io.WriteString(w, `{"output":[{"type":"message","content":[{"type":"output_text","text":"Hi."}]}]}`)
	}))
	defer srv.Close()
	defer cantShorten.Delete("old-model")
	for want := 2; want <= 3; want++ { // first twice, then once
		if m, err := (&OpenAI{Key: "k", BaseURL: srv.URL}).Chat(context.Background(), "old-model", "", convo, nil, nil); err != nil || m.Text != "Hi." || asked != want {
			t.Fatalf("%+v, %v; asked %d times, want %d", m, err, asked, want)
		}
	}
}

// The chat says what a request took, all its steps together, and warns once
// that the conversation is long.
func TestUsageIsShown(t *testing.T) {
	look := func(size int) Message {
		return Message{Role: "assistant", Calls: []ToolCall{call("c", "get_patch", "{}")}, Usage: Usage{In: size, Cached: size / 2, Out: 10, Size: size}}
	}
	say := func(size int) Message {
		return Message{Role: "assistant", Text: "ok", Usage: Usage{In: size, Cached: size / 2, Out: 10, Size: size}}
	}
	f := &fakeModel{turns: []Message{look(10000), say(12000), say(longTalk), say(longTalk + 1000), {Role: "assistant", Text: "ok"}}}
	rt := graph.NewRuntime(48000)
	defer rt.Close()
	idle := make(chan bool, 9)
	var got []map[string]any
	c := New(rt, []Provider{f}, func(m map[string]any) {
		if m["kind"] == "usage" {
			got = append(got, m)
		}
		if m["kind"] == "busy" && m["busy"] == false {
			idle <- true
		}
	})
	for range 4 {
		if err := c.Ask("fake", "", "hm", Place{}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-idle:
		case <-time.After(5 * time.Second):
			t.Fatal("still busy")
		}
	}
	if len(got) != 3 { // (the last answer came without numbers)
		t.Fatalf("shown %v", got)
	}
	if g := got[0]; g["steps"] != 2 || g["in"] != 22000 || g["cached"] != 11000 || g["out"] != 20 || g["long"] != false {
		t.Errorf("first: %v", g)
	}
	if got[1]["long"] != true || got[2]["long"] != false {
		t.Errorf("warned: %v, %v; want once", got[1]["long"], got[2]["long"])
	}
}
