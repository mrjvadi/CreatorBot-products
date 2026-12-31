package panel

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/paid-subscription/internal/domain"
	"github.com/mrjvadi/products/paid-subscription/internal/ports"
	"github.com/mrjvadi/products/paid-subscription/internal/service"
	"github.com/mrjvadi/products/paid-subscription/internal/store"
)

func fixture(t *testing.T) (*Panel, domain.Subscription) {
	t.Helper()
	st := store.NewMemory()
	n := 0
	svc := &service.Service{Store: st, Bus: &ports.FakeBus{},
		Botpay: &ports.FakeBotpay{OK: true}, Kit: &ports.FakeKit{}, TG: &ports.FakeTelegram{},
		NewID: func(p string) string { n++; return fmt.Sprintf("%s%d", p, n) }}
	svc.CreateInstance("inst-a", 1001, domain.TierPaid)
	svc.CreateInstance("inst-b", 2002, domain.TierPaid)
	ch, _ := svc.AddChannel("inst-a", -1001, "VIP", true, true)
	plan, _ := svc.AddPlan("inst-a", ch.ID, "ماهانه", 30, 10000, "IRT", 0)
	order, _ := svc.CreateOrder(t.Context(), "inst-a", 42, plan.ID, "", "p1")
	sub, err := svc.ConfirmKitPaid(t.Context(), "inst-a", order.ID, "pay-1")
	if err != nil {
		t.Fatal(err)
	}
	p := &Panel{Svc: svc, Store: st, InstanceID: "inst-a", Token: "tok-a",
		TokenExp: time.Now().Add(time.Hour)}
	return p, sub
}

func req(p *Panel, method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	p.Handler().ServeHTTP(w, r)
	return w
}

func TestPanelAuthExpiryAndInstanceBinding(t *testing.T) {
	p, _ := fixture(t)
	if w := req(p, "GET", "/api/dashboard", "", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", w.Code)
	}
	if w := req(p, "GET", "/api/dashboard", "wrong", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", w.Code)
	}
	if w := req(p, "GET", "/api/dashboard?instance=inst-b", "tok-a", ""); w.Code != http.StatusForbidden {
		t.Fatalf("cross-instance: %d", w.Code)
	}
	p.TokenExp = time.Now().Add(-time.Minute)
	if w := req(p, "GET", "/api/dashboard", "tok-a", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("expired token: %d", w.Code)
	}
	p.TokenExp = time.Now().Add(time.Hour)
	w := req(p, "GET", "/api/subscribers", "tok-a", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"total":1`) {
		t.Fatalf("subscribers: %d %s", w.Code, w.Body.String())
	}
	if w := req(p, "GET", "/?lang=fa", "tok-a", ""); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `dir="rtl"`) {
		t.Fatalf("fa page: %d", w.Code)
	}
	if w := req(p, "GET", "/?lang=en", "tok-a", ""); !strings.Contains(w.Body.String(), `dir="ltr"`) {
		t.Fatal("en page direction wrong")
	}
}

func TestPanelSensitiveActionsNeedConfirm(t *testing.T) {
	p, sub := fixture(t)
	path := "/api/subscribers/" + sub.ID + "/remove"
	if w := req(p, "POST", path, "tok-a", `{"why":"x"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("remove without confirm: %d", w.Code)
	}
	got, _ := p.Store.Sub("inst-a", sub.ID)
	if got.Status == domain.SubRemoved {
		t.Fatal("removed without confirm")
	}
	if w := req(p, "POST", path, "tok-a", `{"why":"x","confirm":true}`); w.Code != http.StatusOK {
		t.Fatalf("remove with confirm: %d %s", w.Code, w.Body.String())
	}
	if len(p.Store.Audits("inst-a")) != 1 {
		t.Fatal("manual remove not audited")
	}
}

func TestPanelRejectsOversizedBody(t *testing.T) {
	p, _ := fixture(t)
	big := `{"chat_id":1,"pad":"` + strings.Repeat("x", 2<<20) + `"}`
	if w := req(p, "POST", "/api/channels", "tok-a", big); w.Code == http.StatusOK {
		t.Fatalf("oversized body accepted: %d", w.Code)
	}
}
