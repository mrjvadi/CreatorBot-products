package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mrjvadi/products/kit/joinlink"
	"github.com/mrjvadi/products/member/internal/admin"
	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/testdb"
)

// Every table: what instance A writes, instance B on the same database never
// sees, changes or deletes.
func TestTwoTenantsNeverSeeEachOther(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	a, b := open(t, db, "inst_A"), open(t, db, "inst_B")

	// A writes into every table.
	_ = a.EnsureOwner(ctx, 1)
	_, _ = a.ChangeAdmin(ctx, 1, 2, &admin.Perms{Stats: true})
	_, _ = a.Observe(ctx, okChannel(-100))
	_, _ = a.AddRequest(ctx, -100, 7, t0, "ads")
	_ = a.Bump(ctx, t0, -100, store.KindJoined, "ads")
	_ = a.SetSetting(ctx, "notify.channel_state", "0")
	_, _ = a.KeepInviteLink(ctx, -100, "p1b2", "https://t.me/+a")

	// admins
	if _, err := b.Admin(ctx, 1); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B sees A's admin", err)
	}
	if as, _ := b.Admins(ctx); len(as) != 0 {
		t.Fatal("B lists A's admins")
	}
	if _, err := b.ChangeAdmin(ctx, 1, 2, nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B changed A's admins", err)
	}
	// channels
	if _, err := b.Channel(ctx, -100); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B sees A's channel", err)
	}
	if cs, _ := b.Channels(ctx); len(cs) != 0 {
		t.Fatal("B lists A's channels")
	}
	if _, err := b.SetAcceptRequests(ctx, -100, false); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B changed A's channel", err)
	}
	if err := b.SetLink(ctx, -100, joinlink.State{Source: joinlink.Own, URL: "https://x"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B changed A's channel link", err)
	}
	// join_requests
	if has, _ := b.HasRequest(ctx, -100, 7, t0.AddDate(0, 0, -1)); has {
		t.Fatal("B sees A's join request")
	}
	if n, _ := b.PurgeRequests(ctx, t0.AddDate(1, 0, 0)); n != 0 {
		t.Fatal("B purged A's join requests")
	}
	// daily_counts
	if s, _ := b.Series(ctx, 0, 30, t0); len(s) != 0 {
		t.Fatal("B sees A's counts")
	}
	if l, _ := b.LinkTotals(ctx, 30, t0); len(l) != 0 {
		t.Fatal("B sees A's link counts")
	}
	if today, _ := b.Today(ctx, t0); len(today) != 0 {
		t.Fatal("B sees A's day")
	}
	// invite_links
	if _, err := b.InviteLink(ctx, -100, "p1b2"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B sees A's invite link", err)
	}
	if rows, _ := b.NameCounts(ctx, []string{"ads"}, "2026-01-01"); len(rows) != 0 {
		t.Fatal("B sees A's link counters")
	}
	// settings
	if m, _ := b.Settings(ctx); len(m) != 0 {
		t.Fatal("B sees A's settings")
	}

	// A still has everything, after B tried to delete it all.
	if s, _ := a.Series(ctx, 0, 30, t0); len(s) != 1 {
		t.Fatal("A lost its counts")
	}
	if has, _ := a.HasRequest(ctx, -100, 7, t0.AddDate(0, 0, -1)); !has {
		t.Fatal("A lost its join request")
	}
	if as, _ := a.Admins(ctx); len(as) != 2 {
		t.Fatal("A lost admins")
	}
	// the same chat in two tenants is two rows
	if out, err := b.Observe(ctx, okChannel(-100)); err != nil || !out.Created {
		t.Fatal(out, err)
	}
}
