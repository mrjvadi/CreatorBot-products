package store_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/testdb"
)

const (
	botA = "aaaaaaaaaaaaaaaaaaaaaaaaaa"
	botB = "bbbbbbbbbbbbbbbbbbbbbbbbbb"
)

var t0 = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

func open(t *testing.T, db testdb.DB, inst string) *store.Store {
	t.Helper()
	s, err := store.Open(context.Background(), db.AppDSN, inst)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func newAd(t *testing.T, s *store.Store, mod func(*ads.Spec)) ads.Ad {
	t.Helper()
	sp := ads.Spec{ChatID: -100, Title: "News", URL: "https://t.me/news", Target: ads.Target{Kind: ads.TargetAll},
		Windows: []linkv1.Window{{Days: 0x7f, From: 1200, To: 120}}}
	if mod != nil {
		mod(&sp)
	}
	sp, err := sp.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateAd(context.Background(), sp, 1)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestAnAdRoundTripsWithItsWindowsAndTargets(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	tag, err := s.CreateTag(ctx, "vip")
	if err != nil {
		t.Fatal(err)
	}
	a := newAd(t, s, func(sp *ads.Spec) {
		sp.Target = ads.Target{Kind: ads.TargetTags, Tags: []int32{tag.ID}}
		sp.Priority, sp.StopAfterJoins, sp.EndsMs = 7, 50, t0.UnixMilli()+1000
	})
	got, err := s.Ad(ctx, a.ID)
	if err != nil || got.State != ads.Draft || got.Version != 1 || got.Target.Kind != ads.TargetTags || len(got.Target.Tags) != 1 ||
		got.Target.Tags[0] != tag.ID || len(got.Windows) != 1 || got.Windows[0].From != 1200 || got.Priority != 7 || got.StopAfterJoins != 50 {
		t.Fatal(got, err)
	}
	if list, err := s.Ads(ctx, ads.Draft); err != nil || len(list) != 1 || len(list[0].Target.Tags) != 1 {
		t.Fatal(list, err)
	}
	if list, _ := s.Ads(ctx, ads.Active); len(list) != 0 {
		t.Fatal("a draft listed as active")
	}
}

func TestAnAdTargetingAMissingTagIsRefused(t *testing.T) {
	s := open(t, testdb.New(t), "inst_A")
	sp, _ := ads.Spec{ChatID: -1, Title: "x", URL: "https://t.me/x", Target: ads.Target{Kind: ads.TargetTags, Tags: []int32{999}}}.Normalize()
	if _, err := s.CreateAd(context.Background(), sp, 1); !errors.Is(err, store.ErrInvalid) {
		t.Fatal(err)
	}
	if list, _ := s.Ads(context.Background()); len(list) != 0 {
		t.Fatal("a refused ad was kept")
	}
}

// B7: two editors read version 1; one save wins, the other is told.
func TestTheSecondEditorOfTheSameVersionIsRefused(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	a := newAd(t, s, nil)
	edit := a.Spec
	edit.Title = "Changed"
	if _, err := s.UpdateAd(ctx, a.ID, 1, edit); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateAd(ctx, a.ID, 1, edit); !errors.Is(err, store.ErrStale) {
		t.Fatal("second save of version 1 went through:", err)
	}
	if _, err := s.ChangeState(ctx, a.ID, 1, ads.Resume, t0.UnixMilli()); !errors.Is(err, store.ErrStale) {
		t.Fatal("a state change on an old version went through:", err)
	}
	if got, _ := s.Ad(ctx, a.ID); got.Version != 2 || got.Title != "Changed" {
		t.Fatal(got.Version, got.Title)
	}
}

func TestTwoEditorsRacingExactlyOneWins(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	a := newAd(t, s, nil)
	var won, stale atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			edit := a.Spec
			edit.Priority = i
			switch _, err := s.UpdateAd(ctx, a.ID, 1, edit); {
			case err == nil:
				won.Add(1)
			case errors.Is(err, store.ErrStale):
				stale.Add(1)
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if won.Load() != 1 || stale.Load() != 7 {
		t.Fatal(won.Load(), stale.Load())
	}
}

func TestAnEndedAdCannotBeEditedOrEndedAgain(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	a := newAd(t, s, nil)
	ended, err := s.ChangeState(ctx, a.ID, 1, ads.End, t0.UnixMilli())
	if err != nil || ended.State != ads.Ended || ended.EndedReason != ads.EndManual {
		t.Fatal(ended, err)
	}
	if _, err := s.UpdateAd(ctx, a.ID, ended.Version, a.Spec); !errors.Is(err, store.ErrEnded) {
		t.Fatal(err)
	}
	if _, err := s.ChangeState(ctx, a.ID, ended.Version, ads.Resume, t0.UnixMilli()); !errors.Is(err, ads.ErrBadTransition) {
		t.Fatal(err)
	}
	if _, err := s.Ad(ctx, 99999); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestOnlyDraftAndEndedAdsAreDeleted(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	a := newAd(t, s, nil)
	run, _ := s.ChangeState(ctx, a.ID, 1, ads.Resume, t0.UnixMilli())
	if err := s.DeleteAd(ctx, a.ID); !errors.Is(err, store.ErrInvalid) {
		t.Fatal("a running ad was deleted:", err)
	}
	if _, err := s.ChangeState(ctx, a.ID, run.Version, ads.End, t0.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAd(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAd(ctx, a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestExpiredAdsEndOnceWhateverTheCallers(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	old := newAd(t, s, func(sp *ads.Spec) { sp.EndsMs = t0.UnixMilli() + 10 })
	live := newAd(t, s, nil)
	for _, a := range []ads.Ad{old, live} {
		if _, err := s.ChangeState(ctx, a.ID, 1, ads.Resume, t0.UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	var total atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids, err := s.EndExpired(ctx, t0.UnixMilli()+20)
			if err != nil {
				t.Error(err)
			}
			total.Add(int32(len(ids)))
		}()
	}
	wg.Wait()
	got, _ := s.Ad(ctx, old.ID)
	if total.Load() != 1 || got.State != ads.Ended || got.EndedReason != ads.EndDate {
		t.Fatal(total.Load(), got.State, got.EndedReason)
	}
	if l, _ := s.Ad(ctx, live.ID); l.State != ads.Active {
		t.Fatal("an ad without an end date ended")
	}
}

// B5: the cap ends the ad once, however many pollers see it reached.
func TestStopAfterJoinsEndsTheAdExactlyOnceUnderConcurrentPollers(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	a := newAd(t, s, func(sp *ads.Spec) { sp.StopAfterJoins = 10 })
	if _, err := s.ChangeState(ctx, a.ID, 1, ads.Resume, t0.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveInvite(ctx, store.Invite{Ad: a.ID, Bot: botA, Name: "p1b1", URL: "https://t.me/+x"}); err != nil {
		t.Fatal(err)
	}
	if ended, _ := s.EndIfJoinsReached(ctx, a.ID); ended {
		t.Fatal("ended with no joins")
	}
	if err := s.SetJoins(ctx, "p1b1", "2026-12-12", 9, 0); err != nil {
		t.Fatal(err)
	}
	if ended, _ := s.EndIfJoinsReached(ctx, a.ID); ended {
		t.Fatal("ended one short of the cap")
	}
	if err := s.SetJoins(ctx, "p1b1", "2026-12-12", 10, 0); err != nil {
		t.Fatal(err)
	}
	var ends atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ended, err := s.EndIfJoinsReached(ctx, a.ID); err != nil {
				t.Error(err)
			} else if ended {
				ends.Add(1)
			}
		}()
	}
	wg.Wait()
	got, _ := s.Ad(ctx, a.ID)
	if ends.Load() != 1 || got.State != ads.Ended || got.EndedReason != ads.EndJoins {
		t.Fatal(ends.Load(), got.State, got.EndedReason)
	}
}

func TestAnInviteIsKeptOnceAndAskingAgainChangesNothing(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	a := newAd(t, s, nil)
	first := store.Invite{Ad: a.ID, Bot: botA, Name: "p1b1", URL: "https://t.me/+first"}
	if err := s.SaveInvite(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveInvite(ctx, store.Invite{Ad: a.ID, Bot: botA, Name: "p1b1", URL: "https://t.me/+second"}); err != nil {
		t.Fatal(err)
	}
	list, _ := s.Invites(ctx)
	if len(list) != 1 || list[0].URL != first.URL {
		t.Fatal(list)
	}
	m, _ := s.InviteMap(ctx)
	if m[ads.InviteKey{Ad: a.ID, Bot: botA}] != first.URL {
		t.Fatal(m)
	}
}

func TestJoinCountsAreAbsoluteSoPollingAgainChangesNothing(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	a := newAd(t, s, nil)
	_ = s.SaveInvite(ctx, store.Invite{Ad: a.ID, Bot: botA, Name: "p1b1", URL: "https://t.me/+x"})
	for _, n := range []int{3, 3, 5} {
		if err := s.SetJoins(ctx, "p1b1", "2026-12-12", n, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetJoins(ctx, "unknown_name", "2026-12-12", 9, 0); err != nil {
		t.Fatal(err)
	}
	tot, _ := s.AdJoinTotals(ctx)
	rows, _ := s.JoinSeries(ctx, 7, t0)
	if tot[a.ID] != 5 || len(rows) != 1 || rows[0].Joined != 5 || rows[0].Day != "2026-12-12" || rows[0].Bot != botA {
		t.Fatal(tot, rows)
	}
}

func TestABotKeepsItsShortNumberUnderConcurrentFirstUse(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	nums := make(chan int32, 16)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := s.BotNum(ctx, botA)
			if err != nil {
				t.Error(err)
			}
			nums <- n
		}()
	}
	wg.Wait()
	close(nums)
	first := int32(0)
	for n := range nums {
		if first == 0 {
			first = n
		}
		if n != first || n == 0 {
			t.Fatal("two numbers for one bot", n, first)
		}
	}
	if other, _ := s.BotNum(ctx, botB); other == first {
		t.Fatal("two bots share a number")
	}
}

func TestTagsAreUniqueIgnoringCaseAndLeaveWhenDeleted(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	vip, err := s.CreateTag(ctx, " VIP ")
	if err != nil || vip.Name != "VIP" {
		t.Fatal(vip, err)
	}
	if _, err := s.CreateTag(ctx, "vip"); !errors.Is(err, store.ErrConflict) {
		t.Fatal(err)
	}
	if _, err := s.CreateTag(ctx, ""); !errors.Is(err, store.ErrInvalid) {
		t.Fatal(err)
	}
	if err := s.SetBotTags(ctx, botA, []int32{vip.ID}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetBotTags(ctx, botA, []int32{vip.ID, 999}); !errors.Is(err, store.ErrInvalid) {
		t.Fatal("a missing tag was assigned:", err)
	}
	if m, _ := s.BotTags(ctx); len(m[botA]) != 1 {
		t.Fatal("a refused assignment changed the tags", m)
	}
	a := newAd(t, s, func(sp *ads.Spec) { sp.Target = ads.Target{Kind: ads.TargetTags, Tags: []int32{vip.ID}} })
	if err := s.DeleteTag(ctx, vip.ID); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.BotTags(ctx); len(m) != 0 {
		t.Fatal(m)
	}
	if got, _ := s.Ad(ctx, a.ID); len(got.Target.Tags) != 0 {
		t.Fatal(got.Target)
	}
	if err := s.DeleteTag(ctx, vip.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestOwnersAreTheOnesToTell(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	_ = s.EnsureOwner(ctx, 1)
	_, _ = s.ChangeAdmin(ctx, 1, 2, &admin.Perms{Ads: true})
	if ids, err := s.OwnerIDs(ctx); err != nil || len(ids) != 1 || ids[0] != 1 {
		t.Fatal(ids, err)
	}
}
