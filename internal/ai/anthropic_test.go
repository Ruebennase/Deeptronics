package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Ruebennase/Deeptronics/internal/graph"
)

// The events of a streamed answer. A block starts with its type and extra
// fields, and grows by deltas.
type sse []string

func block(typ, extra, delta, field string, parts ...string) sse {
	if extra != "" {
		extra = "," + extra
	}
	s := sse{fmt.Sprintf(`{"type":"content_block_start","index":#,"content_block":{"type":%q%s}}`, typ, extra)}
	for _, p := range parts {
		b, _ := json.Marshal(p)
		s = append(s, fmt.Sprintf(`{"type":"content_block_delta","index":#,"delta":{"type":%q,%q:%s}}`, delta, field, b))
	}
	return append(s, `{"type":"content_block_stop","index":#}`)
}

func end(why string) sse {
	return sse{`{"type":"message_delta","delta":{"stop_reason":"` + why + `"}}`, `{"type":"message_stop"}`}
}

func stream(parts ...sse) string {
	out := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"content\":[]}}\n\nevent: ping\ndata: {\"type\":\"ping\"}\n\n"
	for i, p := range parts {
		for _, e := range p {
			out += "data: " + strings.Replace(e, `"index":#`, fmt.Sprintf(`"index":%d`, i), 1) + "\n\n"
		}
	}
	return out
}

func askClaude(t *testing.T, reply string, progress func(Progress)) (Message, error) {
	srv := fakeAPI(t, func(*http.Request, map[string]any) {}, reply)
	return (&Anthropic{Key: "k", BaseURL: srv.URL}).Chat(context.Background(), "", "sys", convo, testTools, progress)
}

var thought = block("thinking", `"thinking":"","signature":""`, "signature_delta", "signature", "sig-", "1")

// Claude's thinking goes back with the call it led to, unchanged, and so do
// fields we don't know.
func TestAnthropicReplaysItsThinking(t *testing.T) {
	var doing []string
	m, err := askClaude(t, stream(thought,
		sse{`{"type":"content_block_start","index":#,"content_block":{"type":"redacted_thinking","data":"xyz"}}`, `{"type":"content_block_stop","index":#}`},
		block("tool_use", `"id":"t1","name":"get_patch","input":{},"new":7`, "", "partial_json"), end("tool_use")),
		func(p Progress) { doing = append(doing, p.Doing+p.Tool) })
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(doing, " "); !strings.HasPrefix(got, "thinking") || !strings.HasSuffix(got, "preparingget_patch") {
		t.Errorf("progress %q", got)
	}
	var body map[string]any
	srv := fakeAPI(t, func(_ *http.Request, b map[string]any) { body = b }, stream(block("text", "", "text_delta", "text", "Done."), end("end_turn")))
	a := &Anthropic{Key: "k", BaseURL: srv.URL}
	if _, err := a.Chat(context.Background(), "", "", []Message{{Role: "user", Text: "hi"}, m, {Role: "tool", CallID: "t1", Text: "{}"}}, testTools, nil); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(body["messages"].([]any)[1])
	want := `{"content":[{"signature":"sig-1","thinking":"","type":"thinking"},{"data":"xyz","type":"redacted_thinking"},{"id":"t1","input":{},"name":"get_patch","new":7,"type":"tool_use"}],"role":"assistant"}`
	if string(b) != want {
		t.Errorf("sent back\n%s, want\n%s", b, want)
	}
	if body["stream"] != true || body["max_tokens"].(float64) < 32000 {
		t.Errorf("stream %v, max_tokens %v", body["stream"], body["max_tokens"])
	}
}

// Whatever ends an answer early is said, and no half-finished call is run.
func TestAnthropicSaysWhenItWasCutOff(t *testing.T) {
	half := block("tool_use", `"id":"t1","name":"build","input":{}`, "input_json_delta", "partial_json", `{"parts":[{"na`)
	text := block("text", "", "text_delta", "text", "I'll build it.")
	for name, c := range map[string]struct {
		reply, want string
	}{
		"half a call":        {stream(text, half, end("max_tokens")), "cut off"},
		"a whole call":       {stream(text, block("tool_use", `"id":"t1","name":"build","input":{}`, "", ""), end("max_tokens")), "cut off"},
		"only thinking":      {stream(thought, end("max_tokens")), "cut off"},
		"nothing":            {stream(end("end_turn")), "without an answer"},
		"thinking, then end": {stream(thought, end("end_turn")), "without an answer"},
		"full":               {stream(text, end("model_context_window_exceeded")), "too long"},
		"refused": {stream(sse{`{"type":"message_delta","delta":{"stop_reason":"refusal","stop_details":{"type":"refusal","explanation":"no mains"}}}`,
			`{"type":"message_stop"}`}), "declined to answer this: no mains"},
		"unknown reason": {stream(text, end("tea_break")), "tea_break"},
		"broken off":     {stream(text, half), "broke off"},
		"overloaded":     {stream(text, sse{`{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`}), "Overloaded"},
	} {
		m, err := askClaude(t, c.reply, nil)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
		if len(m.Calls) != 0 {
			t.Errorf("%s: a call to run: %+v", name, m.Calls)
		}
		if strings.Contains(c.reply, "build it") && m.Text != "I'll build it." {
			t.Errorf("%s: text %q", name, m.Text)
		}
	}
}

// A call with broken JSON is answered with an error, not run.
func TestAnthropicBrokenCall(t *testing.T) {
	m, err := askClaude(t, stream(block("tool_use", `"id":"t1","name":"get_patch","input":{}`, "input_json_delta", "partial_json", `{"a":`), end("tool_use")), nil)
	if err != nil || len(m.Calls) != 1 || m.Calls[0].Bad != `{"a":` || !json.Valid(m.Raw) {
		t.Fatalf("%+v, %v", m, err)
	}
	if _, _, err := (&Copilot{}).exec(m.Calls[0]); err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Errorf("error %v", err)
	}
}

// Silence ends the wait; Stop ends it at once.
func TestAnthropicSilenceAndStop(t *testing.T) {
	quit := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, stream(thought))
		w.(http.Flusher).Flush()
		<-quit
	}))
	defer srv.Close()
	defer close(quit)
	a := &Anthropic{Key: "k", BaseURL: srv.URL}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	if _, err := a.Chat(ctx, "", "", convo, nil, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
	defer func(d time.Duration) { maxSilence = d }(maxSilence)
	maxSilence = 100 * time.Millisecond
	if _, err := a.Chat(context.Background(), "", "", convo, nil, nil); err == nil || !strings.Contains(err.Error(), "nothing came") {
		t.Errorf("silence: %v", err)
	}
}

// The whole loop: a cut-off answer shows its text and the reason, and the
// next request goes on from a history the API accepts.
func TestCutOffIsShown(t *testing.T) {
	replies := []string{
		stream(thought, block("text", "", "text_delta", "text", "Planning."), end("max_tokens")),
		stream(block("text", "", "text_delta", "text", "Going on."), end("end_turn")),
	}
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		bodies = append(bodies, b)
		io.WriteString(w, replies[len(bodies)-1])
	}))
	defer srv.Close()
	rt := graph.NewRuntime(48000)
	defer rt.Close()
	idle := make(chan bool, 4)
	var log []string
	c := New(rt, []Provider{&Anthropic{Key: "k", BaseURL: srv.URL}}, func(m map[string]any) {
		if m["kind"] == "assistant" || m["kind"] == "error" {
			log = append(log, m["text"].(string))
		}
		if m["kind"] == "busy" && m["busy"] == false {
			idle <- true
		}
	})
	for _, q := range []string{"build an organ", "go on"} {
		if err := c.Ask("anthropic", "", q, Place{}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-idle:
		case <-time.After(5 * time.Second):
			t.Fatal("still busy")
		}
	}
	if len(log) != 3 || log[0] != "Planning." || !strings.Contains(log[1], "smaller steps") || log[2] != "Going on." {
		t.Errorf("shown: %q", log)
	}
	var roles []string
	for _, m := range bodies[1]["messages"].([]any) {
		roles = append(roles, m.(map[string]any)["role"].(string))
	}
	if strings.Join(roles, " ") != "user assistant user" {
		t.Errorf("history %v", roles)
	}
}

// What Claude keeps of a conversation is only found again if each request
// begins exactly as the one before: byte for byte, tools included.
func TestAnthropicRequestsOnlyGrow(t *testing.T) {
	type request struct {
		Cache    map[string]string `json:"cache_control"`
		System   json.RawMessage   `json:"system"`
		Tools    json.RawMessage   `json:"tools"`
		Messages []json.RawMessage `json:"messages"`
	}
	var seen []request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q request
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			t.Error(err)
		}
		seen = append(seen, q)
		if len(seen)%3 != 0 { // two steps with a tool, then an answer
			io.WriteString(w, stream(thought, block("tool_use", fmt.Sprintf(`"id":"t%d","name":"get_patch","input":{}`, len(seen)), "", ""), end("tool_use")))
			return
		}
		io.WriteString(w, stream(block("text", "", "text_delta", "text", "Done."), end("end_turn")))
	}))
	defer srv.Close()
	rt := graph.NewRuntime(48000)
	defer rt.Close()
	idle := make(chan bool, 4)
	c := New(rt, []Provider{&Anthropic{Key: "k", BaseURL: srv.URL}}, func(m map[string]any) {
		if m["kind"] == "busy" && m["busy"] == false {
			idle <- true
		}
	})
	for range 2 {
		if err := c.Ask("anthropic", "", "look", Place{}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-idle:
		case <-time.After(5 * time.Second):
			t.Fatal("still busy")
		}
	}
	if len(seen) != 6 {
		t.Fatalf("%d requests, want 6", len(seen))
	}
	for i, q := range seen {
		if q.Cache["type"] != "ephemeral" || !strings.Contains(string(q.System), `"cache_control":{"type":"ephemeral"}`) {
			t.Errorf("request %d isn't marked to be kept", i)
		}
		if i == 0 {
			continue
		}
		was := seen[i-1]
		if string(q.System) != string(was.System) || string(q.Tools) != string(was.Tools) {
			t.Errorf("request %d: other instructions or tools", i)
		}
		if len(q.Messages) <= len(was.Messages) {
			t.Fatalf("request %d didn't grow", i)
		}
		for j, m := range was.Messages {
			if string(q.Messages[j]) != string(m) {
				t.Errorf("request %d: message %d changed\n%s\n%s", i, j, m, q.Messages[j])
			}
		}
	}
}
