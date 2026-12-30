package web_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"testing"
	"time"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/reports"
	"github.com/mrjvadi/products/promo/internal/web"
	"github.com/mrjvadi/products/promo/internal/worldtest"
)

const owner = int64(1)

// One admin per permission, so a refusal can only be that permission's.
const (
	uAds, uBots, uStats, uAdmins, uSettings, uNone = int64(2), int64(3), int64(4), int64(5), int64(6), int64(7)
)

type rig struct {
	t    *testing.T
	w    *worldtest.World
	h    *web.Handler
	priv ed25519.PrivateKey
	now  time.Time
	hits int
}

func setup(t *testing.T) *rig {
	t.Helper()
	w := worldtest.New(t)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	r := &rig{t: t, w: w, priv: priv, now: time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)}
	var err error
	r.h, err = web.New(web.Options{Words: newWords(t, w.Store), Store: w.Store, Members: w.Peers, Fleet: w.Fleet, Links: w.Links, Self: w.Self,
		Features: w.Switches, Reports: reports.New(w.Store.Pool(),
			func(context.Context) (map[string]string, error) { return nil, nil }, nil, worldtest.Quiet()),
		Key: pub, Instance: "promo", BotUsername: "promo_bot", BusUp: func() bool { return true },
		OnChange: func() { r.hits++ }, Now: func() time.Time { return r.now }, Log: worldtest.Quiet()})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_ = w.Store.EnsureOwner(ctx, owner)
	for id, p := range map[int64]admin.Perms{uAds: {Ads: true}, uBots: {Bots: true}, uStats: {Stats: true},
		uAdmins: {Admins: true}, uSettings: {Settings: true}, uNone: {}} {
		if _, err := w.Store.ChangeAdmin(ctx, owner, id, &p); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// raw is a signed GET whose answer is not JSON.
func (r *rig) raw(user int64, path string) *httptest.ResponseRecorder {
	r.t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	tok, err := panelv1.Sign(r.priv, panelv1.Identity{Instance: "promo", TelegramID: user, IssuedAt: r.now, ExpiresAt: r.now.Add(time.Minute)})
	if err != nil {
		r.t.Fatal(err)
	}
	req.Header.Set(panelv1.HeaderIdentity, tok)
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	return rec
}

func (r *rig) do(user int64, method, path string, body any) (int, map[string]any) {
	r.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	if user != 0 {
		tok, err := panelv1.Sign(r.priv, panelv1.Identity{Instance: "promo", TelegramID: user, IssuedAt: r.now, ExpiresAt: r.now.Add(time.Minute)})
		if err != nil {
			r.t.Fatal(err)
		}
		req.Header.Set(panelv1.HeaderIdentity, tok)
	}
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (r *rig) ok(user int64, method, path string, body any) map[string]any {
	r.t.Helper()
	code, out := r.do(user, method, path, body)
	if code/100 != 2 {
		r.t.Fatalf("%s %s: %d %v", method, path, code, out)
	}
	return out
}

func (r *rig) refused(user int64, method, path string, body any, want int, wantErr string) {
	r.t.Helper()
	code, out := r.do(user, method, path, body)
	if e, _ := out["error"].(string); code != want || (wantErr != "" && e != wantErr) {
		r.t.Fatalf("%s %s: got %d %v, want %d %s", method, path, code, out, want, wantErr)
	}
}

func adBody(mod func(map[string]any)) map[string]any {
	m := map[string]any{"chat_id": -100, "title": "News", "url": "https://t.me/news", "style": "default",
		"target": map[string]any{"kind": "all"}, "windows": []linkv1.Window{}, "priority": 0}
	if mod != nil {
		mod(m)
	}
	return m
}

func (r *rig) newAd(mod func(map[string]any)) (id int, version float64) {
	r.t.Helper()
	out := r.ok(uAds, "POST", "/api/ads", adBody(mod))
	ad := out["ad"].(map[string]any)
	return int(ad["id"].(float64)), ad["version"].(float64)
}

func path(format string, a ...any) string { return fmt.Sprintf(format, a...) }
