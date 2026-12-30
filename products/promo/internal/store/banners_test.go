package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/channels"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/jobs"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/testdb"
)

var allRights = channels.Rights{InviteUsers: true, PostMessages: true, EditMessages: true, DeleteMessage: true}

func addChannel(t *testing.T, s *store.Store, chat int64, ok bool) {
	t.Helper()
	o := channels.Observation{ChatID: chat, Title: "News", OK: ok, IsAdmin: true, Rights: allRights, By: 1, At: t0}
	if !ok {
		o.Reason, o.Rights = channels.ReasonNoPostRight, channels.Rights{}
	}
	if _, err := s.Registry().Observe(context.Background(), o); err != nil {
		t.Fatal(err)
	}
}

func addBanner(t *testing.T, s *store.Store, name string, replies ...int) store.Banner {
	t.Helper()
	sp := banner.Spec{Name: name}
	for i, m := range replies {
		sp.Replies = append(sp.Replies, banner.ReplySpec{Message: int64(50 + i), Minutes: m})
	}
	b, err := s.CreateBanner(context.Background(), 7, 40, sp, 1)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func addCampaign(t *testing.T, s *store.Store, bs []int32, chats []int64) store.Campaign {
	t.Helper()
	c, err := s.CreateCampaign(context.Background(), banner.CampaignSpec{Name: "c", IntervalMinutes: 30, Banners: bs, Chats: chats,
		Windows: []linkv1.Window{{Days: 0x7f, From: 0, To: 0}}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestEveryBannerTableIsIsolatedBetweenTwoTenants(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	a, b := open(t, db, "inst_A"), open(t, db, "inst_B")

	addChannel(t, a, -100, true)
	tag, _ := a.CreateChannelTag(ctx, "news", 0)
	_ = a.SetChannelTags(ctx, -100, []int32{tag.ID})
	_ = a.SetPostButtons(ctx, -100, store.PostButtons{Enabled: true, Rows: [][]banner.Button{{{Text: "x", URL: "https://x.y"}}}})
	bn := addBanner(t, a, "one", 5)
	cp := addCampaign(t, a, []int32{bn.ID}, []int64{-100})
	ok, err := a.Reserve(ctx, jobs.NewReservation{Campaign: cp.ID, Banner: bn.ID, Chat: -100, At: t0, End: t0.Add(time.Hour), Next: t0.Add(time.Hour),
		Jobs: []jobs.NewJob{{Kind: jobs.Send, Chat: -100, RunAt: t0, Key: "k1"}}})
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	_, _ = a.CreateTemplate(ctx, "banner", "t", []byte(`{}`), 1)

	// channels, channel_tags, channel_tag_links, post_buttons
	if cs, _ := b.Channels(ctx); len(cs) != 0 {
		t.Fatal("B sees A's channels")
	}
	if _, err := b.Channel(ctx, -100); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B reads A's channel", err)
	}
	if ts, _ := b.ChannelTags(ctx); len(ts) != 0 {
		t.Fatal("B sees A's channel tags")
	}
	if err := b.DeleteChannelTag(ctx, tag.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B deleted A's tag", err)
	}
	if err := b.SetChannelTags(ctx, -100, []int32{tag.ID}); err == nil {
		t.Fatal("B tagged a channel it does not have")
	}
	if p, _ := b.PostButtons(ctx, -100); p.Enabled || len(p.Rows) != 0 {
		t.Fatal("B sees A's post buttons")
	}
	// banners, banner_replies
	if _, err := b.Banner(ctx, bn.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B reads A's banner", err)
	}
	if l, _ := b.Banners(ctx); len(l) != 0 {
		t.Fatal("B lists A's banners")
	}
	if _, err := b.UpdateBanner(ctx, bn.ID, 1, banner.Spec{Name: "x"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B changed A's banner", err)
	}
	if err := b.DeleteBanner(ctx, bn.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B deleted A's banner", err)
	}
	// campaigns, campaign_banners, campaign_targets
	if _, err := b.Campaign(ctx, cp.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B reads A's campaign", err)
	}
	if l, _ := b.Campaigns(ctx); len(l) != 0 {
		t.Fatal("B lists A's campaigns")
	}
	if _, err := b.ChangeCampaignState(ctx, cp.ID, 1, banner.Resume); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B started A's campaign", err)
	}
	// reservations, jobs
	if open, _ := b.OpenReservations(ctx); len(open) != 0 {
		t.Fatal("B sees A's reservations")
	}
	if js, _ := b.Claim(ctx, t0.Add(time.Hour), time.Minute, 10); len(js) != 0 {
		t.Fatal("B claimed A's jobs")
	}
	if n, _ := b.JobCounts(ctx); len(n) != 0 {
		t.Fatal("B counts A's jobs")
	}
	// templates
	if l, _ := b.Templates(ctx); len(l) != 0 {
		t.Fatal("B sees A's templates")
	}
	// A still has all of it, and the same names in B are separate rows.
	if js, _ := a.Claim(ctx, t0.Add(time.Hour), time.Minute, 10); len(js) != 1 {
		t.Fatal("A lost its job")
	}
	if _, err := b.CreateChannelTag(ctx, "news", 0); err != nil {
		t.Fatal(err)
	}
}

func TestTwoWorkersNeverClaimTheSameJob(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := open(t, db, "inst_A")
	addChannel(t, s, -100, true)
	bn := addBanner(t, s, "one")
	cp := addCampaign(t, s, []int32{bn.ID}, []int64{-100})
	var js []jobs.NewJob
	for i := 0; i < 40; i++ {
		js = append(js, jobs.NewJob{Kind: jobs.Delete, Chat: -100, Arg: int64(i + 1), RunAt: t0, Key: "k" + string(rune('A'+i/26)) + string(rune('a'+i%26))})
	}
	if _, err := s.Reserve(ctx, jobs.NewReservation{Campaign: cp.ID, Banner: bn.ID, Chat: -100, At: t0, End: t0, Next: t0, Jobs: js}); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	seen := map[int64]int{}
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				got, err := s.Claim(ctx, t0, time.Minute, 3)
				if err != nil || len(got) == 0 {
					return
				}
				mu.Lock()
				for _, j := range got {
					seen[j.ID]++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(seen) != 40 {
		t.Fatalf("claimed %d of 40", len(seen))
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("job %d went to %d workers", id, n)
		}
	}
}

func TestAnExpiredLeaseIsClaimedAgainAndACompletedJobNever(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	addChannel(t, s, -100, true)
	if err := s.Enqueue(ctx, jobs.NewJob{Kind: jobs.Delete, Chat: -100, Arg: 1, RunAt: t0, Key: "a"},
		jobs.NewJob{Kind: jobs.Delete, Chat: -100, Arg: 2, RunAt: t0, Key: "b"}); err != nil {
		t.Fatal(err)
	}
	first, _ := s.Claim(ctx, t0, time.Minute, 10)
	if len(first) != 2 || first[0].Attempts != 1 {
		t.Fatal(first)
	}
	if again, _ := s.Claim(ctx, t0.Add(30*time.Second), time.Minute, 10); len(again) != 0 {
		t.Fatal("a job under lease was handed out again")
	}
	if err := s.Complete(ctx, first[0].ID); err != nil {
		t.Fatal(err)
	}
	later, _ := s.Claim(ctx, t0.Add(2*time.Minute), time.Minute, 10)
	if len(later) != 1 || later[0].ID != first[1].ID || later[0].Attempts != 2 {
		t.Fatal("the lease of the unfinished job should have expired:", later)
	}
}

func TestRetryDeferAndFailMoveAJobWithoutLosingIt(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	_ = s.Enqueue(ctx, jobs.NewJob{Kind: jobs.Delete, Chat: -100, Arg: 1, RunAt: t0, Key: "a"})
	j, _ := s.Claim(ctx, t0, time.Minute, 1)
	_ = s.Retry(ctx, j[0].ID, t0.Add(time.Minute), "boom")
	if got, _ := s.Claim(ctx, t0.Add(30*time.Second), time.Minute, 1); len(got) != 0 {
		t.Fatal("ran before its retry time")
	}
	j, _ = s.Claim(ctx, t0.Add(time.Minute), time.Minute, 1)
	if len(j) != 1 || j[0].Attempts != 2 {
		t.Fatal(j)
	}
	_ = s.Defer(ctx, j[0].ID, t0.Add(2*time.Minute))
	j, _ = s.Claim(ctx, t0.Add(2*time.Minute), time.Minute, 1)
	if len(j) != 1 || j[0].Attempts != 2 {
		t.Fatal("a deferral must not use an attempt", j)
	}
	_ = s.Fail(ctx, j[0].ID, "no")
	if got, _ := s.Claim(ctx, t0.Add(time.Hour), time.Minute, 1); len(got) != 0 {
		t.Fatal("a failed job came back")
	}
}

func TestPlanningTheSameSendTwiceMakesOneSendAndOneSetOfJobs(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	addChannel(t, s, -100, true)
	bn := addBanner(t, s, "one")
	cp := addCampaign(t, s, []int32{bn.ID}, []int64{-100})
	r := jobs.NewReservation{Campaign: cp.ID, Banner: bn.ID, Chat: -100, At: t0, End: t0.Add(time.Hour), Next: t0.Add(time.Hour),
		Jobs: []jobs.NewJob{{Kind: jobs.Send, Chat: -100, RunAt: t0, Key: "s"}, {Kind: jobs.EndCycle, Chat: -100, RunAt: t0.Add(time.Hour), Key: "e"}}}
	first, _ := s.Reserve(ctx, r)
	second, _ := s.Reserve(ctx, r)
	if !first || second {
		t.Fatal(first, second)
	}
	if n, _ := s.JobCounts(ctx); n["pending"] != 2 {
		t.Fatal(n)
	}
	open, _ := s.OpenReservations(ctx)
	if len(open) != 1 {
		t.Fatal(open)
	}
	// a cancelled send of the same slot is planned again, jobs included
	_ = s.CancelReservations(ctx, []int64{open[0].ID})
	if n, _ := s.JobCounts(ctx); n["cancelled"] != 2 {
		t.Fatal(n)
	}
	if again, _ := s.Reserve(ctx, r); !again {
		t.Fatal("a cancelled slot was not planned again")
	}
	if n, _ := s.JobCounts(ctx); n["pending"] != 2 {
		t.Fatal(n)
	}
}

func TestACampaignEditCancelsWhatWasPlannedAndAStaleEditIsRefused(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	addChannel(t, s, -100, true)
	bn := addBanner(t, s, "one")
	cp := addCampaign(t, s, []int32{bn.ID}, []int64{-100})
	cp, err := s.ChangeCampaignState(ctx, cp.ID, cp.Version, banner.Resume)
	if err != nil || cp.State != banner.Running {
		t.Fatal(cp, err)
	}
	_, _ = s.Reserve(ctx, jobs.NewReservation{Campaign: cp.ID, Banner: bn.ID, Chat: -100, At: t0, End: t0, Next: t0,
		Jobs: []jobs.NewJob{{Kind: jobs.Send, Chat: -100, RunAt: t0, Key: "s"}}})
	spec := banner.CampaignSpec{Name: "renamed", IntervalMinutes: 15, Banners: []int32{bn.ID}, Chats: []int64{-100}}
	upd, err := s.UpdateCampaign(ctx, cp.ID, cp.Version, spec)
	if err != nil || upd.Name != "renamed" || upd.Interval != 15*time.Minute || upd.Version != cp.Version+1 {
		t.Fatal(upd, err)
	}
	if open, _ := s.OpenReservations(ctx); len(open) != 0 {
		t.Fatal("the send planned from the old settings survived the edit")
	}
	if _, err := s.UpdateCampaign(ctx, cp.ID, cp.Version, spec); !errors.Is(err, store.ErrStale) {
		t.Fatal("two editors:", err)
	}
	ended, err := s.ChangeCampaignState(ctx, cp.ID, upd.Version, banner.End)
	if err != nil || ended.State != banner.Ended || ended.EndedReason != banner.ByHand {
		t.Fatal(ended, err)
	}
	if _, err := s.UpdateCampaign(ctx, cp.ID, ended.Version, spec); !errors.Is(err, store.ErrEnded) {
		t.Fatal(err)
	}
	if _, err := s.ChangeCampaignState(ctx, cp.ID, ended.Version, banner.Resume); !errors.Is(err, banner.ErrBadTransition) {
		t.Fatal(err)
	}
}

func TestACutClosesALiveSendAndStopsItsReplies(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	addChannel(t, s, -100, true)
	bn := addBanner(t, s, "one", 5, 5)
	cp := addCampaign(t, s, []int32{bn.ID}, []int64{-100})
	_, _ = s.Reserve(ctx, jobs.NewReservation{Campaign: cp.ID, Banner: bn.ID, Chat: -100, At: t0, End: t0.Add(time.Hour), Next: t0,
		Jobs: []jobs.NewJob{{Kind: jobs.Reply, Chat: -100, Arg: 1, RunAt: t0.Add(5 * time.Minute), Key: "r1"}}})
	open, _ := s.OpenReservations(ctx)
	err := s.WithReservation(ctx, open[0].ID, func(ctx context.Context, l jobs.Locked) error {
		return l.Save(ctx, jobs.Progress{State: jobs.Live, Main: 9, ReplyIndex: 0, Live: []int64{9, 10}, NewPosted: []int64{9, 10}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CutReservations(ctx, []int64{open[0].ID}, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.CutReservations(ctx, []int64{open[0].ID}, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Claim(ctx, t0.Add(time.Hour), time.Minute, 10)
	if len(got) != 1 || got[0].Kind != jobs.EndCycle || got[0].Arg != jobs.CloseCut {
		t.Fatal("one cut job and no reply expected:", got)
	}
	if own, _ := s.OwnsPost(ctx, -100, 10); !own {
		t.Fatal("a reply the bot made is not recognised as its own")
	}
	if own, _ := s.OwnsPost(ctx, -100, 11); own {
		t.Fatal("someone else's post is recognised as the bot's")
	}
}

func TestLosingAChannelStopsItsWorkButNotAnotherChannels(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	addChannel(t, s, -100, true)
	addChannel(t, s, -200, true)
	bn := addBanner(t, s, "one")
	cp := addCampaign(t, s, []int32{bn.ID}, []int64{-100, -200})
	for _, chat := range []int64{-100, -200} {
		_, _ = s.Reserve(ctx, jobs.NewReservation{Campaign: cp.ID, Banner: bn.ID, Chat: chat, At: t0, End: t0, Next: t0,
			Jobs: []jobs.NewJob{{Kind: jobs.Send, Chat: chat, RunAt: t0, Key: fmt.Sprint("s", chat)}}})
	}
	if err := s.CancelChannelWork(ctx, -100); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Claim(ctx, t0, time.Minute, 10)
	if len(got) != 1 || got[0].Chat != -200 {
		t.Fatal(got)
	}
	if open, _ := s.OpenReservations(ctx); len(open) != 1 || open[0].Chat != -200 {
		t.Fatal(open)
	}
}

func TestTheChannelTagTreeRefusesACycleAndKeepsChildrenWhenAParentGoes(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	root, _ := s.CreateChannelTag(ctx, "root", 0)
	child, _ := s.CreateChannelTag(ctx, "child", root.ID)
	grand, _ := s.CreateChannelTag(ctx, "grand", child.ID)
	if _, err := s.UpdateChannelTag(ctx, root.ID, "root", grand.ID); !errors.Is(err, store.ErrInvalid) {
		t.Fatal("a tag moved under its own descendant:", err)
	}
	if _, err := s.CreateChannelTag(ctx, "ROOT", 0); !errors.Is(err, store.ErrConflict) {
		t.Fatal(err)
	}
	if err := s.DeleteChannelTag(ctx, child.ID); err != nil {
		t.Fatal(err)
	}
	ts, _ := s.ChannelTags(ctx)
	for _, tg := range ts {
		if tg.ID == grand.ID && tg.Parent != 0 {
			t.Fatal("the grandchild should have moved to the root", tg)
		}
	}
}

func TestBannerEditsKeepTheOrderOfRepliesAndRefuseAStaleSave(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	b := addBanner(t, s, "one", 5, 10, 15)
	got, err := s.UpdateBanner(ctx, b.ID, b.Version, banner.Spec{Name: "two", KeepAsLast: true,
		Replies: []banner.ReplySpec{{Message: 52, Minutes: 15}, {Message: 50, Minutes: 5}}})
	if err != nil || got.Name != "two" || !got.KeepAsLast || len(got.Replies) != 2 || got.Replies[0].Message != 52 {
		t.Fatal(got, err)
	}
	if _, err := s.UpdateBanner(ctx, b.ID, b.Version, banner.Spec{Name: "late"}); !errors.Is(err, store.ErrStale) {
		t.Fatal(err)
	}
	more, err := s.AddReply(ctx, b.ID, 99, 7, banner.Content{})
	if err != nil || len(more.Replies) != 3 || more.Replies[2].Message != 99 {
		t.Fatal(more, err)
	}
	if _, err := s.CreateBanner(ctx, 7, 40, banner.Spec{Name: "x", Buttons: [][]banner.Button{{{Text: "a", URL: "http://x"}}}}, 1); err == nil {
		t.Fatal("a plain http button was accepted")
	}
}
