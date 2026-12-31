package panel_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/giveaway/internal/domain"
	"github.com/mrjvadi/products/giveaway/internal/panel"
	"github.com/mrjvadi/products/giveaway/internal/service"
	"github.com/mrjvadi/products/giveaway/internal/store"
	"github.com/mrjvadi/products/giveaway/internal/testfake"
)

type harness struct {
	h     http.Handler
	svc   *service.Service
	clock *testfake.Clock
	cmpA  *domain.Campaign
}

func newHarness() *harness {
	clock := &testfake.Clock{T: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)}
	st := store.NewMemory()
	svc := service.New(service.Deps{
		Store: st, Membership: testfake.NewMembership(), Clock: clock,
		Seal:   func(b []byte) ([]byte, error) { return append([]byte("s:"), b...), nil },
		Unseal: func(b []byte) ([]byte, error) { return b[2:], nil },
	})
	for _, in := range []*domain.Instance{
		{ID: "inst-a", OwnerID: 1, BotUsername: "BotA", Plan: domain.PlanPro, DefaultLang: "fa", Settings: domain.DefaultSettings()},
		{ID: "inst-b", OwnerID: 2, BotUsername: "BotB", Plan: domain.PlanPro, DefaultLang: "en", Settings: domain.DefaultSettings()},
	} {
		_ = st.PutInstance(in)
	}
	p := &panel.Panel{Svc: svc, Store: st, Now: clock.Now, Sessions: map[string]panel.Session{
		"tok-a":       {InstanceID: "inst-a", UserID: 1, ExpiresAt: clock.T.Add(time.Hour)},
		"tok-b":       {InstanceID: "inst-b", UserID: 2, ExpiresAt: clock.T.Add(time.Hour)},
		"tok-expired": {InstanceID: "inst-a", UserID: 1, ExpiresAt: clock.T.Add(-time.Hour)},
	}}
	h := &harness{h: p.Handler(), svc: svc, clock: clock}
	c, err := svc.CreateCampaign(context.Background(), "inst-a", 1, service.CreateCampaignInput{
		Title: "قرعه‌کشی A", PrizeText: "جایزه", WinnersCount: 1,
		StartsAt: clock.T, EndsAt: clock.T.Add(7 * 24 * time.Hour),
		Channels: []domain.Channel{{ChatID: -100, Title: "کانال"}}, BaseTickets: 1, InvitePoints: 2,
	})
	if err != nil {
		panic(err)
	}
	h.cmpA, _ = svc.PublishCampaign(context.Background(), "inst-a", c.ID, 1)
	_, _ = svc.Join(context.Background(), "inst-a", h.cmpA.ID, service.JoinInput{TelegramID: 100, DisplayName: "الف", AccountAgeDays: 365})
	return h
}

func (h *harness) req(method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.h.ServeHTTP(w, r)
	return w
}

// بدون توکن یا با توکن منقضی دسترسی قطع است (fail-closed).
func TestAuthFailClosed(t *testing.T) {
	h := newHarness()
	if w := h.req("GET", "/api/dashboard", "", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", w.Code)
	}
	if w := h.req("GET", "/api/dashboard", "tok-expired", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("expired token: %d", w.Code)
	}
	if w := h.req("GET", "/api/dashboard", "tok-a", ""); w.Code != http.StatusOK {
		t.Fatalf("valid token: %d", w.Code)
	}
}

// جداسازی پنل: مشتری B کمپین و شرکت‌کننده‌های A را نمی‌بیند.
func TestPanelInstanceIsolation(t *testing.T) {
	h := newHarness()
	if w := h.req("GET", "/api/campaigns/"+h.cmpA.ID, "tok-b", ""); w.Code != http.StatusNotFound {
		t.Fatalf("cross-instance detail: %d", w.Code)
	}
	if w := h.req("GET", "/api/campaigns/"+h.cmpA.ID+"/participants", "tok-b", ""); w.Code != http.StatusNotFound {
		t.Fatalf("cross-instance participants: %d", w.Code)
	}
	w := h.req("GET", "/api/campaigns", "tok-b", "")
	if strings.Contains(w.Body.String(), h.cmpA.ID) {
		t.Fatal("campaign list leaked across instances")
	}
}

// بسته ممیزی بعد از قرعه از پنل قابل گرفتن و راستی‌آزمایی است؛ عمل حساس تأیید می‌خواهد.
func TestAuditBundleAndConfirmRequired(t *testing.T) {
	h := newHarness()
	// لغو بدون تأیید رد می‌شود.
	if w := h.req("POST", "/api/campaigns/"+h.cmpA.ID+"/cancel", "tok-a", `{"confirmed":false}`); w.Code != http.StatusPreconditionRequired {
		t.Fatalf("cancel without confirm: %d", w.Code)
	}
	if w := h.req("POST", "/api/campaigns/"+h.cmpA.ID+"/close", "tok-a", ""); w.Code != http.StatusOK {
		t.Fatalf("close: %d %s", w.Code, w.Body.String())
	}
	w := h.req("GET", "/api/campaigns/"+h.cmpA.ID+"/audit-bundle", "tok-a", "")
	if w.Code != http.StatusOK {
		t.Fatalf("audit bundle: %d", w.Code)
	}
	var bundle map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &bundle); err != nil {
		t.Fatal(err)
	}
	if bundle["verified"] != true || bundle["seed_revealed"] == "" || bundle["commitment"] == "" {
		t.Fatalf("bundle not verified: %v", bundle)
	}
}

// صفحه‌های اصلی پنل رندر می‌شوند و RTL فارسی‌اند.
func TestPanelPages(t *testing.T) {
	h := newHarness()
	w := h.req("GET", "/", "tok-a", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `dir="rtl"`) {
		t.Fatalf("dashboard page: %d", w.Code)
	}
	if w := h.req("GET", "/campaigns?lang=en", "tok-a", ""); !strings.Contains(w.Body.String(), `dir="ltr"`) {
		t.Fatal("english page not LTR")
	}
}

func TestCookieWriteNeedsCSRFHeader(t *testing.T) {
	h := newHarness()
	r := httptest.NewRequest(http.MethodPost, "/api/campaigns", strings.NewReader(`{}`))
	r.AddCookie(&http.Cookie{Name: "panel_token", Value: "tok-a"})
	w := httptest.NewRecorder()
	h.h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cookie POST without CSRF header: %d", w.Code)
	}
	r2 := httptest.NewRequest(http.MethodPost, "/api/campaigns", strings.NewReader(`{}`))
	r2.AddCookie(&http.Cookie{Name: "panel_token", Value: "tok-a"})
	r2.Header.Set("X-CSRF-Token", "1")
	w2 := httptest.NewRecorder()
	h.h.ServeHTTP(w2, r2)
	if w2.Code == http.StatusForbidden || w2.Code == http.StatusUnauthorized {
		t.Fatalf("cookie POST with CSRF header refused: %d", w2.Code)
	}
}
