package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Keys are the API keys: those entered in the tutor's panel, which live only
// in this program's memory and are gone when it ends, and those in the
// environment. An entered key goes first. A key is never written to a file
// or a log, sent to the page or shown to the tutor.
type Keys struct {
	getenv func(string) string

	mu    sync.Mutex
	typed map[string]string // by the variable's name
}

// KeyKinds are the providers a key can be entered for.
var KeyKinds = []struct{ ID, Title, Env string }{
	{"openai", "OpenAI", "OPENAI_API_KEY"},
	{"anthropic", "Claude (Anthropic)", "ANTHROPIC_API_KEY"},
}

// NewKeys starts with the keys of the environment.
func NewKeys(getenv func(string) string) *Keys {
	return &Keys{getenv: getenv, typed: map[string]string{}}
}

// Format: printed, the keys say nothing.
func (*Keys) Format(f fmt.State, _ rune) { io.WriteString(f, "Keys{…}") }

// Getenv is os.Getenv with the entered keys in front.
func (k *Keys) Getenv(name string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	if v := k.typed[name]; v != "" {
		return v
	}
	return k.getenv(name)
}

// Info says for the page which keys there are and where from, not what
// they are.
func (k *Keys) Info() map[string]any {
	k.mu.Lock()
	defer k.mu.Unlock()
	var list []map[string]any
	for _, kind := range KeyKinds {
		from := ""
		if k.typed[kind.Env] != "" {
			from = "typed"
		} else if k.getenv(kind.Env) != "" {
			from = "env"
		}
		list = append(list, map[string]any{"id": kind.ID, "title": kind.Title, "env": kind.Env, "from": from})
	}
	return map[string]any{"list": list}
}

// Set checks a key with its provider (listing the models costs nothing) and
// remembers it; "" forgets it. A key that couldn't be checked isn't taken.
func (k *Keys) Set(ctx context.Context, id, key string) error {
	env := ""
	for _, kind := range KeyKinds {
		if kind.ID == id {
			env = kind.Env
		}
	}
	if env == "" {
		return fmt.Errorf("no provider %q", id)
	}
	key = strings.TrimSpace(key)
	if key != "" {
		if err := k.check(ctx, id, env, key); err != nil {
			return err
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if key == "" {
		delete(k.typed, env)
	} else {
		k.typed[env] = key
	}
	return nil
}

func (k *Keys) check(ctx context.Context, id, env, key string) error {
	if strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return errors.New("not taken: this isn't a key (it has blanks or special characters in it)")
	}
	if claude := strings.HasPrefix(key, "sk-ant-"); claude && id == "openai" {
		return errors.New("not taken: this is a key for Claude, not for OpenAI")
	}
	for _, p := range ProvidersFromEnv(func(name string) string {
		switch {
		case name == env:
			return key
		case strings.HasSuffix(name, "_API_KEY"):
			return ""
		}
		return k.getenv(name)
	}) {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		_, err := p.Models(ctx)
		cancel()
		var refused *refusal
		switch {
		case err == nil:
		case errors.As(err, &refused) && refused.status == http.StatusUnauthorized:
			return fmt.Errorf("not taken: %s doesn't accept this key", p.Title())
		case errors.As(err, &refused) && refused.status == http.StatusForbidden:
			return fmt.Errorf("not taken: this key isn't allowed to list the models of %s, so it can't be checked: give it that permission, or use another", p.Title())
		default:
			return fmt.Errorf("not taken, because it couldn't be checked: %s", hideKeys(err.Error(), Secret(key)))
		}
	}
	return nil
}

// Secret is a key that can't be printed by accident: whatever writes it
// (a log, an error, JSON) gets dots.
type Secret string

func (Secret) String() string               { return "…" }
func (Secret) GoString() string             { return "…" }
func (Secret) Format(f fmt.State, _ rune)   { io.WriteString(f, "…") }
func (Secret) MarshalText() ([]byte, error) { return []byte("…"), nil }

// quotedKey: what a company quotes of a key in its error messages, partly
// starred out.
var quotedKey = regexp.MustCompile(`\bsk-[^\s"'<>,;:()]+`)

// hideKeys takes keys out of a message.
func hideKeys(msg string, keys ...Secret) string {
	for _, k := range keys {
		if k != "" {
			msg = strings.ReplaceAll(msg, string(k), "…")
		}
	}
	return quotedKey.ReplaceAllString(msg, "…")
}
