package ai

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestKeys(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer sk-good", "Bearer sk-env":
			io.WriteString(w, `{"data":[{"id":"gpt-x"}]}`)
		case "Bearer sk-narrow":
			w.WriteHeader(403)
			io.WriteString(w, `{"error":{"message":"sk-narrow may not list models"}}`)
		default:
			w.WriteHeader(401)
			io.WriteString(w, `{"error":{"message":"Incorrect API key"}}`)
		}
	}))
	defer api.Close()
	env := func(n string) string {
		return map[string]string{"OPENAI_API_KEY": "sk-env", "DEEPTRONICS_OPENAI_BASE_URL": api.URL}[n]
	}
	k, ctx := NewKeys(env), context.Background()
	want := func(key string) {
		t.Helper()
		if a := k.Getenv("OPENAI_API_KEY"); a != key {
			t.Fatalf("key %q, want %q", a, key)
		}
		if a := NewKeys(env).Getenv("OPENAI_API_KEY"); a != "sk-env" {
			t.Fatalf("a new start knows %q", a)
		}
	}
	want("sk-env")
	for _, bad := range []string{"sk-wrong", "sk-ant-x", "sk good"} {
		if _, err := k.Set(ctx, "openai", bad); err == nil || strings.Contains(err.Error(), bad) {
			t.Errorf("%q: error %v", bad, err)
		}
	}
	want("sk-env")
	if note, err := k.Set(ctx, "openai", " sk-good\n"); err != nil || note != "" {
		t.Fatal(note, err)
	}
	want("sk-good")
	if s := fmt.Sprint(k.Info()); strings.Contains(s, "sk-") {
		t.Errorf("the page is told a key: %s", s)
	}
	if note, err := k.Set(ctx, "openai", "sk-narrow"); err != nil || note == "" || strings.Contains(note, "sk-narrow") {
		t.Errorf("a key that can't list models: %q %v", note, err)
	}
	want("sk-narrow")
	if _, err := k.Set(ctx, "openai", ""); err != nil {
		t.Fatal(err)
	}
	want("sk-env")
}
