package registry_test

import (
	"errors"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/manual"
	"github.com/mrjvadi/products/vpn/internal/panel/registry"
)

func TestEveryKindBuildsItsOwnDriver(t *testing.T) {
	base := panel.Config{BaseURL: "https://panel.example", Username: "a", Password: "b", Token: "k"}
	inbounds := map[string][]string{panel.KindXUI: {"1"}, panel.KindMarzneshin: {"1"}, panel.KindPasarguard: {"1"}}
	for _, kind := range registry.Kinds() {
		cfg := base
		cfg.Kind, cfg.Inbounds = kind, inbounds[kind]
		p, err := registry.New(cfg, registry.WithStock(manual.NewMemory("x")))
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if p.Kind() != kind {
			t.Errorf("kind %s built a %s driver", kind, p.Kind())
		}
	}
}

func TestAnUnknownKindIsAnErrorNotAFallback(t *testing.T) {
	for _, kind := range []string{"", "marzbann", "MARZBAN", "wireguard"} {
		p, err := registry.New(panel.Config{Kind: kind, BaseURL: "https://panel.example"})
		if !errors.Is(err, panel.ErrRejected) || p != nil {
			t.Errorf("kind %q: panel %v err %v", kind, p, err)
		}
	}
}

func TestAFailedConstructorGivesANilInterface(t *testing.T) {
	p, err := registry.New(panel.Config{Kind: panel.KindXUI, BaseURL: "https://panel.example", Inbounds: []string{"x"}})
	if err == nil || p != nil {
		t.Fatalf("panel %v err %v: a driver that failed to build must not be returned", p, err)
	}
	if _, err := registry.New(panel.Config{Kind: panel.KindManual}); !errors.Is(err, panel.ErrRejected) {
		t.Fatalf("manual without a stock = %v", err)
	}
}

func TestConfigNeverPrintsItsSecrets(t *testing.T) {
	cfg := panel.Config{Kind: "marzban", BaseURL: "https://p.example/ADMINPATH", Password: "pw-secret", Token: "tok-secret"}
	for _, s := range []string{cfg.String(), cfg.GoString()} {
		for _, bad := range []string{"pw-secret", "tok-secret", "ADMINPATH"} {
			if contains(s, bad) {
				t.Errorf("%q leaks %q", s, bad)
			}
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// The table the web shows before connecting is the same the drivers report.
func TestCapsForAgreesWithEveryDriver(t *testing.T) {
	base := panel.Config{BaseURL: "https://panel.example", Username: "a", Password: "b", Token: "k"}
	inbounds := map[string][]string{panel.KindXUI: {"1"}, panel.KindMarzneshin: {"1"}, panel.KindPasarguard: {"1"}}
	for _, kind := range registry.Kinds() {
		cfg := base
		cfg.Kind, cfg.Inbounds = kind, inbounds[kind]
		p, err := registry.New(cfg, registry.WithStock(manual.NewMemory("x")))
		if err != nil {
			t.Fatal(err)
		}
		if got, want := panel.CapsOf(p), registry.CapsFor(kind); got != want {
			t.Errorf("%s: driver says %+v, table says %+v", kind, got, want)
		}
	}
	if registry.CapsFor("hiddify") != (panel.Caps{}) || registry.CapsFor("manual") != (panel.Caps{}) {
		t.Error("hiddify and manual have no verified power tools")
	}
}
