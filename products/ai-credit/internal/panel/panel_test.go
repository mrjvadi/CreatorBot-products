package panel

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/ai-credit/internal/ai"
	"github.com/mrjvadi/products/ai-credit/internal/ledger"
	"github.com/mrjvadi/products/ai-credit/internal/model"
	"github.com/mrjvadi/products/ai-credit/internal/service"
)

func setup() *Panel {
	svc := service.New(ledger.New(nil), &ai.Mock{})
	svc.RegisterInstance(model.DefaultSettings("inst-a", model.PlanSingle, 99))
	svc.RegisterInstance(model.DefaultSettings("inst-b", model.PlanSingle, 100))
	_ = svc.GrantMonthlyPool("inst-a", "2026-12")
	_ = svc.GrantMonthlyPool("inst-b", "2026-12")
	return New("inst-a", svc, "secret-token", time.Hour)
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

func TestPanelAuthAndInstanceIsolation(t *testing.T) {
	p := setup()
	if w := req(p, "GET", "/api/overview", "", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("no token = %d, want 401", w.Code)
	}
	if w := req(p, "GET", "/api/overview", "wrong", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token = %d, want 401", w.Code)
	}
	// A valid token for inst-a can never reach inst-b.
	if w := req(p, "GET", "/api/overview?instance_id=inst-b", "secret-token", ""); w.Code != http.StatusForbidden {
		t.Fatalf("other instance = %d, want 403", w.Code)
	}
	w := req(p, "GET", "/api/overview", "secret-token", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "inst-a") {
		t.Fatalf("overview = %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "inst-b") {
		t.Fatal("overview leaks another instance")
	}
}

func TestPanelTokenExpiry(t *testing.T) {
	p := setup()
	p.IssuedAt = time.Now().Add(-2 * time.Hour) // TTL is 1h
	if w := req(p, "GET", "/api/overview", "secret-token", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("expired token = %d, want 401", w.Code)
	}
}

func TestPanelSettingsAndGrant(t *testing.T) {
	p := setup()
	w := req(p, "GET", "/api/settings", "secret-token", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "tiers_and_quota") {
		t.Fatalf("settings groups missing: %d %s", w.Code, w.Body.String())
	}
	// Grant from pool, idempotent by ref.
	body := `{"user_id":7,"tier":"chat_pro","amount":5,"ref":"g1"}`
	if w := req(p, "POST", "/api/grant", "secret-token", body); w.Code != http.StatusOK {
		t.Fatalf("grant = %d %s", w.Code, w.Body.String())
	}
	if w := req(p, "POST", "/api/grant", "secret-token", body); w.Code != http.StatusOK {
		t.Fatalf("duplicate grant = %d", w.Code)
	}
	if bal := p.Svc.Ledger.Balance("inst-a", 7, model.TierChatPro); bal != 5 {
		t.Fatalf("balance after duplicate grant = %d, want 5", bal)
	}
	// Over-pool grant fails closed with conflict.
	body = `{"user_id":7,"tier":"chat_pro","amount":999999,"ref":"g2"}`
	if w := req(p, "POST", "/api/grant", "secret-token", body); w.Code != http.StatusConflict {
		t.Fatalf("over-pool grant = %d, want 409", w.Code)
	}
}
