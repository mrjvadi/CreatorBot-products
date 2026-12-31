package botwire

import (
	"context"
	"errors"
	"testing"
	"time"
)

const BotKind = "ai_credit"

type fakeEnt struct {
	e   Entitlement
	err error
}

func (f fakeEnt) Entitlement(_ context.Context, _ string) (Entitlement, error) { return f.e, f.err }

func TestSubjectAndEnvelopePerInstance(t *testing.T) {
	now := time.Unix(1700000000, 0)
	cred := Credential{InstanceID: "inst-1", BotKind: BotKind}
	key := []byte("0123456789abcdef0123")
	env, err := NewEnvelope(cred, key, "entitlement.get", "evt-1", map[string]string{"instance_id": "inst-2"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if env.InstanceID != "inst-1" {
		t.Fatalf("payload overrode credential: %s", env.InstanceID)
	}
	if err := Verify(cred, key, env, now); err != nil {
		t.Fatal(err)
	}
	other := Credential{InstanceID: "inst-2", BotKind: BotKind}
	if err := Verify(other, key, env, now); !errors.Is(err, ErrBadEnvelope) {
		t.Fatalf("cross-instance accepted: %v", err)
	}
	if _, err := Subject(Credential{InstanceID: "inst.>", BotKind: BotKind}, "x"); err == nil {
		t.Fatal("wildcard instance accepted")
	}
	if _, err := Subject(cred, "pay.*"); err == nil {
		t.Fatal("wildcard verb accepted")
	}
}

func TestEntitlementFailClosed(t *testing.T) {
	now := time.Unix(1700000000, 0)
	cred := Credential{InstanceID: "inst-1", BotKind: BotKind}
	if _, err := RequireEntitlement(context.Background(), nil, cred, now); !errors.Is(err, ErrNoEntitlement) {
		t.Fatalf("nil checker: %v", err)
	}
	other := fakeEnt{e: Entitlement{InstanceID: "inst-2", Active: true}}
	if _, err := RequireEntitlement(context.Background(), other, cred, now); !errors.Is(err, ErrNoEntitlement) {
		t.Fatalf("other instance: %v", err)
	}
	ok := fakeEnt{e: Entitlement{InstanceID: "inst-1", Active: true, Plan: "single", PaidUntil: now.Add(time.Hour)}}
	if _, err := RequireEntitlement(context.Background(), ok, cred, now); err != nil {
		t.Fatal(err)
	}
}

func TestNilScopeNegative(t *testing.T) {
	s := NilScope{InstanceID: "inst-1", BotKind: BotKind, Page: "dashboard"}
	if err := s.Authorize(NilRequest{InstanceID: "inst-1", BotKind: BotKind, Page: "dashboard", Field: "summary"}); err != nil {
		t.Fatal(err)
	}
	for _, r := range []NilRequest{
		{InstanceID: "inst-2", BotKind: BotKind, Page: "dashboard", Field: "summary"},
		{InstanceID: "inst-1", BotKind: BotKind, Page: "dashboard", Field: "token"},
		{InstanceID: "inst-1", BotKind: BotKind, Page: "other", Field: "scoped_logs"},
		{InstanceID: "inst-1", BotKind: BotKind, Page: "dashboard", Field: "summary", Sensitive: true},
	} {
		if err := s.Authorize(r); err == nil {
			t.Fatalf("Nil out-of-scope accepted: %+v", r)
		}
	}
}
