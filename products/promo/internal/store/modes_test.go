package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/testdb"
)

func TestHowABannerStaysAndRepeatsAndItsPostTextRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	main := banner.Content{Text: "hi 👍", Entities: []banner.Entity{{Type: banner.CustomEmoji, Offset: 3, Length: 2, CustomEmojiID: "9"}}}
	reply := banner.Content{Text: "cap", Caption: true}
	b, err := s.CreateBanner(ctx, 7, 40, banner.Spec{Name: "m", LifetimeMinutes: 12, ReplyMode: banner.Repeat, RepeatEvery: 5, RepeatDelete: 2,
		Premium: true, Content: main, Replies: []banner.ReplySpec{{Message: 50, Minutes: 3, Content: reply}}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if b.Lifetime != 12*time.Minute || b.ReplyMode != banner.Repeat || b.RepeatEvery != 5*time.Minute || b.RepeatDelete != 2*time.Minute || !b.Premium {
		t.Fatalf("%+v", b)
	}
	if !b.Content.HasCustomEmoji() || b.Content.Text != "hi 👍" || b.Replies[0].Content.Text != "cap" || !b.Replies[0].Content.Caption {
		t.Fatalf("the post's text is kept as sent: %+v %+v", b.Content, b.Replies[0].Content)
	}
}

func TestAPanelSaveThatSendsRepliesWithoutTheirTextKeepsTheText(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	b, err := s.CreateBanner(ctx, 7, 40, banner.Spec{Name: "m", Replies: []banner.ReplySpec{
		{Message: 50, Minutes: 3, Content: banner.Content{Text: "one"}}, {Message: 51, Minutes: 4, Content: banner.Content{Text: "two"}}}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.UpdateBanner(ctx, b.ID, b.Version, banner.Spec{Name: "m", ReplyMode: banner.Repeat, RepeatEvery: 5,
		Replies: []banner.ReplySpec{{Message: 51, Minutes: 9}, {Message: 50, Minutes: 8}}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Replies[0].Content.Text != "two" || got.Replies[1].Content.Text != "one" || got.ReplyMode != banner.Repeat {
		t.Fatalf("reordering must not lose what the replies say: %+v", got.Replies)
	}
}

func TestABannerCreatedBeforeTheModesStaysTheFullCycleAndRepliesOneByOne(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	b := addBanner(t, s, "old", 5)
	if b.Lifetime != 0 || b.ReplyMode != banner.Sequential || b.Premium || b.RepeatEvery != 0 {
		t.Fatalf("the defaults are what it did before: %+v", b)
	}
	if _, err := s.UpdateBanner(ctx, b.ID, b.Version, banner.Spec{Name: "old", ReplyMode: banner.Repeat, RepeatEvery: 0}); err == nil {
		t.Fatal("a repeat needs its period")
	}
}

func TestThePremiumVerdictIsKeptPerBotAndSeenByNoOtherTenant(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	a, b := open(t, db, "inst_A"), open(t, db, "inst_B")
	if p, err := a.PremiumState(ctx); err != nil || p.Checked {
		t.Fatal("never checked:", p, err)
	}
	if ok, _ := a.PremiumCapable(ctx); ok {
		t.Fatal("an unchecked bot is not capable")
	}
	if err := a.SavePremium(ctx, true, -100, t0); err != nil {
		t.Fatal(err)
	}
	if err := a.SavePremium(ctx, false, -200, t0.Add(time.Hour)); err != nil {
		t.Fatal("a second check replaces the first:", err)
	}
	if p, _ := a.PremiumState(ctx); !p.Checked || p.Capable || p.Chat != -200 {
		t.Fatalf("%+v", p)
	}
	if p, _ := b.PremiumState(ctx); p.Checked {
		t.Fatal("B sees A's verdict")
	}
	if ok, _ := b.PremiumCapable(ctx); ok {
		t.Fatal("B is capable by A's check")
	}
}
