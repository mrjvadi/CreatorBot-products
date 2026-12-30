package fake_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/fake"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
)

func TestFakeKeepsToTheLifecycleContract(t *testing.T) {
	fp := fake.New(nil)
	paneltest.Lifecycle(t, paneltest.Fixture{Panel: fp, Use: fp.Use})
}

func TestFakeFailsOnDemandAndHeals(t *testing.T) {
	p := fake.New(nil)
	p.Fail(panel.ErrUnavailable)
	if err := p.Health(t.Context()); !errors.Is(err, panel.ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
	p.Fail(nil)
	if err := p.Health(t.Context()); err != nil || p.Calls("Health") != 2 {
		t.Fatalf("err %v calls %d", err, p.Calls("Health"))
	}
}

func TestFakeAgesWithItsClockAndUsage(t *testing.T) {
	now := time.Now()
	p := fake.New(func() time.Time { return now })
	if _, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "bob_02", DataLimit: 100, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	p.Use("bob_02", 100)
	if u, _ := p.GetUser(t.Context(), "bob_02"); u.Status != panel.StatusLimited {
		t.Fatalf("status = %q, want limited", u.Status)
	}
	now = now.Add(2 * time.Hour)
	if u, _ := p.GetUser(t.Context(), "bob_02"); u.Status != panel.StatusExpired {
		t.Fatalf("status = %q, want expired", u.Status)
	}
}
