package panel_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/shop-support/internal/domain"
	"github.com/mrjvadi/products/shop-support/internal/mocks"
	"github.com/mrjvadi/products/shop-support/internal/panel"
	"github.com/mrjvadi/products/shop-support/internal/ports"
	"github.com/mrjvadi/products/shop-support/internal/security"
	"github.com/mrjvadi/products/shop-support/internal/service"
	"github.com/mrjvadi/products/shop-support/internal/store"
)

var secret = []byte("test-secret-not-real")

func newPanel(t *testing.T) (*panel.Panel, *service.Service) {
	t.Helper()
	bus := &mocks.Bus{Plan: ports.Plan{Tier: "pro", MaxProducts: 500, MaxOrdersMonth: -1, Active: true}}
	svc := service.New(store.NewMemory(), bus, mocks.PlanProvider{Bus: bus}, &mocks.PayEngine{}, mocks.Extractor{})
	_, err := svc.CreateProduct(context.Background(), "shop-a", service.ProductInput{
		TitleFA: "محصول الف", Price: 100, Currency: "IRT", Stock: 1,
		Delivery: domain.DeliveryManual, Publish: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &panel.Panel{Svc: svc, Secret: secret}, svc
}

func get(t *testing.T, p *panel.Panel, path, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	p.Handler().ServeHTTP(rec, req)
	return rec
}

func TestPanelAuthFailClosedAndExpiry(t *testing.T) {
	p, _ := newPanel(t)
	if rec := get(t, p, "/api/products", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: got %d", rec.Code)
	}
	if rec := get(t, p, "/api/products", "forged.token"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("forged token: got %d", rec.Code)
	}
	expired := security.SignToken(secret, "shop-a", "owner", -time.Hour, time.Now())
	if rec := get(t, p, "/api/products", expired); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expired token: got %d", rec.Code)
	}
	wrongSecret := security.SignToken([]byte("other"), "shop-a", "owner", time.Hour, time.Now())
	if rec := get(t, p, "/api/products", wrongSecret); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong-secret token: got %d", rec.Code)
	}
}

func TestPanelInstanceIsolation(t *testing.T) {
	p, _ := newPanel(t)
	tokenA := panel.MintToken(secret, "shop-a", "owner", time.Hour)
	tokenB := panel.MintToken(secret, "shop-b", "owner", time.Hour)

	rec := get(t, p, "/api/products", tokenA)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "محصول الف") {
		t.Fatalf("shop A panel wrong: %d %s", rec.Code, rec.Body.String())
	}
	rec = get(t, p, "/api/products", tokenB)
	var products []domain.Product
	if err := json.Unmarshal(rec.Body.Bytes(), &products); err != nil {
		t.Fatal(err)
	}
	if len(products) != 0 {
		t.Fatalf("shop B sees shop A products: %+v", products)
	}
	// Viewer role cannot mutate.
	viewer := panel.MintToken(secret, "shop-a", "viewer", time.Hour)
	req := httptest.NewRequest(http.MethodPost, "/api/products",
		strings.NewReader(`{"TitleFA":"x","Price":1,"Currency":"IRT","Stock":1,"Delivery":"manual","Publish":true}`))
	req.Header.Set("Authorization", "Bearer "+viewer)
	rec2 := httptest.NewRecorder()
	p.Handler().ServeHTTP(rec2, req)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("viewer mutated: %d", rec2.Code)
	}
}

func TestPanelTokenInURLRejected(t *testing.T) {
	p, _ := newPanel(t)
	token := panel.MintToken(secret, "shop-a", "owner", time.Hour)
	if rec := get(t, p, "/api/products?token="+token, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("query token accepted: %d", rec.Code)
	}
	if rec := get(t, p, "/api/products", token); rec.Code != http.StatusOK {
		t.Fatalf("bearer token rejected: %d", rec.Code)
	}
}
