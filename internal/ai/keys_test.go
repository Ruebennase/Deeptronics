package ai

import (
	"context"
	"encoding/json"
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
		case "Bearer sk-broken":
			w.WriteHeader(500)
			io.WriteString(w, `out of order, sk-broken`)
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
		if err := k.Set(ctx, "openai", bad); err == nil || strings.Contains(err.Error(), bad) {
			t.Errorf("%q: error %v", bad, err)
		}
	}
	want("sk-env")
	if err := k.Set(ctx, "openai", " sk-good\n"); err != nil {
		t.Fatal(err)
	}
	want("sk-good")
	if s := fmt.Sprint(k.Info()); strings.Contains(s, "sk-") {
		t.Errorf("the page is told a key: %s", s)
	}
	// What can't be checked isn't taken, and the key before stays.
	for _, unchecked := range []string{"sk-narrow", "sk-broken"} {
		if err := k.Set(ctx, "openai", unchecked); err == nil || strings.Contains(err.Error(), "sk-") {
			t.Errorf("%s: error %v", unchecked, err)
		}
	}
	want("sk-good")
	if err := k.Set(ctx, "openai", ""); err != nil {
		t.Fatal(err)
	}
	want("sk-env")
}

func TestKeysAreNotPrinted(t *testing.T) {
	const key = "sk-proj-abcdef123456"
	o := &OpenAI{Key: key}
	j, _ := json.Marshal(o)
	k := NewKeys(func(string) string { return "" })
	k.typed["OPENAI_API_KEY"] = key
	sp := &Speech{Key: key}
	for _, s := range []string{fmt.Sprint(o), fmt.Sprintf("%+v %#v", *o, *o), fmt.Sprintf("%s %q %x", o.Key, o.Key, o.Key), string(j),
		fmt.Sprintf("%v %+v %#v", k, k, k), fmt.Sprintf("%+v %#v", sp, sp),
		hideKeys("Incorrect API key provided: sk-proj-********3456. Look here.", key), hideKeys("odd: other-key!", "other-key")} {
		if strings.Contains(s, "sk-") || strings.Contains(s, "3456") || strings.Contains(s, "other-key") {
			t.Errorf("a key shows: %s", s)
		}
	}
	if o.headers()["Authorization"] != "Bearer "+key {
		t.Error("the company doesn't get the key")
	}
}
