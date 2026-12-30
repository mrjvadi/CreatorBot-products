package bot_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/channels"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/bot"
	"github.com/mrjvadi/products/promo/internal/jobs"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/testdb"
)

type events struct {
	member []tg.ChatMemberUpdated
	posts  []tg.Message
}

func (e *events) OnMyChatMember(_ context.Context, u tg.ChatMemberUpdated) {
	e.member = append(e.member, u)
}
func (e *events) OnChannelPost(_ context.Context, m tg.Message) { e.posts = append(e.posts, m) }

func bannerRig(t *testing.T) (*rig, *events) { return bannerRigWith(t, nil) }

// bannerRigWith is bannerRig with a premium checker (nil: none).
func bannerRigWith(t *testing.T, prem bot.PremiumChecker) (*rig, *events) {
	t.Helper()
	st, err := store.Open(context.Background(), testdb.New(t).AppDSN, "inst_BB")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	ctx := context.Background()
	_ = st.EnsureOwner(ctx, owner)
	_, _ = st.ChangeAdmin(ctx, owner, viewer, &admin.Perms{Stats: true})
	_, _ = st.Registry().Observe(ctx, channels.Observation{ChatID: -100, Title: "News", OK: true, IsAdmin: true,
		Rights: channels.Rights{PostMessages: true, EditMessages: true, DeleteMessage: true}, By: owner, At: t0})
	ev := &events{}
	tl := jobs.NewTimeline(st, func(int) int { return 0 }, func() time.Time { return t0 })
	r := &rig{tg: &fakeTG{}, st: st}
	var err2 error
	r.b, err2 = bot.New(r.tg, st, fakeMembers{}, fakeFleet{1}, bot.Config{Username: "promo_bot", BusUp: func() bool { return true },
		Banners: &bot.Banners{Store: st, Days: tl, Channels: ev, Posts: ev, Premium: prem}}, func() time.Time { return t0 },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err2 != nil {
		t.Fatal(err2)
	}
	return r, ev
}

func photo(from int64, id int64, caption string) tg.Update {
	return tg.Update{Message: &tg.Message{MessageID: id, From: &tg.User{ID: from}, Chat: tg.Chat{ID: from, Type: "private"},
		Caption: caption, Photo: []tg.FileRef{{FileID: "f"}}}}
}

func TestAnAdminAddsABannerWithTwoRepliesEachWithItsOwnMinutes(t *testing.T) {
	r, _ := bannerRig(t)
	ctx := context.Background()
	r.tap(owner, "Bn")
	r.tap(owner, "Bkn")
	r.b.Handle(ctx, photo(owner, 11, "Summer sale\nup to 50%"))
	if last := r.tg.last(); !strings.Contains(last.text, "Summer sale") {
		t.Fatal(last.text)
	}
	r.b.Handle(ctx, msg(owner, "/start")) // a command in between does not break anything it should not
	r.tap(owner, "Bn")
	r.tap(owner, "Bkr")
	bs, _ := r.st.Banners(ctx)
	if len(bs) != 1 || bs[0].Name != "Summer sale" || bs[0].Source != owner || bs[0].Main != 11 {
		t.Fatal(bs)
	}
	r.tap(owner, "Bp"+fmt.Sprint(bs[0].ID))
	r.b.Handle(ctx, photo(owner, 12, ""))
	r.tap(owner, "Bd10")
	r.b.Handle(ctx, photo(owner, 13, ""))
	r.b.Handle(ctx, msg(owner, "25")) // minutes typed
	got, _ := r.st.Banner(ctx, bs[0].ID)
	if len(got.Replies) != 2 || got.Replies[0].Message != 12 || got.Replies[0].Duration != 10*time.Minute ||
		got.Replies[1].Message != 13 || got.Replies[1].Duration != 25*time.Minute {
		t.Fatal(got.Replies)
	}
	if last := r.tap(owner, "Bf"); !strings.Contains(last.text, "Summer sale") {
		t.Fatal(last.text)
	}
}

func TestASimplePostIsABannerWithoutRepliesAndNothingMoreIsAsked(t *testing.T) {
	r, _ := bannerRig(t)
	r.tap(owner, "Bn")
	r.tap(owner, "Bks")
	r.b.Handle(context.Background(), photo(owner, 20, ""))
	bs, _ := r.st.Banners(context.Background())
	if len(bs) != 1 || len(bs[0].Replies) != 0 || !strings.HasPrefix(bs[0].Name, "بنر") {
		t.Fatal(bs)
	}
}

func TestAnUnusableMinutesNumberIsAskedAgain(t *testing.T) {
	r, _ := bannerRig(t)
	ctx := context.Background()
	b, _ := r.st.CreateBanner(ctx, owner, 5, banner.Spec{Name: "x"}, owner)
	r.tap(owner, "Bp"+fmt.Sprint(b.ID))
	r.b.Handle(ctx, photo(owner, 6, ""))
	r.b.Handle(ctx, msg(owner, "0"))
	got, _ := r.st.Banner(ctx, b.ID)
	if len(got.Replies) != 0 || hasButton(r.tg.last(), "10") == nil {
		t.Fatal("a zero was taken as minutes", got.Replies)
	}
}

func TestTheThreeSwitchesOfABannerFlipAndAStaleOneSaysSo(t *testing.T) {
	r, _ := bannerRig(t)
	ctx := context.Background()
	b, _ := r.st.CreateBanner(ctx, owner, 5, banner.Spec{Name: "x"}, owner)
	for _, c := range []struct{ data string }{{"k"}, {"p"}, {"d"}} {
		r.tap(owner, "Bt"+fmt.Sprint(b.ID)+":"+c.data)
	}
	got, _ := r.st.Banner(ctx, b.ID)
	if !got.KeepAsLast || !got.Pin || !got.DeletePrevious {
		t.Fatal(got)
	}
}

func TestCampaignsPauseAndResumeFromTheBot(t *testing.T) {
	r, _ := bannerRig(t)
	ctx := context.Background()
	b, _ := r.st.CreateBanner(ctx, owner, 5, banner.Spec{Name: "x"}, owner)
	c, _ := r.st.CreateCampaign(ctx, banner.CampaignSpec{Name: "camp", Banners: []int32{b.ID}, Chats: []int64{-100}}, owner)
	r.tap(owner, "Br"+fmt.Sprint(c.ID))
	if got, _ := r.st.Campaign(ctx, c.ID); got.State != banner.Running {
		t.Fatal(got.State)
	}
	if v := r.tap(owner, "Bu"+fmt.Sprint(c.ID)); hasButton(v, "توقف") == nil {
		t.Fatal(v.text)
	}
	r.tap(owner, "Bz"+fmt.Sprint(c.ID))
	if got, _ := r.st.Campaign(ctx, c.ID); got.State != banner.Paused {
		t.Fatal(got.State)
	}
}

func TestTheTimelineShowsADayAndStepsToTheNext(t *testing.T) {
	r, _ := bannerRig(t)
	ctx := context.Background()
	b, _ := r.st.CreateBanner(ctx, owner, 5, banner.Spec{Name: "offer"}, owner)
	c, _ := r.st.CreateCampaign(ctx, banner.CampaignSpec{Name: "camp", Banners: []int32{b.ID}, Chats: []int64{-100}, IntervalMinutes: 120}, owner)
	_, _ = r.st.ChangeCampaignState(ctx, c.ID, c.Version, banner.Resume)
	today := r.tap(owner, "Bl0")
	if !strings.Contains(today.text, "offer") || !strings.Contains(today.text, "News") {
		t.Fatal(today.text)
	}
	if hasButton(today, "روز بعد") == nil || !strings.Contains(r.tap(owner, "Bl1").text, "فردا") {
		t.Fatal("no way to the next day")
	}
}

func TestChannelEventsAndPostsReachTheBannerSideAndOnlyWhenItIsOn(t *testing.T) {
	r, ev := bannerRig(t)
	ctx := context.Background()
	r.b.Handle(ctx, tg.Update{MyChatMember: &tg.ChatMemberUpdated{Chat: tg.Chat{ID: -100, Type: "channel"}}})
	r.b.Handle(ctx, tg.Update{ChannelPost: &tg.Message{MessageID: 9, Chat: tg.Chat{ID: -100, Type: "channel"}}})
	if len(ev.member) != 1 || len(ev.posts) != 1 {
		t.Fatal(ev)
	}
	off := setup(t, "")
	off.b.Handle(ctx, tg.Update{ChannelPost: &tg.Message{MessageID: 9, Chat: tg.Chat{ID: -100, Type: "channel"}}})
	if off.tg.count() != 0 {
		t.Fatal("the join-button bot reacted to a channel post")
	}
}

func TestAViewerWithoutTheBannersPermissionCannotOpenTheBannerScreens(t *testing.T) {
	r, _ := bannerRig(t)
	r.tap(viewer, "Bm")
	if r.tg.lastToast() == "" {
		t.Fatal("no refusal")
	}
}
