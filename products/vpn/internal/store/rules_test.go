package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mrjvadi/products/kit/pgstore"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

// wrapped maps a raw driver error the way the store's own methods do.
func wrapped(err error) error { return pgstore.Wrap("seed", err) }

func seedService(t *testing.T, s *store.Store, panelID int, user int64, username string) error {
	t.Helper()
	ctx := context.Background()
	if _, err := s.Pool().Exec(ctx, `insert into users (telegram_id) values ($1) on conflict do nothing`, user); err != nil {
		t.Fatal(err)
	}
	_, err := s.Pool().Exec(ctx, `insert into services (user_id, product_title, price_minor, currency, panel_id, remote_username)
		values ($1, 'p', 1, 'IRT', $2, $3)`, user, panelID, username)
	return err
}

// V8: usernames are unique per panel for ever and always a safe charset.
func TestAPanelUsernameIsUniquePerPanelAndSafe(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	a, _ := s.CreatePanel(ctx, input("a"))
	b, _ := s.CreatePanel(ctx, input("b"))
	if err := seedService(t, s, a.ID, 7, "vpn_abc123"); err != nil {
		t.Fatal(err)
	}
	if err := seedService(t, s, a.ID, 8, "vpn_abc123"); !errors.Is(wrapped(err), store.ErrConflict) {
		t.Fatalf("the same name on the same panel: %v", err)
	}
	if err := seedService(t, s, b.ID, 8, "vpn_abc123"); err != nil {
		t.Fatalf("the same name on another panel is fine: %v", err)
	}
	for _, bad := range []string{"Vpn_ABC", "a b c", "ab", "x;drop", "vpn-abc"} {
		if err := seedService(t, s, a.ID, 9, bad); err == nil {
			t.Errorf("the database accepted the username %q", bad)
		}
	}
}

// V2: one idempotency key, at most one order — at the database, not by luck.
func TestOneIdempotencyKeyMakesAtMostOneOrder(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	_, _ = s.Pool().Exec(ctx, `insert into users (telegram_id) values (7)`)
	ins := func() error {
		_, err := s.Pool().Exec(ctx, `insert into orders (user_id, kind, idempotency_key, amount_minor, currency)
			values (7, 'buy', 'tg-update-4711', 100, 'IRT')`)
		return err
	}
	if err := ins(); err != nil {
		t.Fatal(err)
	}
	if err := ins(); err == nil {
		t.Fatal("a retried request made a second order")
	}
	if _, err := s.Pool().Exec(ctx, `insert into orders (user_id, kind, idempotency_key, amount_minor, currency)
		values (7, 'gift', 'k2', 1, 'IRT')`); err == nil {
		t.Fatal("an unknown order kind was accepted")
	}
}
