package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/app"
	"github.com/mrjvadi/products/channel-post/internal/bus"
	"github.com/mrjvadi/products/channel-post/internal/domain"
	"github.com/mrjvadi/products/channel-post/internal/pay"
	"github.com/mrjvadi/products/channel-post/internal/store"
	"github.com/mrjvadi/products/channel-post/internal/telegram"
	"github.com/mrjvadi/products/channel-post/internal/web"
)

func setup(t *testing.T) (*httptest.Server, *web.Server) {
	t.Helper()
	st, _ := store.NewMemory("")
	svc := app.New(st, bus.NewMock(), pay.StaticGateway{Info: pay.PlanInfo{Plan: domain.PlanPro}},
		telegram.NewFake(), app.StaticAds{}, "salt")
	if err := svc.EnsureOwner("inst", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ConnectChannel(context.Background(), "inst", 1, -1001, "کانال", "ch", domain.KindChannel, true, true); err != nil {
		t.Fatal(err)
	}
	srv := web.New(svc, "inst", 1, "panel-secret")
	return httptest.NewServer(srv.Handler()), srv
}

func login(t *testing.T, base string) string {
	t.Helper()
	resp, err := http.Post(base+"/api/login", "application/json",
		bytes.NewBufferString(`{"token":"panel-secret"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Session string `json:"session"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if out.Session == "" {
		t.Fatal("no session")
	}
	return out.Session
}

func TestPanelAuthAndFlow(t *testing.T) {
	ts, _ := setup(t)
	defer ts.Close()
	// Unauthenticated API access refused.
	resp, _ := http.Get(ts.URL + "/api/dashboard")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth status=%d", resp.StatusCode)
	}
	resp.Body.Close()
	// Wrong token refused.
	resp, _ = http.Post(ts.URL+"/api/login", "application/json", bytes.NewBufferString(`{"token":"wrong"}`))
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token status=%d", resp.StatusCode)
	}
	resp.Body.Close()

	session := login(t, ts.URL)
	req, _ := http.NewRequest("GET", ts.URL+"/api/channels", nil)
	req.Header.Set("Authorization", "Bearer "+session)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("channels status=%v err=%v", resp.StatusCode, err)
	}
	var channels []domain.Channel
	_ = json.NewDecoder(resp.Body).Decode(&channels)
	resp.Body.Close()
	if len(channels) != 1 {
		t.Fatalf("channels=%+v", channels)
	}
	// Create + send a post through the panel API.
	body, _ := json.Marshal(map[string]any{"text": "پست پنل", "channel_ids": []string{channels[0].ID}})
	req, _ = http.NewRequest("POST", ts.URL+"/api/posts", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+session)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create post status=%v err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()
	// Panel page loads.
	resp, _ = http.Get(ts.URL + "/")
	if resp.StatusCode != 200 {
		t.Fatalf("page status=%d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestPanelSessionExpiry(t *testing.T) {
	ts, srv := setup(t)
	defer ts.Close()
	srv.SessionTTL = -time.Second // sessions born expired
	session := login(t, ts.URL)
	req, _ := http.NewRequest("GET", ts.URL+"/api/dashboard", nil)
	req.Header.Set("Authorization", "Bearer "+session)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired session status=%d want 401", resp.StatusCode)
	}
}

func TestPanelDisabledWithoutToken(t *testing.T) {
	st, _ := store.NewMemory("")
	svc := app.New(st, bus.NewMock(), pay.StaticGateway{}, telegram.NewFake(), app.StaticAds{}, "salt")
	srv := web.New(svc, "inst", 1, "") // no token: fail closed
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	resp, err := http.Post(ts.URL+"/api/login", "application/json", bytes.NewBufferString(`{"token":""}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status=%d want 503 panel disabled", resp.StatusCode)
	}
}
