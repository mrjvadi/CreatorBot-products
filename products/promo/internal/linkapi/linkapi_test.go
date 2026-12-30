package linkapi_test

import (
	"context"
	"errors"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/settings"
	"github.com/mrjvadi/products/promo/internal/worldtest"
)

func start(t *testing.T, w *worldtest.World, mod func(*ads.Spec)) ads.Ad {
	t.Helper()
	sp := ads.Spec{ChatID: -100, Title: "News", URL: "https://t.me/news", Target: ads.Target{Kind: ads.TargetAll}}
	if mod != nil {
		mod(&sp)
	}
	sp, err := sp.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	a, err := w.Store.CreateAd(context.Background(), sp, 1)
	if err != nil {
		t.Fatal(err)
	}
	a, err = w.Store.ChangeState(context.Background(), a.ID, a.Version, ads.Resume, time.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func ids(p linkv1.Plan) []int64 {
	var out []int64
	for _, b := range p.Buttons {
		out = append(out, b.ID)
	}
	return out
}

// B2
func TestAPlanWithTheSameRevComesBackUnchangedAndStillExtendsTheDeadline(t *testing.T) {
	w := worldtest.New(t)
	bot := w.AddBot("bot1", "uploader")
	a := start(t, w, nil)
	ctx := context.Background()
	first, err := bot.Plan(ctx, w.Self, 0)
	if err != nil || first.Unchanged || len(first.Buttons) != 1 || first.Buttons[0].ID != int64(a.ID) || first.Rev <= 0 {
		t.Fatal(first, err)
	}
	if err := first.Validate(); err != nil {
		t.Fatal(err)
	}
	again, err := bot.Plan(ctx, w.Self, first.Rev)
	if err != nil || !again.Unchanged || again.Rev != first.Rev || len(again.Buttons) != 0 || again.ValidUntil == 0 {
		t.Fatal(again, err)
	}
	if err := again.Validate(); err != nil {
		t.Fatal(err)
	}
	if stale, _ := bot.Plan(ctx, w.Self, first.Rev+1); stale.Unchanged || len(stale.Buttons) != 1 {
		t.Fatal("another rev must get the whole plan", stale)
	}
}

func TestAPlanIsValidForSevenDaysFromTheAnswer(t *testing.T) {
	w := worldtest.New(t)
	bot := w.AddBot("bot1", "uploader")
	before := time.Now()
	p, err := bot.Plan(context.Background(), w.Self, 0)
	if err != nil {
		t.Fatal(err)
	}
	until := time.UnixMilli(p.ValidUntil)
	if until.Before(before.Add(7*24*time.Hour-time.Second)) || until.After(time.Now().Add(7*24*time.Hour+time.Second)) {
		t.Fatal(until)
	}
}

func TestEachBotGetsOnlyWhatReachesIt(t *testing.T) {
	w := worldtest.New(t)
	ctx := context.Background()
	one, two, three := w.AddBot("bot1", "uploader"), w.AddBot("bot2", "guardian"), w.AddBot("bot3", "uploader")
	tag, err := w.Store.CreateTag(ctx, "vip")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Store.SetBotTags(ctx, two.Self.Address, []int32{tag.ID}); err != nil {
		t.Fatal(err)
	}
	all := start(t, w, nil)
	tagged := start(t, w, func(s *ads.Spec) { s.Target = ads.Target{Kind: ads.TargetTags, Tags: []int32{tag.ID}} })
	chosen := start(t, w, func(s *ads.Spec) { s.Target = ads.Target{Kind: ads.TargetBots, Bots: []string{three.Self.Address}} })

	want := map[*worldtest.Consumer][]int64{one: {int64(all.ID)}, two: {int64(all.ID), int64(tagged.ID)}, three: {int64(all.ID), int64(chosen.ID)}}
	for bot, w2 := range want {
		p, err := bot.Plan(ctx, w.Self, 0)
		if err != nil || len(ids(p)) != len(w2) {
			t.Fatalf("%s: %v %v", bot.Self.Username(), ids(p), err)
		}
		for i := range w2 {
			if ids(p)[i] != w2[i] {
				t.Fatalf("%s: %v", bot.Self.Username(), ids(p))
			}
		}
	}
}

// B6: a pause shows up at the very next pull.
func TestAPausedAdLeavesThePlanAtTheNextPull(t *testing.T) {
	w := worldtest.New(t)
	bot := w.AddBot("bot1", "uploader")
	a := start(t, w, nil)
	ctx := context.Background()
	p1, _ := bot.Plan(ctx, w.Self, 0)
	if _, err := w.Store.ChangeState(ctx, a.ID, a.Version, ads.Pause, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	p2, err := bot.Plan(ctx, w.Self, p1.Rev)
	if err != nil || p2.Unchanged || len(p2.Buttons) != 0 || p2.Rev == p1.Rev {
		t.Fatal(p2, err)
	}
}

func TestTheInviteLinkOfTheBotReachesItsPlan(t *testing.T) {
	w := worldtest.New(t)
	bot := w.AddBot("bot1", "uploader")
	a := start(t, w, nil)
	ctx := context.Background()
	before, _ := bot.Plan(ctx, w.Self, 0)
	if err := w.Store.SaveInvite(ctx, storeInvite(a.ID, bot.Self.Address)); err != nil {
		t.Fatal(err)
	}
	after, _ := bot.Plan(ctx, w.Self, before.Rev)
	if after.Unchanged || after.Buttons[0].URL != "https://t.me/+p1b1" {
		t.Fatal(after)
	}
}

func TestOnlyAPairedBotIsAnswered(t *testing.T) {
	w := worldtest.New(t)
	start(t, w, nil)
	_, err := w.Stranger().Plan(context.Background(), w.Self, 0)
	if !errors.Is(err, link.ErrNoAnswer) {
		t.Fatal("a stranger got an answer:", err)
	}
}

// A change of the owner's cap reaches the bots: it is in the plan and moves the rev.
func TestTheOwnersCapReachesTheBotAndChangesTheRev(t *testing.T) {
	w := worldtest.New(t)
	bot := w.AddBot("bot1", "uploader")
	start(t, w, nil)
	ctx := context.Background()
	first, err := bot.Plan(ctx, w.Self, 0)
	if err != nil || first.MaxButtons != 5 {
		t.Fatal(first, err)
	}
	if err := w.Store.SetSetting(ctx, settings.KeyMaxButtons, "2"); err != nil {
		t.Fatal(err)
	}
	second, err := bot.Plan(ctx, w.Self, first.Rev)
	if err != nil || second.Unchanged || second.MaxButtons != 2 || len(second.Buttons) != 1 {
		t.Fatal(second, err)
	}
	if err := w.Store.SetSetting(ctx, settings.KeyMaxButtons, "0"); err != nil {
		t.Fatal(err)
	}
	none, err := bot.Plan(ctx, w.Self, second.Rev)
	if err != nil || none.Unchanged || len(none.Buttons) != 0 {
		t.Fatal(none, err)
	}
}
