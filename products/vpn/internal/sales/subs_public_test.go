package sales_test

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/subpage"
)

// public serves the subscription page of st as the bot does.
func (r *subRig) public(st *store.Store) *subpage.Handler {
	r.t.Helper()
	h, err := subpage.New(subpage.Options{Store: st, BaseURL: "https://shop.example.com", Now: r.clock,
		Configs: r.d.Configs, Sub: r.d.SubFeed})
	if err != nil {
		r.t.Fatal(err)
	}
	return h
}

func get(h http.Handler, path string) (int, string) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	// A browser gets the page; a feed address answers the same to anyone.
	req.Header.Set("User-Agent", "Mozilla/5.0")
	h.ServeHTTP(rec, req)
	body := rec.Body.String()
	if plain, err := base64.StdEncoding.DecodeString(body); err == nil {
		body = string(plain)
	}
	return rec.Code, body
}

// ordered reports whether every part is in body, in this order.
func ordered(body string, parts ...string) bool {
	for _, p := range parts {
		i := strings.Index(body, p)
		if i < 0 {
			return false
		}
		body = body[i+len(p):]
	}
	return true
}

func TestThePublicPageAndFeedOfASubOverTwoPanels(t *testing.T) {
	r := newSubRig(t, 2)
	ctx := context.Background()
	id := r.sub(0, []int{r.prod.ID}, r.line(1), r.line(0))
	v := r.sold("a")
	token, err := r.st.SubToken(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	h := r.public(r.st)
	code, body := get(h, "/s/"+token+"/feed")
	if code != http.StatusOK || !ordered(body, "p1.example.com", "p0.example.com") {
		t.Fatalf("feed %d %q", code, body)
	}
	if code, page := get(h, "/s/"+token); code != http.StatusOK || !strings.Contains(page, token) {
		t.Fatalf("page %d", code)
	}

	r.sub(id, []int{r.prod.ID}, r.line(0), r.line(1))
	r.sync()
	if after, _ := r.st.SubToken(ctx, v.ID); after != token {
		t.Fatal("the token changed with the sub")
	}
	if code, body = get(h, "/s/"+token+"/feed"); code != http.StatusOK || !ordered(body, "p0.example.com", "p1.example.com") {
		t.Fatalf("after an edit %d %q", code, body)
	}

	r.panels[r.pids[1]].Fail(panel.ErrUnavailable)
	if code, body = get(h, "/s/"+token+"/feed"); code != http.StatusOK || !ordered(body, "p0.example.com", "p1.example.com") {
		t.Fatalf("one panel down %d %q", code, body)
	}
	if code, _ = get(h, "/s/"+token); code != http.StatusOK {
		t.Fatalf("page with one panel down %d", code)
	}

	box, err := secretbox.New(strings.Repeat("cd", 32))
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.Open(ctx, r.dsn, "inst_OTHER", box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(other.Close)
	foreign := r.public(other)
	for _, path := range []string{"/s/" + token, "/s/" + token + "/feed"} {
		if code, body := get(foreign, path); code != http.StatusNotFound || strings.Contains(body, "example.com") {
			t.Fatalf("another tenant reads %s: %d %q", path, code, body)
		}
	}
}
