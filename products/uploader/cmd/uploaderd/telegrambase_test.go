package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

func TestParseAPIBase(t *testing.T) {
	ok := map[string]string{
		"":                           "",
		"   ":                        "",
		"http://localhost:8081":      "http://localhost:8081",
		"https://bot-api.internal":   "https://bot-api.internal",
		"http://botapi:8081/":        "http://botapi:8081",
		"https://example.com/prefix": "https://example.com/prefix",
	}
	for in, want := range ok {
		got, err := parseAPIBase(in)
		if err != nil || got != want {
			t.Errorf("parseAPIBase(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := []string{
		"ftp://host", "localhost:8081", "/relative/path", "//host", "http://",
		"http://host?x=1", "http://host/?", "http://host#frag", "http://u:p@host", "://x",
	}
	for _, in := range bad {
		if got, err := parseAPIBase(in); err == nil {
			t.Errorf("parseAPIBase(%q) = %q, nil; want an error", in, got)
		}
	}
}

func TestGetMeGoesToConfiguredBase(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{"ok":true,"result":{"id":7,"is_bot":true,"username":"fake_bot"}}`))
	}))
	defer srv.Close()

	base, err := parseAPIBase(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	c, err := tg.New("123:abc", tg.WithBase(base))
	if err != nil {
		t.Fatal(err)
	}
	me, err := c.GetMe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if me.Username != "fake_bot" || !strings.HasSuffix(path, "/bot123:abc/getMe") {
		t.Errorf("got user %q path %q", me.Username, path)
	}
}
