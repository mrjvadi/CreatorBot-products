package wiring

import (
	"context"
	"testing"
	"time"

	"github.com/mrjvadi/products/platformwiring/natscontract"
	"github.com/mrjvadi/products/platformwiring/nilscope"
	"github.com/mrjvadi/products/platformwiring/panelauth"
	"github.com/mrjvadi/products/platformwiring/payclient"
)

type fakeEnt struct{ p payclient.Plan }

func (f fakeEnt) Plan(context.Context, string) (payclient.Plan, error) { return f.p, nil }

func adapter() Adapter {
	return Adapter{
		Pay: payclient.Client{Cred: payclient.Credential{InstanceID: "inst-1", Product: Slug},
			Entitlement: fakeEnt{payclient.Plan{Tier: "free", Active: true}}},
		Panel:    panelauth.Issuer{Secret: []byte("01234567890123456789012345678901")},
		HostSlug: "channel-post",
	}
}

func TestWiringStartupSeedACLNilPanel(t *testing.T) {
	a := adapter()
	if err := a.ValidateStartup(); err != nil {
		t.Fatal(err)
	}
	if err := Seed().Validate(); err != nil {
		t.Fatal(err)
	}
	// ACL negative: legacy pay.* and other products denied
	for _, denied := range []string{"pay.balance", "wallet.debit", "ads.view"} {
		if natscontract.CanPublish(a.Identity(), denied) {
			t.Fatalf("ACL allowed %s", denied)
		}
	}
	env, err := a.Envelope("e1", Subjects[0], "k1", time.Now(), map[string]string{"x": "y"})
	if err != nil {
		t.Fatal(err)
	}
	if env.Version != 1 || env.InstanceID != "inst-1" {
		t.Fatalf("envelope %+v", env)
	}
	// Nil negative extraction
	if err := a.NilAuthorize("home", nilscope.Request{TargetInstance: "inst-2"}); err == nil {
		t.Fatal("Nil cross-customer allowed")
	}
	if err := a.NilAuthorize("home", nilscope.Request{Fields: []string{"bot_token"}}); err == nil {
		t.Fatal("Nil token extraction allowed")
	}
	if err := a.NilAuthorize("home", nilscope.Request{Fields: []string{"summary"}}); err != nil {
		t.Fatal(err)
	}
	// Panel auth bound to instance
	tok, err := a.Panel.Issue(panelauth.Session{InstanceID: "inst-1", UserID: 7, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Panel.Verify(tok, "inst-2", time.Now()); err == nil {
		t.Fatal("panel other instance accepted")
	}
	// Checkout fail-closed without live kit engine, forged instance denied
	req := payclient.CheckoutRequest{InstanceID: "inst-2", OrderRef: "o1", BuyerID: 7, AmountMinor: 1, Currency: "TON", IdempotencyKey: "k"}
	if _, err := a.Pay.OpenCheckout(context.Background(), req); err == nil {
		t.Fatal("forged checkout accepted")
	}
}

func TestStandaloneForbidden(t *testing.T) {
	a := adapter()
	a.HostSlug = ""
	if err := a.ValidateStartup(); err == nil {
		t.Fatal("standalone anonymous-chat accepted")
	}
	a.HostSlug = "downloader"
	if err := a.ValidateStartup(); err == nil {
		t.Fatal("wrong host accepted")
	}
	a.HostSlug = "shop-support"
	if err := a.ValidateStartup(); err != nil {
		t.Fatal(err)
	}
	if Seed().Kind != "module" {
		t.Fatal("seed kind must be module")
	}
}
