package ai

import (
	"context"
	"encoding/json"
	"strings"
)

// Anthropic talks to Claude through the Messages API.
type Anthropic struct {
	Key     Secret
	BaseURL string // default https://api.anthropic.com
	Model   string // default model; "" means DefaultModel()
}

func (a *Anthropic) ID() string    { return "anthropic" }
func (a *Anthropic) Title() string { return "Claude (Anthropic)" }
func (a *Anthropic) DefaultModel() string {
	if a.Model != "" {
		return a.Model
	}
	return "claude-opus-5-5"
}

func (a *Anthropic) url(path string) string {
	b := a.BaseURL
	if b == "" {
		b = "https://api.anthropic.com"
	}
	return strings.TrimRight(b, "/") + path
}

func (a *Anthropic) headers() map[string]string {
	return map[string]string{"x-api-key": string(a.Key), "anthropic-version": "2023-06-01"}
}

func (a *Anthropic) Models(ctx context.Context) ([]string, error) {
	var r struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := postJSON(ctx, "GET", a.url("/v1/models?limit=100"), a.headers(), nil, &r); err != nil {
		return nil, err
	}
	var ids []string
	for _, m := range r.Data {
		ids = append(ids, m.ID)
	}
	return ids, nil
}

// Content blocks of the Messages API, as we write them.
type aBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`          // tool_use
	Name      string          `json:"name,omitempty"`        // tool_use
	Input     json.RawMessage `json:"input,omitempty"`       // tool_use
	ToolUseID string          `json:"tool_use_id,omitempty"` // tool_result
	Content   string          `json:"content,omitempty"`     // tool_result
}

type aMessage struct {
	Role    string `json:"role"`
	Content []any  `json:"content"` // aBlock, or Claude's own block as it came
}

// maxAnswer is the most tokens one answer may have. Claude's thinking counts
// too, so a low limit cuts long steps off, or leaves nothing but thinking.
// It is a limit, not a wish: only what is written costs.
const maxAnswer = 64000

func (a *Anthropic) Chat(ctx context.Context, model, system string, msgs []Message, tools []Tool, progress func(Progress)) (Message, error) {
	// Claude wants tool results inside a user turn, and consecutive
	// results for one assistant turn in the same user message.
	var out []aMessage
	add := func(role string, b any) {
		if n := len(out); n > 0 && out[n-1].Role == role {
			out[n-1].Content = append(out[n-1].Content, b)
			return
		}
		out = append(out, aMessage{Role: role, Content: []any{b}})
	}
	for _, m := range msgs {
		switch m.Role {
		case "user":
			add("user", aBlock{Type: "text", Text: m.Text})
		case "tool":
			add("user", aBlock{Type: "tool_result", ToolUseID: m.CallID, Content: m.Text})
		case "assistant":
			var raw []json.RawMessage
			if m.RawFrom == a.ID() && json.Unmarshal(m.Raw, &raw) == nil && len(raw) > 0 {
				// Claude's own blocks, unchanged: with its thinking it
				// goes on where it was instead of starting again. (A
				// model that can't read another's thinking ignores it.)
				for _, b := range raw {
					add("assistant", b)
				}
				continue
			}
			// Written by another provider or by us ("(failed …)").
			if m.Text != "" {
				add("assistant", aBlock{Type: "text", Text: m.Text})
			}
			for _, c := range m.Calls {
				args := c.Args
				if len(args) == 0 {
					args = json.RawMessage("{}")
				}
				add("assistant", aBlock{Type: "tool_use", ID: c.ID, Name: c.Name, Input: args})
			}
		}
	}
	var ts []map[string]any
	for _, t := range tools {
		// eager: a long call arrives while it is written, not after
		// minutes of silence; in return its JSON is not checked for us.
		ts = append(ts, map[string]any{"name": t.Name, "description": t.Description, "input_schema": t.Schema, "eager_input_streaming": true})
	}
	if model == "" {
		model = a.DefaultModel()
	}
	body := map[string]any{"model": model, "max_tokens": maxAnswer, "stream": true, "messages": out, "tools": ts}
	// Every step sends the whole conversation again. Claude keeps what is
	// marked for 5 minutes (longer with each use), and what it still knows
	// costs a fraction: the tools and instructions, which never change, and
	// the conversation up to its last block, which only ever grows.
	keep := map[string]any{"type": "ephemeral"}
	body["cache_control"] = keep
	if system != "" {
		body["system"] = []any{map[string]any{"type": "text", "text": system, "cache_control": keep}}
	}
	r := aReader{progress: progress}
	if err := postStream(ctx, a.url("/v1/messages"), a.headers(), body, r.event); err != nil {
		return Message{Role: "assistant", Text: r.text()}, err
	}
	return r.message(a.ID())
}

// aReader puts an answer together from the events of its stream.
type aReader struct {
	progress func(Progress)
	blocks   []*aPart
	stop     string // why it ended
	why      string // for a refusal
}

type aPart struct {
	fields map[string]json.RawMessage // as it came, unknown fields too
	kind   string
	// What the deltas add up to.
	text, thinking, signature, input strings.Builder
}

func (r *aReader) event(data []byte) (last bool, err error) {
	var e struct {
		Type  string                     `json:"type"`
		Index int                        `json:"index"`
		Block map[string]json.RawMessage `json:"content_block"`
		Delta struct {
			Type      string `json:"type"`
			Text      string `json:"text"`
			Thinking  string `json:"thinking"`
			Signature string `json:"signature"`
			JSON      string `json:"partial_json"`
			Stop      string `json:"stop_reason"`
			Details   *struct {
				Explanation string `json:"explanation"`
			} `json:"stop_details"`
		} `json:"delta"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &e); err != nil {
		return false, err
	}
	switch e.Type {
	case "content_block_start":
		if e.Index != len(r.blocks) || e.Block == nil {
			return false, errBroke
		}
		p := &aPart{fields: e.Block}
		for name, to := range map[string]*strings.Builder{"text": &p.text, "thinking": &p.thinking, "signature": &p.signature} {
			to.WriteString(p.field(name))
		}
		p.kind = p.field("type")
		r.blocks = append(r.blocks, p)
		r.tell(p)
	case "content_block_delta":
		if e.Index < 0 || e.Index >= len(r.blocks) {
			return false, errBroke
		}
		p := r.blocks[e.Index]
		p.text.WriteString(e.Delta.Text)
		p.thinking.WriteString(e.Delta.Thinking)
		p.signature.WriteString(e.Delta.Signature)
		p.input.WriteString(e.Delta.JSON)
		r.tell(p)
	case "message_delta":
		if e.Delta.Stop != "" {
			r.stop = e.Delta.Stop
		}
		if e.Delta.Details != nil {
			r.why = e.Delta.Details.Explanation
		}
	case "message_stop":
		return true, nil
	case "error": // e.g. overloaded, in the middle of an answer
		return false, &apiError{"Claude reports: " + e.Error.Message + ". Ask again"}
	}
	return false, nil // (ping, and events yet to be invented)
}

func (p *aPart) field(name string) (s string) {
	json.Unmarshal(p.fields[name], &s)
	return s
}

func (r *aReader) tell(p *aPart) {
	if r.progress == nil {
		return
	}
	switch p.kind {
	case "thinking", "redacted_thinking":
		r.progress(Progress{Doing: "thinking"})
	case "text":
		r.progress(Progress{Doing: "writing", Chars: p.text.Len()})
	case "tool_use":
		r.progress(Progress{Doing: "preparing", Tool: p.field("name"), Chars: p.input.Len()})
	}
}

func (r *aReader) text() string {
	var texts []string
	for _, p := range r.blocks {
		if p.text.Len() > 0 {
			texts = append(texts, p.text.String())
		}
	}
	return strings.Join(texts, "\n")
}

func (r *aReader) message(id string) (Message, error) {
	m := Message{Role: "assistant", Text: r.text()}
	switch r.stop {
	case "end_turn", "stop_sequence", "tool_use":
	case "max_tokens":
		return m, errCut
	case "model_context_window_exceeded":
		return m, errFull
	case "refusal":
		msg := "Claude declined to answer this"
		if r.why != "" {
			msg += ": " + r.why
		}
		return m, &apiError{msg}
	case "":
		return m, errBroke
	default:
		return m, &apiError{"Claude stopped early (" + r.stop + "). Ask again"}
	}
	quote := func(s string) json.RawMessage { b, _ := json.Marshal(s); return b }
	var raw []map[string]json.RawMessage
	for _, p := range r.blocks {
		switch p.kind {
		case "text":
			if p.text.Len() == 0 {
				continue // (the API doesn't take empty ones back)
			}
			p.fields["text"] = quote(p.text.String())
		case "thinking": // often without text; the signature is what counts
			p.fields["thinking"] = quote(p.thinking.String())
			p.fields["signature"] = quote(p.signature.String())
		case "tool_use":
			if r.stop != "tool_use" {
				return m, errCut // a call that isn't meant to run
			}
			c := ToolCall{ID: p.field("id"), Name: p.field("name"), Args: json.RawMessage("{}")}
			if in := p.input.String(); in != "" {
				var o map[string]any
				if json.Unmarshal([]byte(in), &o) == nil && o != nil {
					c.Args = json.RawMessage(in)
				} else {
					c.Bad = in
				}
			}
			p.fields["input"] = c.Args
			m.Calls = append(m.Calls, c)
		}
		raw = append(raw, p.fields)
	}
	if m.Text == "" && len(m.Calls) == 0 {
		return m, errEmpty
	}
	m.Raw, _ = json.Marshal(raw)
	m.RawFrom = id
	return m, nil
}
