package marzban_test

import (
	"errors"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/marzban"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
)

func TestMarzbanSetInbounds(t *testing.T) {
	srv := paneltest.NewFamily(false, "a", "b")
	rec := &paneltest.Recorder{Inner: srv.Handler()}
	ts := httptest.NewServer(rec)
	defer ts.Close()
	p, err := marzban.New(panel.Config{Kind: panel.KindMarzban, BaseURL: ts.URL, Username: "a", Password: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "bob_02", Inbounds: []string{"vless/one"}}); err != nil {
		t.Fatal(err)
	}
	srv.Account("bob_02")["proxies"].(map[string]any)["vless"] = map[string]any{"id": "kept-id"}
	rec.Take()

	for _, step := range []struct {
		refs []string
		sent string
	}{
		{[]string{"vless/one", "vless/two", "trojan/t"}, `PUT /api/user/bob_02 {"inbounds":{"trojan":["t"],"vless":["one","two"]},"proxies":{"trojan":{},"vless":{"id":"kept-id"}}}`},
		{[]string{"vless/two"}, `PUT /api/user/bob_02 {"inbounds":{"vless":["two"]},"proxies":{"vless":{"id":"kept-id"}}}`},
	} {
		if err := p.SetInbounds(t.Context(), "bob_02", step.refs); err != nil {
			t.Fatal(err)
		}
		if got := rec.Take(); !slices.Equal(got, []string{step.sent}) {
			t.Fatalf("sent %q, want %q", got, step.sent)
		}
	}
	if err := p.SetInbounds(t.Context(), "nobody", []string{"vless/one"}); !errors.Is(err, panel.ErrNotFound) {
		t.Fatalf("missing account: %v", err)
	}
	if got := rec.Take(); len(got) != 0 {
		t.Fatalf("a missing account was written: %q", got)
	}
}
