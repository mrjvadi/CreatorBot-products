package connect_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/vpn/internal/connect"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

func open(t *testing.T) *store.Store {
	t.Helper()
	box, err := secretbox.New(strings.Repeat("cd", 32))
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(context.Background(), testdb.New(t).AppDSN, "inst_A", box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestAStoredRemotePanelOpensIntoALiveDriverWithItsSealedCredentials(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	srv := paneltest.NewFamily(false, "admin", "hunter2-pass")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	p, err := s.CreatePanel(ctx, store.PanelInput{Name: "mz", Kind: panel.KindMarzban, Enabled: true,
		Secrets: store.Secrets{BaseURL: ts.URL, Username: "admin", Password: "hunter2-pass"}})
	if err != nil {
		t.Fatal(err)
	}
	drv, err := connect.Open(ctx, s, p)
	if err != nil {
		t.Fatal(err)
	}
	if err := drv.Health(ctx); err != nil {
		t.Fatalf("health with the stored credentials: %v", err)
	}
	// wrong stored credentials surface as ErrAuth
	bad := "wrong"
	if _, err := s.UpdatePanel(ctx, p.ID, store.PanelPatch{Name: "mz", Enabled: true, Password: &bad}); err != nil {
		t.Fatal(err)
	}
	drv, _ = connect.Open(ctx, s, p)
	if err := drv.Health(ctx); !errors.Is(err, panel.ErrAuth) {
		t.Fatalf("got %v, want ErrAuth", err)
	}
}

// A manual panel with nothing left to sell is "down" (V1 for manual stock).
func TestAManualPanelIsUnhealthyExactlyWhenItsStockIsEmpty(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	p, _ := s.CreatePanel(ctx, store.PanelInput{Name: "stock", Kind: panel.KindManual, Enabled: true})
	drv, err := connect.Open(ctx, s, p)
	if err != nil {
		t.Fatal(err)
	}
	if err := drv.Health(ctx); !errors.Is(err, panel.ErrOutOfStock) {
		t.Fatalf("empty stock: %v", err)
	}
	_, _ = s.ImportStock(ctx, p.ID, []string{"vless://a"})
	if err := drv.Health(ctx); err != nil {
		t.Fatalf("stocked: %v", err)
	}
	u, err := drv.CreateUser(ctx, panel.CreateRequest{Username: "alice_01"})
	if err != nil || len(u.Links) != 1 || u.Links[0] != "vless://a" {
		t.Fatalf("%+v %v", u, err)
	}
	if err := drv.Health(ctx); !errors.Is(err, panel.ErrOutOfStock) {
		t.Fatalf("sold out: %v", err)
	}
}

func TestAPanelOfAnUnknownConfigurationIsRefusedNotGuessed(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	// a marzneshin service is named by a number
	p, _ := s.CreatePanel(ctx, store.PanelInput{Name: "mz", Kind: panel.KindMarzneshin, Enabled: true, Inbounds: []string{"all"},
		Secrets: store.Secrets{BaseURL: "https://example.com", Username: "a", Password: "b"}})
	if _, err := connect.Open(ctx, s, p); !errors.Is(err, panel.ErrRejected) {
		t.Fatalf("got %v", err)
	}
}
