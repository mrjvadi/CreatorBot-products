package platformwiring

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

func TestSignedEventVerifiesAndForgeryFails(t *testing.T) {
	id, pub, err := NewIdentity("inst-1", "guardian")
	if err != nil {
		t.Fatal(err)
	}
	other, _, _ := NewIdentity("inst-2", "guardian")
	v := NewVerifier()
	if err := v.Register("inst-1", "guardian", pub); err != nil {
		t.Fatal(err)
	}
	e, err := id.Sign(EventAdView, "slot-9", SubjectHash("inst-1", 42), now)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Verify(e, now); err != nil {
		t.Fatalf("valid event rejected: %v", err)
	}
	if err := v.Verify(e, now); !errors.Is(err, ErrReplay) {
		t.Fatalf("replay: got %v", err)
	}
	// Forged: another instance signs but claims inst-1.
	forged, _ := other.Sign(EventAdView, "slot-9", "x", now)
	forged.InstanceID = "inst-1"
	if err := v.Verify(forged, now); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("cross-instance forgery: got %v", err)
	}
	// Tampered slot after signing.
	tampered, _ := id.Sign(EventAdMembership, "slot-1", "x", now)
	tampered.SlotID = "slot-2"
	if err := v.Verify(tampered, now); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("tamper: got %v", err)
	}
	// Backdated beyond the window (cap-dodging) and unknown instance.
	old, _ := id.Sign(EventAdView, "slot-9", "x", now.Add(-time.Hour))
	if err := v.Verify(old, now); !errors.Is(err, ErrStaleEvent) {
		t.Fatalf("backdate: got %v", err)
	}
	unk, _ := other.Sign(EventAdView, "s", "x", now)
	if err := v.Verify(unk, now); !errors.Is(err, ErrUnknownInstance) {
		t.Fatalf("unknown: got %v", err)
	}
	// Same key registered under another product must not verify.
	v2 := NewVerifier()
	_ = v2.Register("inst-1", "vpn", pub)
	fresh, _ := id.Sign(EventAdView, "slot-9", "x", now)
	if err := v2.Verify(fresh, now); !errors.Is(err, ErrWrongProduct) {
		t.Fatalf("wrong product: got %v", err)
	}
}

type fakeSource struct {
	sub Subscription
	err error
}

func (f fakeSource) Subscription(context.Context, string, string) (Subscription, error) {
	return f.sub, f.err
}

func TestEntitlementFailClosed(t *testing.T) {
	paid := Subscription{InstanceID: "i1", Product: "vpn", Plan: "pro", PaidUntil: now.Add(time.Hour)}
	cases := []struct {
		name string
		src  EntitlementSource
		want bool
	}{
		{"paid", fakeSource{sub: paid}, true},
		{"error", fakeSource{err: errors.New("nats down")}, false},
		{"expired", fakeSource{sub: Subscription{InstanceID: "i1", Product: "vpn", Plan: "pro", PaidUntil: now.Add(-time.Minute)}}, false},
		{"free", fakeSource{sub: Subscription{InstanceID: "i1", Product: "vpn"}}, false},
		{"other instance", fakeSource{sub: Subscription{InstanceID: "i2", Product: "vpn", Plan: "pro", PaidUntil: now.Add(time.Hour)}}, false},
		{"nil source", nil, false},
	}
	for _, c := range cases {
		g := &Gate{Source: c.src}
		if got := g.Paid(context.Background(), "i1", "vpn", now); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestCatalogSeedIdempotent(t *testing.T) {
	entry := CatalogEntry{Slug: "guardian", NameFA: "محافظ", NameEN: "Guardian",
		Capabilities: []string{"join-wall"}, Subjects: []string{"svc.v1.ads.instance"}}
	create, update, err := SeedPlan([]CatalogEntry{entry}, nil)
	if err != nil || len(create) != 1 || len(update) != 0 {
		t.Fatalf("first seed: %v %v %v", create, update, err)
	}
	create, update, err = SeedPlan([]CatalogEntry{entry}, []CatalogEntry{entry})
	if err != nil || len(create) != 0 || len(update) != 0 {
		t.Fatalf("re-seed must be a no-op: %v %v %v", create, update, err)
	}
	bad := entry
	bad.NameEN = "Guardian ۲"
	if err := bad.Validate(); err == nil {
		t.Fatal("Persian digit accepted")
	}
	bad = entry
	bad.Subjects = []string{"pay.legacy.charge"}
	if err := bad.Validate(); err == nil {
		t.Fatal("non-contract subject accepted")
	}
}

func TestNilScopeNegativeExtraction(t *testing.T) {
	scope := LogScope{InstanceID: "i1", Product: "uploader", Page: "support"}
	lines := []LogLine{
		{InstanceID: "i1", Product: "uploader", Page: "support", At: now, Text: "ok token=abc123 done"},
		{InstanceID: "i2", Product: "uploader", Page: "support", At: now, Text: "other customer"},
		{InstanceID: "i1", Product: "vpn", Page: "support", At: now, Text: "other product"},
	}
	out, err := ScopedLogs(scope, scope, lines)
	if err != nil || len(out) != 1 {
		t.Fatalf("scoped read: %v %v", out, err)
	}
	if strings.Contains(out[0].Text, "abc123") {
		t.Fatalf("secret leaked: %q", out[0].Text)
	}
	for _, want := range []LogScope{
		{InstanceID: "i2", Product: "uploader", Page: "support"},
		{InstanceID: "i1", Product: "vpn", Page: "support"},
		{InstanceID: "i1", Product: "uploader", Page: "../admin"},
		{InstanceID: "i1", Product: "uploader", Page: "settings"},
	} {
		if _, err := ScopedLogs(scope, want, lines); !errors.Is(err, ErrOutOfScope) {
			t.Errorf("extraction %+v: got %v", want, err)
		}
	}
}
