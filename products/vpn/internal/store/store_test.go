package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

func box(t testing.TB) *secretbox.Box {
	t.Helper()
	b, err := secretbox.New(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func open(t *testing.T, db testdb.DB, inst string) *store.Store {
	t.Helper()
	return openWith(t, db, inst, box(t))
}

func openWith(t *testing.T, db testdb.DB, inst string, b *secretbox.Box) *store.Store {
	t.Helper()
	s, err := store.Open(context.Background(), db.AppDSN, inst, b)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestAnAdminChangeFollowsTheSharedRule(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	if err := s.EnsureOwner(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangeAdmin(ctx, 1, 2, &admin.Perms{Admins: true, Stats: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangeAdmin(ctx, 2, 3, &admin.Perms{Panels: true}); !errors.Is(err, admin.ErrNotAllowed) {
		t.Fatalf("a manager gave a right they lack: %v", err)
	}
	if _, err := s.ChangeAdmin(ctx, 2, 1, nil); !errors.Is(err, admin.ErrOwnerFixed) {
		t.Fatalf("the owner was removed: %v", err)
	}
	if as, _ := s.Admins(ctx); len(as) != 2 || !as[0].IsOwner || as[0].Perms != admin.Full() {
		t.Fatalf("admins = %+v", as)
	}
}

func TestSettingsStoreAndAnEmptyValueRestoresTheDefault(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	_ = s.SetSetting(ctx, "grace_days", "9")
	if m, _ := s.Settings(ctx); m["grace_days"] != "9" {
		t.Fatalf("%v", m)
	}
	_ = s.SetSetting(ctx, "grace_days", "")
	if m, _ := s.Settings(ctx); len(m) != 0 {
		t.Fatalf("%v", m)
	}
}

// V9: the audit log only grows, even for the app role itself.
func TestTheAuditLogCanBeAppendedButNeverRewrittenOrErased(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	_ = s.Audit(ctx, 1, "panel.create", "panel:1", map[string]any{"name": "de-1"})
	_ = s.Audit(ctx, 2, "settings.update", "grace_days", nil)
	log, err := s.AuditLog(ctx, 10)
	if err != nil || len(log) != 2 || log[0].Action != "settings.update" || log[0].Detail == nil {
		t.Fatalf("log = %+v, %v", log, err)
	}
	if _, err := s.Pool().Exec(ctx, `update audit_log set actor = 9`); err == nil {
		t.Fatal("the app role rewrote the audit log")
	}
	if _, err := s.Pool().Exec(ctx, `delete from audit_log`); err == nil {
		t.Fatal("the app role erased the audit log")
	}
}
