// Package ai is the copilot: a chat with a language model (Claude or
// OpenAI) that can read and edit the patch through tools, and propose
// scripts that only run after you approve them.
//
// The providers are called over plain HTTP with encoding/json (no SDKs),
// so both stay small and look alike.
package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Message is one turn of the conversation, in a provider-neutral shape.
type Message struct {
	Role   string     // "user", "assistant" or "tool"
	Text   string     // user/assistant text, or a tool's result
	Calls  []ToolCall // tools the assistant wants to run
	CallID string     // for Role "tool": which call this answers
	// Raw is the provider's own record of an assistant turn (OpenAI: the
	// response's output items; Claude: its content blocks; with the
	// reasoning, which it needs to go on after a tool), sent back verbatim
	// on the next request. RawFrom names the provider that wrote it;
	// other providers use Text and Calls instead.
	Raw     json.RawMessage
	RawFrom string
	Usage   Usage // for a reply: what it took
}

// Usage counts the tokens of an answer, the unit the companies bill by.
type Usage struct {
	In     int  // read: the whole conversation, again with every step
	Cached int  // of these, still known from the step before (much cheaper)
	Out    int  // written, thinking included
	Size   int  // how long the conversation is now
	Short  bool // its older part was replaced by a summary
}

func (u *Usage) add(v Usage) {
	u.In, u.Cached, u.Out = u.In+v.In, u.Cached+v.Cached, u.Out+v.Out
	u.Size, u.Short = v.Size, u.Short || v.Short
}

// A conversation is sent again with every step, so a long one gets dear.
// Beyond this many tokens the company's own service replaces the older part by
// a summary (the least Claude allows is 50,000).
const shortenAt = 50000

// The models that turned out not to know how to do that.
var cantShorten sync.Map

// noShortening reports whether err says so, and remembers it.
func noShortening(model string, err error) bool {
	var no *refusal
	if !errors.As(err, &no) || no.status != 400 {
		return false
	}
	msg := strings.ToLower(no.msg)
	if !strings.Contains(msg, "context_management") && !strings.Contains(msg, "compact") {
		return false
	}
	_, known := cantShorten.LoadOrStore(model, true)
	return !known
}

// ToolCall is the model asking to run a tool.
type ToolCall struct {
	ID   string
	Name string
	Args json.RawMessage // a JSON object
	Bad  string          // set if the arguments arrived as broken JSON: what came
}

// Progress is a sign of life while an answer is being made.
type Progress struct {
	Doing string // "thinking", "writing", "preparing" or "summing up"
	Tool  string // for "preparing": the tool it writes a call for
	Chars int    // how much of the text or call there is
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
	// progress (may be nil) hears what the model is doing, if the API says
	// so. An answer that was cut off or refused is an error; the message
	// then has the text there was, and never a call.
	Chat(ctx context.Context, model, system string, msgs []Message, tools []Tool, progress func(Progress)) (Message, error)
}

var (
	httpClient = &http.Client{Timeout: 3 * time.Minute}
	// An answer that comes in one piece: thinking models can take a while.
	chatClient = &http.Client{Timeout: 15 * time.Minute}
	// A streamed answer may take as long as it likes, but not be silent
	// for longer than this.
	streamClient = &http.Client{}
	maxSilence   = 5 * time.Minute // (a summary comes in one piece)
)

// What can go wrong with an answer although the API said OK.
var (
	errEmpty = &apiError{"the model ended without an answer. Ask it to go on"}
	errCut   = &apiError{"the answer was too long and was cut off; its last step was not carried out. Ask it to go on in smaller steps"}
	errFull  = &apiError{"the conversation has become too long for this model. Start a new one"}
	errBroke = &apiError{"the connection broke off in the middle of the answer; its last step was not carried out. Ask again"}
)

type apiError struct{ msg string }

func (e *apiError) Error() string { return e.msg }

// refusal is an answer of the API that says no.
type refusal struct {
	status int
	msg    string
}

func (e *refusal) Error() string { return e.msg }

// postJSON sends body as JSON and decodes the reply into out. APIs
// report errors as {"error": {"message": ...}}; that message is returned.
func postJSON(ctx context.Context, method, url string, headers map[string]string, body, out any) error {
	return exchange(ctx, httpClient, method, url, headers, body, out)
}

func exchange(ctx context.Context, client *http.Client, method, url string, headers map[string]string, body, out any) error {
	resp, err := request(ctx, client, method, url, headers, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

// postStream sends body and hands over the data of each server-sent event
// as it arrives, until each says it was the last or the stream ends.
func postStream(ctx context.Context, url string, headers map[string]string, body any, each func(data []byte) (last bool, err error)) error {
	inner, cancel := context.WithCancel(ctx)
	defer cancel()
	var silent atomic.Bool
	timer := time.AfterFunc(maxSilence, func() { silent.Store(true); cancel() })
	defer timer.Stop()
	fail := func(err error) error {
		switch {
		case ctx.Err() != nil:
			return ctx.Err() // stopped by the user
		case silent.Load():
			return &apiError{fmt.Sprintf("nothing came from the AI for %v. Ask again", maxSilence)}
		}
		return err
	}
	resp, err := request(inner, streamClient, "POST", url, headers, body)
	if err != nil {
		return fail(err)
	}
	defer resp.Body.Close()
	rd := bufio.NewReader(resp.Body)
	for {
		line, err := rd.ReadBytes('\n')
		timer.Reset(maxSilence)
		if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			if last, err := each(bytes.TrimSpace(data)); last || err != nil {
				return err
			}
		}
		if err != nil {
			return fail(errBroke)
		}
	}
}

// request sends body as JSON. An answer other than 2xx becomes an error.
func request(ctx context.Context, client *http.Client, method, url string, headers map[string]string, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return nil, err
		}
		hide := func(s string) string {
			return hideKeys(s, Secret(headers["x-api-key"]), Secret(strings.TrimPrefix(headers["Authorization"], "Bearer ")))
		}
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil && e.Error.Message != "" {
			return nil, &refusal{resp.StatusCode, fmt.Sprintf("%s (HTTP %d)", hide(e.Error.Message), resp.StatusCode)}
		}
		return nil, &refusal{resp.StatusCode, fmt.Sprintf("HTTP %d: %.300s", resp.StatusCode, hide(string(data)))}
	}
	return resp, nil
}
