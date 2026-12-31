package panel_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/digital-shop/internal/domain"
	"github.com/mrjvadi/products/digital-shop/internal/fakes"
	"github.com/mrjvadi/products/digital-shop/internal/panel"
	"github.com/mrjvadi/products/digital-shop/internal/service"
	"github.com/mrjvadi/products/digital-shop/internal/store"
)

func setup() (*panel.Panel, *store.Memory) {
	st := store.NewMemory()
	st.PutInstance(domain.Instance{ID: "shop-a", OwnerID: 1, Plan: domain.PlanPaid, ShopName: "A"})
	st.PutInstance(domain.Instance{ID: "shop-b", OwnerID: 2, Plan: domain.PlanFree, ShopName: "B"})
	svc := service.New(service.Config{Store: st, Payments: fakes.NewFakePayments(),
		Supplier: fakes.NewMockSupplier(), Bus: &fakes.FakeBus{}})
	return panel.New(svc, st, []byte("test-secret")), st
}

func get(p *panel.Panel, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	p.Handler().ServeHTTP(rec, req)
	return rec
}

func TestPanelAuthAndExpiry(t *testing.T) {
	p, _ := setup()
	if rec := get(p, "/api/dashboard", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token must be 401, got %d", rec.Code)
	}
	if rec := get(p, "/api/dashboard", "forged.token"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("forged token must be 401, got %d", rec.Code)
	}
	expired := p.IssueToken("shop-a", -time.Hour)
	if rec := get(p, "/api/dashboard", expired); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expired token must be 401, got %d", rec.Code)
	}
	good := p.IssueToken("shop-a", time.Hour)
	if rec := get(p, "/api/dashboard", good); rec.Code != http.StatusOK {
		t.Fatalf("valid token must pass, got %d", rec.Code)
	}
}

func TestPanelInstanceIsolationAndMasking(t *testing.T) {
	p, st := setup()
	// Seed a delivered gift order in shop-a with a secret.
	now := time.Now()
	st.CreateOrder(domain.Order{
		ID: "ord_1", InstanceID: "shop-a", SKUID: "gift-10", Category: domain.CatGift,
		BuyerID: 99, Recipient: "@alice", Price: domain.TON(3_200_000_000),
		State: domain.StateDelivered, IdempotencyKey: "k",
		DeliverySecret: "GIFT-TEST-CODE-42", CreatedAt: now, UpdatedAt: now,
	})
	tokB := p.IssueToken("shop-b", time.Hour)
	rec := get(p, "/api/orders", tokB)
	if strings.Contains(rec.Body.String(), "ord_1") {
		t.Fatal("shop-b panel can see shop-a orders")
	}
	tokA := p.IssueToken("shop-a", time.Hour)
	rec = get(p, "/api/orders", tokA)
	body := rec.Body.String()
	if strings.Contains(body, "GIFT-TEST-CODE-42") || strings.Contains(body, "@alice") {
		t.Fatalf("panel must mask secret and recipient: %s", body)
	}
	if !strings.Contains(body, "ord_1") {
		t.Fatal("owner must see own order")
	}
	// Catalog flags placeholder prices as needing a real test.
	rec = get(p, "/api/catalog", tokA)
	var rows []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil || len(rows) == 0 {
		t.Fatalf("catalog: %v", err)
	}
	if rows[0]["needs_real_price_test"] != true {
		t.Fatal("prices must be flagged نیازمند تست واقعی")
	}
}

func TestPanelUpdateListingScoped(t *testing.T) {
	p, st := setup()
	tokA := p.IssueToken("shop-a", time.Hour)
	req := httptest.NewRequest("POST", "/api/catalog/stars-100",
		strings.NewReader(`{"price_ton_nano":2000000000,"enabled":false}`))
	req.Header.Set("Authorization", "Bearer "+tokA)
	rec := httptest.NewRecorder()
	p.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	la, _ := st.Listing("shop-a", "stars-100")
	lb, _ := st.Listing("shop-b", "stars-100")
	if la.Enabled || la.Price.Minor != 2_000_000_000 {
		t.Fatal("shop-a listing not updated")
	}
	if lb.Enabled || lb.Price.Minor == 2_000_000_000 { // seed catalog is off until price verified
		t.Fatal("shop-b listing changed by shop-a panel")
	}
}
