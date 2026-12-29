package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A conversation with a finished tool round: the shape both APIs must
// translate.
var convo = []Message{
	{Role: "user", Text: "add a sine"},
	{Role: "assistant", Text: "Sure.", Calls: []ToolCall{
		{ID: "c1", Name: "add_node", Args: json.RawMessage(`{"type":"sine"}`)},
		{ID: "c2", Name: "get_patch"},
	}},
	{Role: "tool", CallID: "c1", Text: `{"id":"n1"}`},
	{Role: "tool", CallID: "c2", Text: `{}`},
}

var testTools = []Tool{{Name: "add_node", Description: "Add a node.", Schema: obj(map[string]any{"type": str("t")}, "type")}}

func fakeAPI(t *testing.T, check func(r *http.Request, body map[string]any), reply string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		if len(b) > 0 {
			if err := json.Unmarshal(b, &body); err != nil {
				t.Errorf("request is not JSON: %v", err)
			}
		}
		check(r, body)
		io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAnthropicRequestAndReply(t *testing.T) {
	srv := fakeAPI(t, func(r *http.Request, body map[string]any) {
		if r.URL.Path != "/v1/messages" || r.Header.Get("x-api-key") != "k" || r.Header.Get("anthropic-version") == "" {
			t.Errorf("bad request: %s %v", r.URL.Path, r.Header)
		}
		if body["model"] != "claude-test" || body["system"].([]any)[0].(map[string]any)["text"] != "sys" || body["max_tokens"] == nil {
			t.Errorf("body: model %v system %v", body["model"], body["system"])
		}
		msgs := body["messages"].([]any)
		if len(msgs) != 3 {
			t.Fatalf("%d messages, want 3 (user, assistant, user with both tool results)", len(msgs))
		}
		last := msgs[2].(map[string]any)
		blocks := last["content"].([]any)
		if last["role"] != "user" || len(blocks) != 2 || blocks[0].(map[string]any)["type"] != "tool_result" ||
			blocks[1].(map[string]any)["tool_use_id"] != "c2" {
			t.Errorf("tool results: %v", last)
		}
		asst := msgs[1].(map[string]any)["content"].([]any)
		if len(asst) != 3 || asst[1].(map[string]any)["type"] != "tool_use" || asst[2].(map[string]any)["input"] == nil {
			t.Errorf("assistant turn: %v", asst)
		}
		tool := body["tools"].([]any)[0].(map[string]any)
		if tool["input_schema"] == nil {
			t.Errorf("tool without input_schema: %v", tool)
		}
	}, stream(block("text", "", "text_delta", "text", "Adding."), block("tool_use", `"id":"tu1","name":"connect","input":{}`, "input_json_delta", "partial_json", `{"from"`, `:"n1"}`), end("tool_use")))

	a := &Anthropic{Key: "k", BaseURL: srv.URL}
	m, err := a.Chat(context.Background(), "claude-test", "sys", convo, testTools, nil)
	if err != nil {
		t.Fatal(err)
	}
	if m.Text != "Adding." || len(m.Calls) != 1 || m.Calls[0].ID != "tu1" || string(m.Calls[0].Args) != `{"from":"n1"}` {
		t.Fatalf("reply %+v", m)
	}
}

func TestOpenAIRequestAndReply(t *testing.T) {
	srv := fakeAPI(t, func(r *http.Request, body map[string]any) {
		if r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("bad request: %s", r.URL.Path)
		}
		if body["instructions"] != "sys" {
			t.Errorf("instructions %v", body["instructions"])
		}
		in := body["input"].([]any)
		if len(in) != 6 {
			t.Fatalf("input %v: want user, assistant text, 2 function_calls, 2 outputs", in)
		}
		if u := in[0].(map[string]any); u["role"] != "user" || u["content"] != "add a sine" {
			t.Errorf("user item %v", u)
		}
		// convo's assistant turn has no Raw (as if written by Claude), so
		// it is rebuilt from Text and Calls; its text comes first.
		fc := in[1].(map[string]any)
		if fc["role"] != "assistant" || fc["content"] != "Sure." {
			t.Errorf("assistant text item %v", fc)
		}
		if fc := in[2].(map[string]any); fc["type"] != "function_call" || fc["call_id"] != "c1" || fc["arguments"] != `{"type":"sine"}` {
			t.Errorf("function_call item %v", fc)
		}
		if out := in[4].(map[string]any); out["type"] != "function_call_output" || out["call_id"] != "c1" {
			t.Errorf("output item %v", out)
		}
		tool := body["tools"].([]any)[0].(map[string]any)
		if tool["type"] != "function" || tool["name"] != "add_node" || tool["parameters"] == nil {
			t.Errorf("tool %v", tool)
		}
		if _, ok := body["temperature"]; ok {
			t.Error("temperature sent: reasoning models reject it")
		}
	}, `{"output":[{"type":"reasoning","id":"rs_1","summary":[]},{"type":"function_call","id":"fc_1","call_id":"call_1","name":"connect","arguments":"{\"from\":\"n1\"}"}]}`)

	o := &OpenAI{Key: "k", BaseURL: srv.URL}
	m, err := o.Chat(context.Background(), "", "sys", convo, testTools, nil)
	if err != nil {
		t.Fatal(err)
	}
	if m.Text != "" || len(m.Calls) != 1 || m.Calls[0].ID != "call_1" || m.Calls[0].Name != "connect" || string(m.Calls[0].Args) != `{"from":"n1"}` {
		t.Fatalf("reply %+v", m)
	}
	if m.RawFrom != "openai" || !strings.Contains(string(m.Raw), "rs_1") {
		t.Fatalf("raw items not kept: %s", m.Raw)
	}
}

// The reasoning that led to a function call must go back with its result,
// as the model sent it.
func TestOpenAIReplaysItsOwnItems(t *testing.T) {
	var got []any
	srv := fakeAPI(t, func(_ *http.Request, body map[string]any) { got = body["input"].([]any) },
		`{"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Done."}]}]}`)
	o := &OpenAI{Key: "k", BaseURL: srv.URL}
	prev := Message{Role: "assistant", RawFrom: "openai", Calls: []ToolCall{{ID: "call_1", Name: "get_patch"}},
		Raw: json.RawMessage(`[{"type":"reasoning","id":"rs_1","summary":[]},{"type":"function_call","id":"fc_1","call_id":"call_1","name":"get_patch","arguments":"{}"}]`)}
	m, err := o.Chat(context.Background(), "", "", []Message{{Role: "user", Text: "hi"}, prev, {Role: "tool", CallID: "call_1", Text: "{}"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if m.Text != "Done." {
		t.Fatalf("text %q", m.Text)
	}
	if len(got) != 4 || got[1].(map[string]any)["id"] != "rs_1" || got[2].(map[string]any)["id"] != "fc_1" {
		t.Fatalf("input %v", got)
	}
}

func TestAPIErrorsAreReadable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":{"message":"Incorrect API key provided"}}`)
	}))
	defer srv.Close()
	_, err := (&OpenAI{Key: "bad", BaseURL: srv.URL}).Chat(context.Background(), "", "", nil, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "Incorrect API key") || !strings.Contains(err.Error(), "401") {
		t.Fatalf("error %v", err)
	}
}

func TestOpenAIModelsKeepsChatModels(t *testing.T) {
	srv := fakeAPI(t, func(*http.Request, map[string]any) {},
		`{"data":[{"id":"text-embedding-3-large","created":3},{"id":"gpt-6.2-sol","created":9},{"id":"gpt-image-2","created":8},{"id":"gpt-5.6-luna","created":5}]}`)
	ids, err := (&OpenAI{Key: "k", BaseURL: srv.URL}).Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(ids, ",") != "gpt-6.2-sol,gpt-5.6-luna" {
		t.Fatalf("models %v", ids)
	}
}
