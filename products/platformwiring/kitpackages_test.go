package platformwiring_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mrjvadi/products/platformwiring/catalog"
	"github.com/mrjvadi/products/platformwiring/natscontract"
	"github.com/mrjvadi/products/platformwiring/nilscope"
	"github.com/mrjvadi/products/platformwiring/panelauth"
	"github.com/mrjvadi/products/platformwiring/payclient"
)

type fakeEnt struct {
	p   payclient.Plan
	err error
}

func (f fakeEnt) Plan(context.Context, string) (payclient.Plan, error) { return f.p, f.err }

func TestEntitlementPaidGetsPaidErrorFailsToFree(t *testing.T) {
	cred := payclient.Credential{InstanceID: "inst-1", Product: "channelpost"}
	paid := payclient.Client{Cred: cred, Entitlement: fakeEnt{p: payclient.Plan{Tier: "pro", Active: true}}}
	if got := paid.PlanOrFree(context.Background(), time.Now()); got.Tier != "pro" {
		t.Fatalf("paid customer on %q, want pro", got.Tier)
	}
	broken := payclient.Client{Cred: cred, Entitlement: fakeEnt{err: errors.New("down")}}
	if got := broken.PlanOrFree(context.Background(), time.Now()); got.Tier != "free" {
		t.Fatalf("error plan %q, want free fail-closed", got.Tier)
	}
	if got := (payclient.Client{Cred: cred}).PlanOrFree(context.Background(), time.Now()); got.Tier != "free" {
		t.Fatalf("nil entitlement %q, want free", got.Tier)
	}
}

func TestCheckoutInstanceFromCredentialAndNilEngine(t *testing.T) {
	c := payclient.Client{Cred: payclient.Credential{InstanceID: "inst-1", Product: "shop"}}
	req := payclient.CheckoutRequest{InstanceID: "inst-2", OrderRef: "o1", BuyerID: 7, AmountMinor: 100, Currency: "TON", IdempotencyKey: "k1"}
	if _, err := c.OpenCheckout(context.Background(), req); !errors.Is(err, payclient.ErrInstanceMismatch) {
		t.Fatalf("forged instance err=%v", err)
	}
	req.InstanceID = "inst-1"
	if _, err := c.OpenCheckout(context.Background(), req); !errors.Is(err, payclient.ErrNotConfigured) {
		t.Fatalf("nil engine err=%v, want fail-closed", err)
	}
}

func TestNATSACLNegative(t *testing.T) {
	id := natscontract.Identity{InstanceID: "inst-1", Product: "giveaway"}
	for _, denied := range []string{"pay.balance", "pay.plan", "wallet.debit", "ads.view", "ads.membership", "channelpost.post.published", "giveaway.*", ""} {
		if natscontract.CanPublish(id, denied) {
			t.Fatalf("ACL allowed %q", denied)
		}
	}
	for _, ok := range []string{"giveaway.campaign.drawn", "botpay.plan.get", "kit.payments.open"} {
		if !natscontract.CanPublish(id, ok) {
			t.Fatalf("ACL denied legit %q", ok)
		}
	}
	env, err := natscontract.NewEnvelope(id, "e1", "giveaway.campaign.drawn", "k1", time.Now(), map[string]string{"x": "y"})
	if err != nil {
		t.Fatal(err)
	}
	env.InstanceID = "inst-2"
	if err := natscontract.Validate(id, env); !errors.Is(err, natscontract.ErrInstanceMismatch) {
		t.Fatalf("cross-instance envelope err=%v", err)
	}
}

func TestPanelAuthBoundToInstance(t *testing.T) {
	iss := panelauth.Issuer{Secret: []byte("01234567890123456789012345678901")}
	tok, err := iss.Issue(panelauth.Session{InstanceID: "inst-1", UserID: 7, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := iss.Verify(tok, "inst-1", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := iss.Verify(tok, "inst-2", time.Now()); err == nil {
		t.Fatal("other instance accepted")
	}
	if _, err := iss.Verify(tok+"x", "inst-1", time.Now()); err == nil {
		t.Fatal("tampered accepted")
	}
	if _, err := (panelauth.Issuer{Secret: []byte("short")}).Verify(tok, "inst-1", time.Now()); err == nil {
		t.Fatal("short secret accepted")
	}
}

func TestNilScopeNegativeExtraction(t *testing.T) {
	scope := nilscope.Scope{InstanceID: "inst-1", Product: "shop-support", Page: "tickets"}
	if err := nilscope.Authorize(nilscope.Request{Scope: scope, Fields: []string{"ticket_summary"}}); err != nil {
		t.Fatal(err)
	}
	for _, r := range []nilscope.Request{
		{Scope: scope, TargetInstance: "inst-2"},
		{Scope: scope, Fields: []string{"bot_token"}},
		{Scope: scope, Fields: []string{"other_customer"}},
		{Scope: scope, Action: "send_reply"},
		{Scope: scope, Action: "act"},
	} {
		if err := nilscope.Authorize(r); err == nil {
			t.Fatalf("Nil extraction/action allowed: %+v", r)
		}
	}
	if err := nilscope.Authorize(nilscope.Request{Scope: scope, Action: "send_reply", HumanApproved: true}); err != nil {
		t.Fatal(err)
	}
	if got := nilscope.Redact("token=abc123 ok"); got != "token=[redacted] ok" {
		t.Fatalf("redact=%q", got)
	}
}

func TestCatalogSeedRules(t *testing.T) {
	good := catalog.Seed{Slug: "x", Kind: "bot", NameFA: "الف", NameEN: "X", DescFA: "توضیح", DescEN: "desc",
		Plans: []catalog.PlanSeed{{Tier: "free", AdsOnFree: true}, {Tier: "pro"}}}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	mod := good
	mod.Kind = "module"
	if err := mod.Validate(); err == nil {
		t.Fatal("module without host accepted (standalone sale)")
	}
	bad := good
	bad.DescEN = "with escrow"
	if err := bad.Validate(); err == nil {
		t.Fatal("escrow seed accepted")
	}
}
