package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/testdb"
)

// Every table: what instance A writes, instance B on the same database never
// sees, changes or deletes.
func TestTwoTenantsNeverSeeEachOther(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	a, b := open(t, db, "inst_A"), open(t, db, "inst_B")

	_ = a.EnsureOwner(ctx, 1)
	_, _ = a.ChangeAdmin(ctx, 1, 2, &admin.Perms{Stats: true})
	tag, _ := a.CreateTag(ctx, "vip")
	_ = a.SetBotTags(ctx, botA, []int32{tag.ID})
	num, _ := a.BotNum(ctx, botA)
	ad := newAd(t, a, func(sp *ads.Spec) { sp.Target = ads.Target{Kind: ads.TargetTags, Tags: []int32{tag.ID}} })
	_ = a.SaveInvite(ctx, store.Invite{Ad: ad.ID, Bot: botA, Name: ads.InviteName(ad.ID, num), URL: "https://t.me/+x"})
	_ = a.SetJoins(ctx, ads.InviteName(ad.ID, num), "2026-12-12", 4, 0)
	_ = a.SetSetting(ctx, "buttons.max_per_bot", "3")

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
	if ids, _ := b.OwnerIDs(ctx); len(ids) != 0 {
		t.Fatal("B sees A's owner")
	}
	// tags, bot_tags, bot_nums
	if ts, _ := b.Tags(ctx); len(ts) != 0 {
		t.Fatal("B sees A's tags")
	}
	if m, _ := b.BotTags(ctx); len(m) != 0 {
		t.Fatal("B sees A's bot tags")
	}
	if _, err := b.RenameTag(ctx, tag.ID, "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B renamed A's tag", err)
	}
	if err := b.DeleteTag(ctx, tag.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B deleted A's tag", err)
	}
	if err := b.SetBotTags(ctx, botA, []int32{tag.ID}); !errors.Is(err, store.ErrInvalid) {
		t.Fatal("B tagged with A's tag", err)
	}
	if n, _ := b.BotNum(ctx, botA); n == num {
		t.Fatal("B got A's bot number")
	}
	// ads, ad_targets
	if _, err := b.Ad(ctx, ad.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B sees A's ad", err)
	}
	if l, _ := b.Ads(ctx); len(l) != 0 {
		t.Fatal("B lists A's ads")
	}
	if _, err := b.UpdateAd(ctx, ad.ID, 1, ad.Spec); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B changed A's ad", err)
	}
	if _, err := b.ChangeState(ctx, ad.ID, 1, ads.Resume, 1); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B started A's ad", err)
	}
	if err := b.DeleteAd(ctx, ad.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B deleted A's ad", err)
	}
	if ids, _ := b.EndExpired(ctx, 1<<60); len(ids) != 0 {
		t.Fatal("B ended A's ads")
	}
	if ended, _ := b.EndIfJoinsReached(ctx, ad.ID); ended {
		t.Fatal("B ended A's ad by joins")
	}
	// ad_invites, ad_daily_joins
	if l, _ := b.Invites(ctx); len(l) != 0 {
		t.Fatal("B sees A's invites")
	}
	if rows, _ := b.JoinSeries(ctx, 30, t0); len(rows) != 0 {
		t.Fatal("B sees A's joins")
	}
	if names, _ := b.InviteNames(ctx, t0.AddDate(-1, 0, 0)); len(names) != 0 {
		t.Fatal("B sees A's invite names")
	}
	if tot, _ := b.AdJoinTotals(ctx); len(tot) != 0 {
		t.Fatal("B sees A's totals")
	}
	// settings
	if m, _ := b.Settings(ctx); len(m) != 0 {
		t.Fatal("B sees A's settings")
	}
	// bot_links
	pairs, _ := link.NewPGStore(b.Pool(), nil).List(ctx)
	if len(pairs) != 0 {
		t.Fatal("B sees A's pairings")
	}

	// A still has everything.
	if got, err := a.Ad(ctx, ad.ID); err != nil || got.State != ads.Draft {
		t.Fatal("A lost its ad", err)
	}
	if rows, _ := a.JoinSeries(ctx, 30, t0); len(rows) != 1 {
		t.Fatal("A lost its joins")
	}
	if ts, _ := a.Tags(ctx); len(ts) != 1 {
		t.Fatal("A lost its tags")
	}
	// the same names in two tenants are two rows
	if _, err := b.CreateTag(ctx, "vip"); err != nil {
		t.Fatal(err)
	}
}
