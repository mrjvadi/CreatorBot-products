package store_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

func input(name string) store.PanelInput {
	return store.PanelInput{Name: name, Kind: panel.KindMarzban, Enabled: true, Inbounds: []string{"vless"},
		Secrets: store.Secrets{BaseURL: "https://de1.example.com:8443", Username: "admin", Password: "Sup3r-Secret-pw", Token: "tok-123456"}}
}

// V7: what is stored is sealed, what is listed carries no secret, and the
// secrets come back only through PanelConfig.
func TestPanelSecretsAreSealedAtRestAndNeverListed(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := open(t, db, "inst_A")
	p, err := s.CreatePanel(ctx, input("de-1"))
	if err != nil || p.Host != "de1.example.com:8443" || p.Health != store.HealthUnknown {
		t.Fatalf("%+v %v", p, err)
	}
	var raw []byte
	if err := s.Pool().QueryRow(ctx, `select config_sealed from panels where id = $1`, p.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"Sup3r-Secret-pw", "tok-123456", "admin"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("the stored column holds %q in clear", secret)
		}
	}
	cfg, err := s.PanelConfig(ctx, p.ID)
	if err != nil || cfg.Password != "Sup3r-Secret-pw" || cfg.Token != "tok-123456" || cfg.BaseURL != "https://de1.example.com:8443" {
		t.Fatalf("config = %v, %v", cfg, err)
	}
}

func TestWithoutASealingKeyNothingIsStoredInClear(t *testing.T) {
	ctx := context.Background()
	s := openWith(t, testdb.New(t), "inst_A", &secretbox.Box{})
	if _, err := s.CreatePanel(ctx, input("de-1")); !errors.Is(err, secretbox.ErrNoKey) {
		t.Fatalf("got %v, want ErrNoKey", err)
	}
	if ps, _ := s.Panels(ctx); len(ps) != 0 {
		t.Fatal("a panel was stored without being sealed")
	}
	// a manual panel has no secrets, so it needs no key
	if _, err := s.CreatePanel(ctx, store.PanelInput{Name: "stock", Kind: panel.KindManual, Enabled: true}); err != nil {
		t.Fatal(err)
	}
}

func TestAPatchChangesOnlyTheSecretsItNamesAndResetsHealth(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	p, _ := s.CreatePanel(ctx, input("de-1"))
	_ = s.SetHealth(ctx, p.ID, store.HealthResult{Healthy: true, At: time.Now(), NextAt: time.Now().Add(time.Minute)})
	newPass := "N3w-password"
	got, err := s.UpdatePanel(ctx, p.ID, store.PanelPatch{Name: "de-1b", Enabled: true, Password: &newPass})
	if err != nil || got.Name != "de-1b" || got.Health != store.HealthUnknown {
		t.Fatalf("%+v %v", got, err)
	}
	cfg, _ := s.PanelConfig(ctx, p.ID)
	if cfg.Password != newPass || cfg.Token != "tok-123456" || cfg.Username != "admin" || cfg.BaseURL != "https://de1.example.com:8443" {
		t.Fatalf("a patch lost or kept the wrong secret: %v", cfg)
	}
	// a patch without secrets keeps the health
	_ = s.SetHealth(ctx, p.ID, store.HealthResult{Healthy: true, At: time.Now(), NextAt: time.Now()})
	got, _ = s.UpdatePanel(ctx, p.ID, store.PanelPatch{Name: "de-1c", Enabled: true})
	if got.Health != store.HealthHealthy {
		t.Fatalf("a rename reset the health: %+v", got)
	}
}

func TestAManualPanelHasNoCredentialsToChange(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	p, _ := s.CreatePanel(ctx, store.PanelInput{Name: "stock", Kind: panel.KindManual, Enabled: true})
	pw := "x"
	if _, err := s.UpdatePanel(ctx, p.ID, store.PanelPatch{Name: "stock", Password: &pw}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("got %v", err)
	}
	if cfg, err := s.PanelConfig(ctx, p.ID); err != nil || cfg.Kind != panel.KindManual {
		t.Fatalf("%v %v", cfg, err)
	}
}

// V1: only an enabled panel whose LAST check passed is sold from.
func TestOnlyAHealthyEnabledPanelOfTheLocationIsSellable(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	var ids []int
	for _, n := range []string{"a", "b", "c", "d"} {
		p, err := s.CreatePanel(ctx, input(n))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, p.ID)
	}
	loc, err := s.CreateLocation(ctx, store.LocationInput{Label: "Germany", Visible: true, PanelIDs: ids})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ok := store.HealthResult{Healthy: true, At: now, NextAt: now.Add(time.Minute)}
	bad := store.HealthResult{Healthy: false, ErrClass: "unavailable", FailStreak: 1, At: now, NextAt: now.Add(time.Minute)}
	_ = s.SetHealth(ctx, ids[0], ok)  // healthy
	_ = s.SetHealth(ctx, ids[1], bad) // failed its last check
	// ids[2] was never checked (unknown)
	_ = s.SetHealth(ctx, ids[3], ok) // healthy but switched off
	if _, err := s.UpdatePanel(ctx, ids[3], store.PanelPatch{Name: "d", Enabled: false}); err != nil {
		t.Fatal(err)
	}
	got, err := s.SellablePanels(ctx, loc.ID)
	if err != nil || len(got) != 1 || got[0].ID != ids[0] {
		t.Fatalf("sellable = %+v, %v; want only panel a", got, err)
	}
	_ = s.SetHealth(ctx, ids[0], bad)
	if got, _ = s.SellablePanels(ctx, loc.ID); len(got) != 0 {
		t.Fatalf("a panel that failed its last check is still sellable: %+v", got)
	}
}

func TestDuePanelsAreTheEnabledOnesWhoseNextCheckHasCome(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	a, _ := s.CreatePanel(ctx, input("a"))
	b, _ := s.CreatePanel(ctx, input("b"))
	off, _ := s.CreatePanel(ctx, input("off"))
	_, _ = s.UpdatePanel(ctx, off.ID, store.PanelPatch{Name: "off", Enabled: false})
	now := time.Now()
	_ = s.SetHealth(ctx, b.ID, store.HealthResult{Healthy: true, At: now, NextAt: now.Add(time.Hour)})
	due, err := s.DuePanels(ctx, now)
	if err != nil || len(due) != 1 || due[0].ID != a.ID {
		t.Fatalf("due = %+v, %v", due, err)
	}
	if due, _ = s.DuePanels(ctx, now.Add(2*time.Hour)); len(due) != 2 {
		t.Fatalf("an hour later both enabled panels are due: %+v", due)
	}
}
