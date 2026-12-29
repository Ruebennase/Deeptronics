// Package ai is the copilot: a chat with a language model (Claude or
// OpenAI) that can read and edit the patch through tools, and propose
// scripts that only run after you approve them.
//
// The providers are called over plain HTTP with encoding/json (no SDKs),
// so both stay small and look alike.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Message is one turn of the conversation, in a provider-neutral shape.
type Message struct {
	Role   string     // "user", "assistant" or "tool"
	Text   string     // user/assistant text, or a tool's result
	Calls  []ToolCall // tools the assistant wants to run
	CallID string     // for Role "tool": which call this answers
	// Raw is the provider's own record of an assistant turn (OpenAI: the
	// response's output items, reasoning included), sent back verbatim
	// on the next request. RawFrom names the provider that wrote it;
	// other providers use Text and Calls instead.
	Raw     json.RawMessage
	RawFrom string
}

// ToolCall is the model asking to run a tool.
type ToolCall struct {
	ID   string
	Name string
	Args json.RawMessage // a JSON object
}

// Tool describes a tool to the model: Schema is a JSON Schema object for
// its arguments.
type Tool struct {
	Name        string
	Description string
	Schema      map[string]any
}

// Provider is a language model API.
type Provider interface {
	// ID is "anthropic" or "openai"; Title is for people.
	ID() string
	Title() string
	DefaultModel() string
	// Models lists the models the key can use (newest first if the API
	// says so).
	Models(ctx context.Context) ([]string, error)
	// Chat sends the conversation and returns the assistant's next turn.
	Chat(ctx context.Context, model, system string, msgs []Message, tools []Tool) (Message, error)
}

var httpClient = &http.Client{Timeout: 3 * time.Minute} // thinking models can take a while

// refusal is an answer of the API that says no.
type refusal struct {
	status int
	msg    string
}

func (e *refusal) Error() string { return e.msg }

// postJSON sends body as JSON and decodes the reply into out. APIs
// report errors as {"error": {"message": ...}}; that message is returned.
func postJSON(ctx context.Context, method, url string, headers map[string]string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		hide := func(s string) string {
			return hideKeys(s, Secret(headers["x-api-key"]), Secret(strings.TrimPrefix(headers["Authorization"], "Bearer ")))
		}
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil && e.Error.Message != "" {
			return &refusal{resp.StatusCode, fmt.Sprintf("%s (HTTP %d)", hide(e.Error.Message), resp.StatusCode)}
		}
		return &refusal{resp.StatusCode, fmt.Sprintf("HTTP %d: %.300s", resp.StatusCode, hide(string(data)))}
	}
	return json.Unmarshal(data, out)
}
