package attribution_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/attribution"
	"github.com/mrjvadi/products/promo/internal/worldtest"
)

type notes struct {
	mu   sync.Mutex
	sent map[int64][]string
}

func (n *notes) Notify(_ context.Context, user int64, text string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.sent == nil {
		n.sent = map[int64][]string{}
	}
	n.sent[user] = append(n.sent[user], text)
}

func (n *notes) to(user int64) []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.sent[user]
}

type rig struct {
	w    *worldtest.World
	svc  *attribution.Service
	tell *notes
}

func setup(t *testing.T) *rig {
	t.Helper()
	w := worldtest.New(t)
	tell := &notes{}
	svc := attribution.New(w.Store, w.Peers, w.Fleet, tell, time.Now, worldtest.Quiet())
	if err := w.Store.EnsureOwner(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	return &rig{w, svc, tell}
}

func (r *rig) run(mod func(*ads.Spec)) ads.Ad {
	r.w.T.Helper()
	sp := ads.Spec{ChatID: -100, Title: "News", URL: "https://t.me/news", Target: ads.Target{Kind: ads.TargetAll}}
	if mod != nil {
		mod(&sp)
	}
	sp, err := sp.Normalize()
	if err != nil {
		r.w.T.Fatal(err)
	}
	a, err := r.w.Store.CreateAd(context.Background(), sp, 1)
	if err != nil {
		r.w.T.Fatal(err)
	}
	a, err = r.w.Store.ChangeState(context.Background(), a.ID, a.Version, ads.Resume, time.Now().UnixMilli())
	if err != nil {
		r.w.T.Fatal(err)
	}
	return a
}

var covered = linkv1.Channel{ChatID: -100, Title: "News", URL: "https://t.me/news", OK: true}

// B4
func TestACoveredChannelGetsOneNamedLinkPerBotAndAskingAgainMakesNoMore(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.w.Member.SetChannels(covered)
	b1, b2 := r.w.AddBot("bot1", "uploader"), r.w.AddBot("bot2", "guardian")
	a := r.run(nil)
	if n, err := r.svc.EnsureInvites(ctx); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if n, err := r.svc.EnsureInvites(ctx); err != nil || n != 0 {
		t.Fatal("a second pass made links again:", n, err)
	}
	if r.w.Member.InviteCalls() != 2 {
		t.Fatal("the ممبر was asked", r.w.Member.InviteCalls())
	}
	inv, _ := r.w.Store.Invites(ctx)
	if len(inv) != 2 || inv[0].URL == inv[1].URL {
		t.Fatal(inv)
	}
	for _, i := range inv {
		if !strings.HasPrefix(i.Name, "p") || r.w.Member.Asked(i.Name) != 1 || i.Ad != a.ID {
			t.Fatal(i)
		}
	}
	p, _ := b1.Plan(ctx, r.w.Self, 0)
	q, _ := b2.Plan(ctx, r.w.Self, 0)
	if p.Buttons[0].URL == q.Buttons[0].URL || !strings.HasPrefix(p.Buttons[0].URL, "https://t.me/+p") {
		t.Fatal(p.Buttons[0].URL, q.Buttons[0].URL)
	}
}

func TestTheSameLinkNameAskedTwiceGivesTheSameLink(t *testing.T) {
	r := setup(t)
	r.w.Member.SetChannels(covered)
	addr, ok := r.w.Peers.Cover(context.Background(), -100)
	if !ok {
		t.Fatal("not covered")
	}
	a, err := r.w.Peers.Invite(context.Background(), addr, -100, "p1b1")
	b, err2 := r.w.Peers.Invite(context.Background(), addr, -100, "p1b1")
	if err != nil || err2 != nil || a != b {
		t.Fatal(a, b, err, err2)
	}
}

func TestAnUncoveredOrTypedChannelKeepsThePlainLinkAndAsksNobody(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.w.Member.SetChannels(linkv1.Channel{ChatID: -999, Title: "Other", URL: "https://t.me/o", OK: true},
		linkv1.Channel{ChatID: -100, Title: "Lost", URL: "https://t.me/news", OK: false})
	bot := r.w.AddBot("bot1", "uploader")
	r.run(nil) // -100 is not healthy at the ممبر
	r.run(func(s *ads.Spec) { s.ChatID, s.URL = 0, "https://t.me/plain" })
	if n, err := r.svc.EnsureInvites(ctx); err != nil || n != 0 || r.w.Member.InviteCalls() != 0 {
		t.Fatal(n, err, r.w.Member.InviteCalls())
	}
	p, _ := bot.Plan(ctx, r.w.Self, 0)
	if len(p.Buttons) != 2 || p.Buttons[0].URL != "https://t.me/news" || p.Buttons[1].URL != "https://t.me/plain" {
		t.Fatal(p.Buttons)
	}
}

func TestOnlyBotsTheAdReachesGetALink(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.w.Member.SetChannels(covered)
	b1 := r.w.AddBot("bot1", "uploader")
	r.w.AddBot("bot2", "uploader")
	r.run(func(s *ads.Spec) { s.Target = ads.Target{Kind: ads.TargetBots, Bots: []string{b1.Self.Address}} })
	if n, _ := r.svc.EnsureInvites(ctx); n != 1 {
		t.Fatal(n)
	}
	if inv, _ := r.w.Store.Invites(ctx); inv[0].Bot != b1.Self.Address {
		t.Fatal(inv)
	}
}

func TestAMemberThatIsDownDelaysTheLinksButNeverBreaksTheAds(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.w.Member.SetChannels(covered)
	bot := r.w.AddBot("bot1", "uploader")
	r.run(nil)
	r.w.Member.Down = true
	if n, err := r.svc.EnsureInvites(ctx); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if p, _ := bot.Plan(ctx, r.w.Self, 0); len(p.Buttons) != 1 || p.Buttons[0].URL != "https://t.me/news" {
		t.Fatal("the plan must still carry the plain link", p.Buttons)
	}
	r.w.Member.Down = false
	if n, _ := r.svc.EnsureInvites(ctx); n != 1 {
		t.Fatal("the link was not made once the ممبر was back", n)
	}
}

// B5
func TestReachingTheJoinCapEndsTheAdOnceAndTellsTheOwnerOnceEvenWithManyPollers(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.w.Member.SetChannels(covered)
	r.w.AddBot("bot1", "uploader")
	a := r.run(func(s *ads.Spec) { s.StopAfterJoins = 5 })
	if _, err := r.svc.EnsureInvites(ctx); err != nil {
		t.Fatal(err)
	}
	inv, _ := r.w.Store.Invites(ctx)
	r.w.Member.SetJoins(inv[0].Name, 4)
	if err := r.svc.PollStats(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.w.Store.Ad(ctx, a.ID); got.State != ads.Active || len(r.tell.to(7)) != 0 {
		t.Fatal("ended one short of the cap")
	}
	r.w.Member.SetJoins(inv[0].Name, 5)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.svc.PollStats(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	got, _ := r.w.Store.Ad(ctx, a.ID)
	if got.State != ads.Ended || got.EndedReason != ads.EndJoins {
		t.Fatal(got.State, got.EndedReason)
	}
	if msgs := r.tell.to(7); len(msgs) != 1 || !strings.Contains(msgs[0], "News") || !strings.Contains(msgs[0], "n:5") {
		t.Fatal(msgs)
	}
	if n, _ := r.svc.EnsureInvites(ctx); n != 0 {
		t.Fatal("links made for an ended ad")
	}
}

func TestJoinsAreStoredPerDayAdAndBotAndPollingAgainChangesNothing(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.w.Member.SetChannels(covered)
	r.w.AddBot("bot1", "uploader")
	a := r.run(nil)
	_, _ = r.svc.EnsureInvites(ctx)
	inv, _ := r.w.Store.Invites(ctx)
	r.w.Member.SetJoins(inv[0].Name, 3)
	for i := 0; i < 3; i++ {
		if err := r.svc.PollStats(ctx); err != nil {
			t.Fatal(err)
		}
	}
	tot, _ := r.w.Store.AdJoinTotals(ctx)
	rows, _ := r.w.Store.JoinSeries(ctx, 7, time.Now())
	if tot[a.ID] != 3 || len(rows) != 1 {
		t.Fatal(tot, rows)
	}
}

func TestAMemberThatCannotCountDoesNotLoseWhatIsAlreadyStored(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.w.Member.SetChannels(covered)
	r.w.AddBot("bot1", "uploader")
	a := r.run(nil)
	_, _ = r.svc.EnsureInvites(ctx)
	inv, _ := r.w.Store.Invites(ctx)
	r.w.Member.SetJoins(inv[0].Name, 2)
	_ = r.svc.PollStats(ctx)
	r.w.Member.Down = true
	if err := r.svc.PollStats(ctx); err == nil {
		t.Fatal("the failure was swallowed")
	}
	if tot, _ := r.w.Store.AdJoinTotals(ctx); tot[a.ID] != 2 {
		t.Fatal(tot)
	}
}

func TestAnAdPastItsEndDateEndsByDate(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	// Far enough for the ad to be saved on a loaded machine.
	ends := time.Now().Add(5 * time.Second)
	a := r.run(func(s *ads.Spec) { s.EndsMs = ends.UnixMilli() })
	time.Sleep(time.Until(ends) + 100*time.Millisecond)
	if err := r.svc.EndExpired(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.w.Store.Ad(ctx, a.ID); got.State != ads.Ended || got.EndedReason != ads.EndDate {
		t.Fatal(got.State, got.EndedReason)
	}
}
