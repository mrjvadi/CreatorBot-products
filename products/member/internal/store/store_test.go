package store_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/joinlink"
	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/member/internal/admin"
	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/testdb"
)

var t0 = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func open(t *testing.T, db testdb.DB, inst string) *store.Store {
	t.Helper()
	s, err := store.Open(context.Background(), db.AppDSN, inst)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func okChannel(chat int64) store.Observation {
	return store.Observation{ChatID: chat, Title: "News", Username: "news_ch", OK: true, IsAdmin: true,
		Rights: store.Rights{InviteUsers: true}, By: 1, At: t0}
}

func TestObserveCreatesRefreshesAndReportsEachChangeOnce(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")

	out, err := s.Observe(ctx, okChannel(-100))
	if err != nil || !out.Created || out.Channel.State != store.StateOK || !out.Channel.AcceptRequests || out.Channel.AddedBy != 1 {
		t.Fatal(out, err)
	}
	lost := okChannel(-100)
	lost.OK, lost.Reason, lost.IsAdmin, lost.Rights, lost.By = false, "not_admin", false, store.Rights{}, 9
	if out, err = s.Observe(ctx, lost); err != nil || !out.WentLost || out.Created || out.Channel.LostAt == nil || out.Channel.AddedBy != 1 {
		t.Fatal(out, err)
	}
	if out, _ = s.Observe(ctx, lost); out.WentLost || out.Recovered {
		t.Fatal("a second loss was reported", out)
	}
	if out, err = s.Observe(ctx, okChannel(-100)); err != nil || !out.Recovered || out.Channel.LostAt != nil || out.Channel.Reason != "" {
		t.Fatal(out, err)
	}
	if out, _ = s.Observe(ctx, okChannel(-100)); out.Recovered || out.WentLost {
		t.Fatal("a second recovery was reported", out)
	}
	if total, lostN, _ := s.ChannelCounts(ctx); total != 1 || lostN != 0 {
		t.Fatal(total, lostN)
	}
}

func TestObserveRefusesAPrivateChatID(t *testing.T) {
	s := open(t, testdb.New(t), "inst_A")
	if _, err := s.Observe(context.Background(), okChannel(5)); !errors.Is(err, store.ErrInvalid) {
		t.Fatal(err)
	}
}

// M4: ten updates at once still make one loss, one message.
func TestAConcurrentLossIsReportedExactlyOnce(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	if _, err := s.Observe(ctx, okChannel(-100)); err != nil {
		t.Fatal(err)
	}
	lost := okChannel(-100)
	lost.OK, lost.Reason = false, "removed"
	var wg sync.WaitGroup
	var reported atomic.Int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if out, err := s.Observe(ctx, lost); err == nil && out.WentLost {
				reported.Add(1)
			}
		}()
	}
	wg.Wait()
	if reported.Load() != 1 {
		t.Fatalf("the loss was reported %d times", reported.Load())
	}
}

func TestChannelRulesAndLists(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	_, _ = s.Observe(ctx, okChannel(-100))
	b := okChannel(-200)
	b.Title = "A first"
	_, _ = s.Observe(ctx, b)
	cs, err := s.Channels(ctx)
	if err != nil || len(cs) != 2 || cs[0].ChatID != -200 {
		t.Fatal(cs, err)
	}
	c, err := s.SetAcceptRequests(ctx, -100, false)
	if err != nil || c.AcceptRequests {
		t.Fatal(c, err)
	}
	if err := s.SetLink(ctx, -100, joinlink.State{Source: joinlink.Own, URL: "https://t.me/+abc"}); err != nil {
		t.Fatal(err)
	}
	if c, _ = s.Channel(ctx, -100); c.InviteURL != "https://t.me/+abc" || c.AcceptRequests {
		t.Fatal(c)
	}
	if _, err := s.Channel(ctx, -999); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.SetLink(ctx, -999, joinlink.State{Source: joinlink.Own, URL: "https://x"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

// M2
func TestJoinRequestsAreRememberedCountedOnceAndForgotten(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	fresh, err := s.AddRequest(ctx, -100, 7, t0, "ads")
	if err != nil || !fresh {
		t.Fatal(fresh, err)
	}
	if again, _ := s.AddRequest(ctx, -100, 7, t0.Add(time.Hour), "ads"); again {
		t.Fatal("a second request by the same user is not new")
	}
	if has, _ := s.HasRequest(ctx, -100, 7, t0.Add(-time.Hour)); !has {
		t.Fatal("request lost")
	}
	if has, _ := s.HasRequest(ctx, -100, 7, t0.Add(2*time.Hour)); has {
		t.Fatal("an old request counted")
	}
	if has, _ := s.HasRequest(ctx, -200, 7, t0.Add(-time.Hour)); has {
		t.Fatal("a request for another chat counted")
	}
	if err := s.DropRequest(ctx, -100, 7); err != nil {
		t.Fatal(err)
	}
	if has, _ := s.HasRequest(ctx, -100, 7, t0.Add(-time.Hour)); has {
		t.Fatal("not dropped")
	}
	_, _ = s.AddRequest(ctx, -100, 8, t0, "")
	_, _ = s.AddRequest(ctx, -100, 9, t0.Add(48*time.Hour), "")
	n, err := s.PurgeRequests(ctx, t0.Add(24*time.Hour))
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

// M8
func TestDailyCountsPerChannelAndPerInviteLink(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	for i := 0; i < 3; i++ {
		_ = s.Bump(ctx, t0, -100, store.KindJoined, "ads")
	}
	_ = s.Bump(ctx, t0, -100, store.KindJoined, "")
	_ = s.Bump(ctx, t0, -100, store.KindLeft, "ads") // only a join has a link
	_ = s.Bump(ctx, t0, -200, store.KindRequested, "")
	_ = s.Bump(ctx, t0.AddDate(0, 0, -2), -100, store.KindJoined, "")

	series, err := s.Series(ctx, 0, 7, t0)
	if err != nil || len(series) != 2 {
		t.Fatal(series, err)
	}
	if series[1] != (store.DayCount{Day: "2026-12-10", Joined: 4, Left: 1, Requested: 1}) {
		t.Fatal(series[1])
	}
	one, _ := s.Series(ctx, -200, 7, t0)
	if len(one) != 1 || one[0].Requested != 1 || one[0].Joined != 0 {
		t.Fatal(one)
	}
	today, _ := s.Today(ctx, t0)
	if today[-100].Joined != 4 || today[-100].Left != 1 || today[-200].Requested != 1 {
		t.Fatal(today)
	}
	links, err := s.LinkTotals(ctx, 7, t0)
	if err != nil || len(links) != 1 || links[0].Name != "ads" || links[0].Joined != 3 {
		t.Fatal(links, err)
	}
}

func TestSettingsStoreAndReset(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	_ = s.SetSetting(ctx, "k", "1")
	if m, _ := s.Settings(ctx); m["k"] != "1" {
		t.Fatal(m)
	}
	_ = s.SetSetting(ctx, "k", "")
	if m, _ := s.Settings(ctx); len(m) != 0 {
		t.Fatal(m)
	}
}

func TestOwnerAndAdmins(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	if err := s.EnsureOwner(ctx, 1); err != nil {
		t.Fatal(err)
	}
	a, err := s.Admin(ctx, 1)
	if err != nil || !a.IsOwner || a.Perms != admin.Full() {
		t.Fatal(a, err)
	}
	if ok, _ := s.IsAdmin(ctx, 1); !ok {
		t.Fatal("owner is an admin")
	}
	if ok, err := s.IsAdmin(ctx, 2); ok || err != nil {
		t.Fatal(ok, err)
	}
}

func TestChangeAdminFollowsTheRuleOnTheStoredRows(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	_ = s.EnsureOwner(ctx, 1)
	mgr := admin.Perms{Channels: true, Admins: true}
	if _, err := s.ChangeAdmin(ctx, 1, 2, &mgr); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangeAdmin(ctx, 1, 3, &admin.Perms{Settings: true}); err != nil {
		t.Fatal(err)
	}
	// 2 may not strip 3 (holds more), nor hand out more than 2 holds, nor touch the owner
	if _, err := s.ChangeAdmin(ctx, 2, 3, nil); !errors.Is(err, admin.ErrNotAllowed) {
		t.Fatal("removed a stronger admin:", err)
	}
	if _, err := s.ChangeAdmin(ctx, 2, 3, &admin.Perms{}); !errors.Is(err, admin.ErrNotAllowed) {
		t.Fatal("demoted a stronger admin:", err)
	}
	if _, err := s.ChangeAdmin(ctx, 2, 4, &admin.Perms{Bots: true}); !errors.Is(err, admin.ErrNotAllowed) {
		t.Fatal("granted more than held:", err)
	}
	if _, err := s.ChangeAdmin(ctx, 2, 1, &admin.Perms{}); !errors.Is(err, admin.ErrOwnerFixed) {
		t.Fatal(err)
	}
	if got, _ := s.Admin(ctx, 3); got.Perms != (admin.Perms{Settings: true}) {
		t.Fatal("the refused change was applied", got)
	}
	// what they may do
	if got, err := s.ChangeAdmin(ctx, 2, 4, &admin.Perms{Channels: true}); err != nil || !got.Perms.Channels {
		t.Fatal(got, err)
	}
	if _, err := s.ChangeAdmin(ctx, 2, 4, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangeAdmin(ctx, 2, 4, nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := s.ChangeAdmin(ctx, 99, 4, &admin.Perms{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("someone who is no admin changed admins:", err)
	}
}

// The pairing table in our migration is the one kit/link reads and writes.
func TestThePairingTableMatchesWhatKitLinkExpects(t *testing.T) {
	s := open(t, testdb.New(t), "inst_A")
	link.AssertSchema(t, s.Pool())
}
