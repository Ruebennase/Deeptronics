package ai

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
)

// OpenAI talks to OpenAI's models through the Responses API
// (POST /v1/responses). Current reasoning models only accept function
// tools there, not in the older Chat Completions API.
type OpenAI struct {
	Key     Secret
	BaseURL string // default https://api.openai.com
	Model   string // default model; "" means DefaultModel()
}

func (o *OpenAI) ID() string    { return "openai" }
func (o *OpenAI) Title() string { return "OpenAI" }
func (o *OpenAI) DefaultModel() string {
	if o.Model != "" {
		return o.Model
	}
	return "gpt-6.2-sol"
}

func (o *OpenAI) url(path string) string {
	b := o.BaseURL
	if b == "" {
		b = "https://api.openai.com"
	}
	return strings.TrimRight(b, "/") + path
}

func (o *OpenAI) headers() map[string]string {
	return map[string]string{"Authorization": "Bearer " + string(o.Key)}
}

// Models lists the key's chat models. The list also holds embedding,
// image and audio models, which can't chat; those are left out.
func (o *OpenAI) Models(ctx context.Context) ([]string, error) {
	type model struct {
		ID      string `json:"id"`
		Created int64  `json:"created"`
	}
	var r struct {
		Data []model `json:"data"`
	}
	if err := postJSON(ctx, "GET", o.url("/v1/models"), o.headers(), nil, &r); err != nil {
		return nil, err
	}
	slices.SortFunc(r.Data, func(a, b model) int { return int(b.Created - a.Created) }) // newest first
	var ids []string
	for _, m := range r.Data {
		id := m.ID
		chat := strings.HasPrefix(id, "gpt-") || strings.HasPrefix(id, "o")
		for _, not := range []string{"embedding", "image", "audio", "realtime", "tts", "transcribe", "search", "moderation", "dall-e", "whisper"} {
			if strings.Contains(id, not) {
				chat = false
			}
		}
		if chat {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// An item of a response's output (only the fields we read).
type oItem struct {
	Type    string `json:"type"` // "message", "function_call", "reasoning", ...
	Content []struct {
		Type string `json:"type"` // "output_text", "refusal"
		Text string `json:"text"`
	} `json:"content"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"` // JSON text
}

func (o *OpenAI) Chat(ctx context.Context, model, system string, msgs []Message, tools []Tool, progress func(Progress)) (Message, error) {
	if model == "" {
		model = o.DefaultModel()
	}
	_, cant := cantShorten.Load(model)
	m, err := o.chat(ctx, model, system, msgs, tools, progress, !cant)
	if err != nil && !cant && noShortening(model, err) {
		return o.chat(ctx, model, system, msgs, tools, progress, false)
	}
	return m, err
}

// afterSummary leaves out what the last summary among the items replaces.
func afterSummary(input []any) []any {
	calls := map[string]bool{} // answers seen that still lack their call
	for i := len(input) - 1; i >= 0; i-- {
		var it struct {
			Type string `json:"type"`
			ID   string `json:"call_id"`
		}
		b, _ := json.Marshal(input[i])
		json.Unmarshal(b, &it)
		switch it.Type {
		case "function_call_output":
			calls[it.ID] = true
		case "function_call":
			delete(calls, it.ID)
		case "compaction":
			if len(calls) == 0 {
				return input[i:]
			}
		}
	}
	return input
}

func (o *OpenAI) chat(ctx context.Context, model, system string, msgs []Message, tools []Tool, progress func(Progress), short bool) (Message, error) {
	// The conversation is a flat list of items: messages, the model's
	// function calls (with the reasoning that led to them) and our
	// function results.
	var input []any
	for _, m := range msgs {
		switch m.Role {
		case "user":
			input = append(input, map[string]any{"role": "user", "content": m.Text})
		case "tool":
			input = append(input, map[string]any{"type": "function_call_output", "call_id": m.CallID, "output": m.Text})
		case "assistant":
			var raw []json.RawMessage
			if m.RawFrom == o.ID() && json.Unmarshal(m.Raw, &raw) == nil && len(raw) > 0 {
				// The model's own items, verbatim: reasoning items must
				// come back together with the calls they produced.
				for _, it := range raw {
					if !short && blockType(it) == "compaction" {
						continue // this model doesn't know summaries
					}
					input = append(input, it)
				}
				continue
			}
			// Written by another provider or by us ("(failed …)").
			if m.Text != "" {
				input = append(input, map[string]any{"role": "assistant", "content": m.Text})
			}
			for _, c := range m.Calls {
				args := string(c.Args)
				if args == "" {
					args = "{}"
				}
				input = append(input, map[string]any{"type": "function_call", "call_id": c.ID, "name": c.Name, "arguments": args})
			}
		}
	}
	var ts []map[string]any
	for _, t := range tools {
		ts = append(ts, map[string]any{"type": "function", "name": t.Name, "description": t.Description, "parameters": t.Schema})
	}
	// No temperature or token limit: reasoning models reject settings
	// they don't support, and the defaults are fine.
	body := map[string]any{"model": model, "instructions": system, "input": input, "tools": ts}
	if short {
		body["input"] = afterSummary(input)
		body["context_management"] = []any{map[string]any{"type": "compaction", "compact_threshold": shortenAt}}
	}
	if progress != nil {
		progress(Progress{Doing: "thinking"}) // it comes in one piece: no more to tell
	}
	var r struct {
		Status     string `json:"status"`
		Incomplete *struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
		Output []json.RawMessage `json:"output"`
		Usage  struct {
			In      int `json:"input_tokens"`
			Details struct {
				Cached int `json:"cached_tokens"`
			} `json:"input_tokens_details"`
			Out int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := exchange(ctx, chatClient, "POST", o.url("/v1/responses"), o.headers(), body, &r); err != nil {
		return Message{}, err
	}
	used := Usage{In: r.Usage.In, Cached: r.Usage.Details.Cached, Out: r.Usage.Out, Size: r.Usage.In + r.Usage.Out}
	if len(r.Output) == 0 && r.Status != "incomplete" {
		return Message{Usage: used}, errEmpty
	}
	reply := Message{Role: "assistant", RawFrom: o.ID()}
	reply.Raw, _ = json.Marshal(r.Output)
	var texts []string
	for _, raw := range r.Output {
		var it oItem
		if err := json.Unmarshal(raw, &it); err != nil {
			return Message{}, err
		}
		switch it.Type {
		case "compaction":
			used.Short = true
		case "message":
			for _, c := range it.Content {
				if c.Text != "" {
					texts = append(texts, c.Text)
				}
			}
		case "function_call":
			reply.Calls = append(reply.Calls, ToolCall{ID: it.CallID, Name: it.Name, Args: json.RawMessage(it.Arguments)})
		}
	}
	reply.Text = strings.Join(texts, "\n")
	if r.Status == "incomplete" { // its calls may be half finished
		err := errCut
		if r.Incomplete != nil && r.Incomplete.Reason == "content_filter" {
			err = &apiError{"the model declined to answer this"}
		}
		return Message{Role: "assistant", Text: reply.Text, Usage: used}, err
	}
	reply.Usage = used
	return reply, nil
}
