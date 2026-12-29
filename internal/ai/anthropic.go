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

// Content blocks of the Messages API.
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
	Role    string   `json:"role"`
	Content []aBlock `json:"content"`
}

func (a *Anthropic) Chat(ctx context.Context, model, system string, msgs []Message, tools []Tool) (Message, error) {
	// Claude wants tool results inside a user turn, and consecutive
	// results for one assistant turn in the same user message.
	var out []aMessage
	add := func(role string, b aBlock) {
		if n := len(out); n > 0 && out[n-1].Role == role {
			out[n-1].Content = append(out[n-1].Content, b)
			return
		}
		out = append(out, aMessage{Role: role, Content: []aBlock{b}})
	}
	for _, m := range msgs {
		switch m.Role {
		case "user":
			add("user", aBlock{Type: "text", Text: m.Text})
		case "tool":
			add("user", aBlock{Type: "tool_result", ToolUseID: m.CallID, Content: m.Text})
		case "assistant":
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
		ts = append(ts, map[string]any{"name": t.Name, "description": t.Description, "input_schema": t.Schema})
	}
	if model == "" {
		model = a.DefaultModel()
	}
	body := map[string]any{"model": model, "max_tokens": 8192, "system": system, "messages": out, "tools": ts}
	var r struct {
		Content []aBlock `json:"content"`
	}
	if err := postJSON(ctx, "POST", a.url("/v1/messages"), a.headers(), body, &r); err != nil {
		return Message{}, err
	}
	reply := Message{Role: "assistant"}
	var texts []string
	for _, b := range r.Content {
		switch b.Type {
		case "text":
			texts = append(texts, b.Text)
		case "tool_use":
			reply.Calls = append(reply.Calls, ToolCall{ID: b.ID, Name: b.Name, Args: b.Input})
		}
	}
	reply.Text = strings.Join(texts, "\n")
	return reply, nil
}
