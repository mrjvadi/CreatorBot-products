package bot_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/premium"
	"github.com/mrjvadi/products/promo/internal/texts"
)

type fakeCheck struct {
	res premium.Result
	err error
	got []int64
}

func (f *fakeCheck) Check(_ context.Context, chat int64) (premium.Result, error) {
	f.got = append(f.got, chat)
	return f.res, f.err
}

func TestHowLongABannerStaysCyclesThroughItsPresetsAndBackToTheFullCycle(t *testing.T) {
	r, _ := bannerRig(t)
	ctx := context.Background()
	b, _ := r.st.CreateBanner(ctx, owner, 5, banner.Spec{Name: "x"}, owner)
	var seen []time.Duration
	for range 6 {
		r.tap(owner, "Bt"+fmt.Sprint(b.ID)+":l")
		got, _ := r.st.Banner(ctx, b.ID)
		seen = append(seen, got.Lifetime)
	}
	want := []time.Duration{5 * time.Minute, 10 * time.Minute, 30 * time.Minute, time.Hour, 0, 5 * time.Minute}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("%v, want %v", seen, want)
		}
	}
}

func TestAStayLongerThanACampaignsCycleIsRefusedWithAnAnswerNotAnError(t *testing.T) {
	r, _ := bannerRig(t)
	ctx := context.Background()
	b, _ := r.st.CreateBanner(ctx, owner, 5, banner.Spec{Name: "x"}, owner)
	if _, err := r.st.CreateCampaign(ctx, banner.CampaignSpec{Name: "c", IntervalMinutes: 60, DeleteAfterMins: 3, Banners: []int32{b.ID}, Chats: []int64{-100}}, owner); err != nil {
		t.Fatal(err)
	}
	r.tap(owner, "Bt"+fmt.Sprint(b.ID)+":l") // 5 minutes > 3
	if got, _ := r.st.Banner(ctx, b.ID); got.Lifetime != 0 {
		t.Fatal("not saved:", got.Lifetime)
	}
	if !strings.Contains(r.tg.lastToast(), "چرخه") {
		t.Fatal("the admin is told why:", r.tg.lastToast())
	}
}

func TestTheRepeatChoiceGoesFromOneByOneToEveryOneFiveTenMinutesAndBack(t *testing.T) {
	r, _ := bannerRig(t)
	ctx := context.Background()
	b, _ := r.st.CreateBanner(ctx, owner, 5, banner.Spec{Name: "x", Replies: []banner.ReplySpec{{Message: 6, Minutes: 2}}}, owner)
	var seen []string
	for range 5 {
		r.tap(owner, "Bt"+fmt.Sprint(b.ID)+":m")
		got, _ := r.st.Banner(ctx, b.ID)
		seen = append(seen, fmt.Sprintf("%s %d", got.ReplyMode, int(got.RepeatEvery/time.Minute)))
	}
	want := []string{"repeat 1", "repeat 5", "repeat 10", "sequential 0", "repeat 1"}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("%v, want %v", seen, want)
		}
	}
}

func TestARepeatNeverGoesBelowWhatItsRepliesAllowAndItsDeleteChoiceCycles(t *testing.T) {
	r, _ := bannerRig(t)
	ctx := context.Background()
	var replies []banner.ReplySpec
	for i := range 12 {
		replies = append(replies, banner.ReplySpec{Message: int64(10 + i), Minutes: 1})
	}
	b, _ := r.st.CreateBanner(ctx, owner, 5, banner.Spec{Name: "x", Replies: replies}, owner)
	r.tap(owner, "Bt"+fmt.Sprint(b.ID)+":m")
	got, _ := r.st.Banner(ctx, b.ID)
	if got.RepeatEvery != 2*time.Minute {
		t.Fatal("twelve replies cannot repeat every minute:", got.RepeatEvery)
	}
	for _, d := range []time.Duration{time.Minute, 5 * time.Minute, 10 * time.Minute, 30 * time.Minute, 0} {
		r.tap(owner, "Bt"+fmt.Sprint(b.ID)+":r")
		if got, _ = r.st.Banner(ctx, b.ID); got.RepeatDelete != d {
			t.Fatalf("delete after %v, want %v", got.RepeatDelete, d)
		}
	}
}

func TestPremiumTextOnABotThatCannotSaysSoPlainlyAndStillTurnsOn(t *testing.T) {
	r, _ := bannerRig(t)
	ctx := context.Background()
	b, _ := r.st.CreateBanner(ctx, owner, 5, banner.Spec{Name: "x"}, owner)
	_ = r.st.SavePremium(ctx, false, -100, t0)
	view := r.tap(owner, "Bt"+fmt.Sprint(b.ID)+":x")
	if got, _ := r.st.Banner(ctx, b.ID); !got.Premium {
		t.Fatal("the choice is kept")
	}
	if r.tg.lastToast() != fa.T(texts.PremiumNotCapable) || !strings.Contains(view.text, "ایموجی معمولی") {
		t.Fatal("both the answer and the page say it goes out with normal emoji:", r.tg.lastToast(), view.text)
	}
}

func TestThePremiumCheckAsksForAChannelRunsThereAndSaysWhatItFound(t *testing.T) {
	chk := &fakeCheck{res: premium.Result{Capable: true, Chat: -100}}
	r, _ := bannerRigWith(t, chk)
	pick := r.tap(owner, "Be")
	if !strings.Contains(pick.text, "بررسی پرمیوم") || pick.kb == nil {
		t.Fatal(pick.text)
	}
	if done := r.tap(owner, "Bg-100"); !strings.Contains(done.text, "می‌تواند") || len(chk.got) != 1 || chk.got[0] != -100 {
		t.Fatal(done.text, chk.got)
	}
	chk.res.Capable = false
	if done := r.tap(owner, "Bg-100"); !strings.Contains(done.text, "نمی‌تواند") {
		t.Fatal(done.text)
	}
	chk.err = premium.ErrChannel
	if done := r.tap(owner, "Bg-100"); done.text != fa.T(texts.PremiumBadChan) {
		t.Fatal(done.text)
	}
	chk.err = errors.New("down")
	if done := r.tap(owner, "Bg-100"); done.text != fa.T(texts.PremiumFailed) {
		t.Fatal(done.text)
	}
}

func TestTheTextsOfPostsWithPremiumEmojiAreKeptWhenAdminsSendThem(t *testing.T) {
	r, _ := bannerRig(t)
	ctx := context.Background()
	r.tap(owner, "Bn")
	r.tap(owner, "Bkn")
	r.b.Handle(ctx, tg.Update{Message: &tg.Message{MessageID: 11, From: &tg.User{ID: owner}, Chat: tg.Chat{ID: owner, Type: "private"},
		Text: "hi 👍", Entities: []tg.MessageEntity{{Type: "custom_emoji", Offset: 3, Length: 2, CustomEmojiID: "9"}}}})
	bs, _ := r.st.Banners(ctx)
	if len(bs) != 1 || !bs[0].Content.HasCustomEmoji() || bs[0].Content.Text != "hi 👍" {
		t.Fatalf("%+v", bs)
	}
	r.tap(owner, "Bp"+fmt.Sprint(bs[0].ID))
	r.b.Handle(ctx, tg.Update{Message: &tg.Message{MessageID: 12, From: &tg.User{ID: owner}, Chat: tg.Chat{ID: owner, Type: "private"},
		Caption: "cap 👍", Photo: []tg.FileRef{{FileID: "f"}}, CaptionEntities: []tg.MessageEntity{{Type: "custom_emoji", Offset: 4, Length: 2, CustomEmojiID: "9"}}}})
	r.tap(owner, "Bd10")
	got, _ := r.st.Banner(ctx, bs[0].ID)
	if len(got.Replies) != 1 || !got.Replies[0].Content.HasCustomEmoji() || !got.Replies[0].Content.Caption {
		t.Fatalf("%+v", got.Replies)
	}
}
