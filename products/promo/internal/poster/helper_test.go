package poster_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/helper"
	"github.com/mrjvadi/products/promo/internal/store"
)

// fakeHelper stands for the helper engine: it posts into the same channel as
// the bot, numbering messages the same way, and remembers what it was asked.
type fakeHelper struct {
	api    *fakeAPI
	asked  []helper.Request
	answer []error // one per call, in order; nil posts
	absent bool    // no helper can do it
	made   map[int64]bool
}

func (f *fakeHelper) Post(_ context.Context, r helper.Request) (int64, bool, error) {
	f.asked = append(f.asked, r)
	if f.absent {
		return 0, false, nil
	}
	if len(f.answer) > 0 {
		err := f.answer[0]
		f.answer = f.answer[1:]
		if err != nil {
			return 0, true, err
		}
	}
	id := f.api.external()
	f.api.mu.Lock()
	f.api.up[id] = true
	f.api.mu.Unlock()
	f.made[id] = true
	return id, true, nil
}

func (f *fakeHelper) Made(_, message int64) bool { return f.made[message] }

func (w *world) withHelper() *fakeHelper {
	f := &fakeHelper{api: w.api, made: map[int64]bool{}}
	w.post.UseHelper(f)
	return f
}

func (w *world) ownSends() int { return w.copies() + len(w.api.sent) }

func TestAPremiumBannerTheBotCannotSendGoesThroughAHelperWithItsReplies(t *testing.T) {
	w := newWorld(t)
	f := w.withHelper()
	w.capable(false)
	w.premiumBanner(true, false, styled(false))
	w.advance(at(10, 1), time.Minute)
	w.expectDisplay("main and reply, both by the helper", 1001, 1002)
	if len(f.asked) != 2 || w.ownSends() != 0 {
		t.Fatal("the helper sends, the own bot does not:", f.asked, w.ownSends())
	}
	if !f.asked[0].Content.HasCustomEmoji() || f.asked[1].ReplyTo != 1001 {
		t.Fatalf("custom emoji kept and the reply stays under the post: %+v", f.asked)
	}
	if f.asked[0].ID == "" || f.asked[0].ID == f.asked[1].ID {
		t.Fatal("each post has its own request id", f.asked[0].ID, f.asked[1].ID)
	}
}

func TestACapableBotSendsItsPremiumBannerItself(t *testing.T) {
	w := newWorld(t)
	f := w.withHelper()
	w.capable(true)
	w.premiumBanner(true, false)
	w.advance(at(10, 0), tick)
	if len(f.asked) != 0 || w.copies() != 1 {
		t.Fatal(f.asked, w.copies())
	}
}

func TestABannerThatDidNotAskForPremiumNeverUsesAHelper(t *testing.T) {
	w := newWorld(t)
	f := w.withHelper()
	w.capable(false)
	w.premiumBanner(false, false)
	w.advance(at(10, 0), tick)
	if len(f.asked) != 0 || w.ownSends() != 1 {
		t.Fatal(f.asked, w.ownSends())
	}
}

func TestWithNoHelperForTheChatTheOwnBotPostsNormalEmoji(t *testing.T) {
	w := newWorld(t)
	f := w.withHelper()
	f.absent = true
	w.capable(false)
	w.premiumBanner(true, false)
	w.advance(at(10, 0), tick)
	w.expectDisplay("posted anyway", 1001)
	if len(w.api.sent) != 1 || hasCustom(entitiesOf(w.api.sent[0].opts.CaptionEntities)) {
		t.Fatalf("%+v", w.api.sent)
	}
}

func TestAButtonIconAloneIsReasonEnoughForAHelper(t *testing.T) {
	w := newWorld(t)
	f := w.withHelper()
	w.capable(false)
	w.campaign(nil, w.banner("icon", func(s *banner.Spec) {
		s.Premium, s.Content = true, banner.Content{Text: "plain"}
		s.Buttons = [][]banner.Button{{{Text: "go", URL: "https://t.me/x", Icon: "5368324170671202286"}}}
	}))
	w.advance(at(10, 0), tick)
	if len(f.asked) != 1 || f.asked[0].Buttons.InlineKeyboard[0][0].IconCustomEmojiID == "" {
		t.Fatalf("%+v", f.asked)
	}
}

func TestAHelperPostIsPinnedReplacedAndKeptLastLikeAnyOther(t *testing.T) {
	w := newWorld(t)
	f := w.withHelper()
	w.capable(false)
	b := w.banner("keep", func(s *banner.Spec) {
		s.KeepAsLast, s.Pin, s.DeletePrevious, s.Premium, s.Content = true, true, true, true, styled(false)
	})
	w.campaign(func(c *banner.CampaignSpec) { c.IntervalMinutes = 600 }, b)
	w.advance(at(10, 0), tick)
	w.expectDisplay("posted", 1001)
	ctx := context.Background()
	ch := tg.Chat{ID: chat, Type: "channel"}
	w.post.OnChannelPost(ctx, tg.Message{MessageID: 1001, Chat: ch}) // the helper's own post comes back
	w.advance(at(10, 2), tick)
	w.expectDisplay("its own post changes nothing", 1001)
	w.post.OnChannelPost(ctx, tg.Message{MessageID: w.api.external(), Chat: ch})
	w.advance(at(10, 4), tick)
	w.expectDisplay("reposted by the helper, the old copy deleted", 1003)
	if !slices.Equal(w.api.pins, []int64{1001, 1003}) || len(f.asked) != 2 || w.ownSends() != 0 {
		t.Fatal(w.api.pins, len(f.asked), w.ownSends())
	}
}

func TestAHelpersOwnChannelPostGetsNoChannelButtons(t *testing.T) {
	w := newWorld(t)
	f := w.withHelper()
	ctx := context.Background()
	rows := [][]banner.Button{{{Text: "Join", URL: "https://t.me/x"}}}
	if err := w.st.SetPostButtons(ctx, chat, store.PostButtons{Enabled: true, Rows: rows}); err != nil {
		t.Fatal(err)
	}
	f.made[2000] = true
	w.post.OnChannelPost(ctx, tg.Message{MessageID: 2000, Chat: tg.Chat{ID: chat, Type: "channel"}})
	w.advance(at(10, 1), tick)
	if len(w.api.edits) != 0 {
		t.Fatal(w.api.edits)
	}
}

func TestAHelpers429WaitsAndRepeatsTheSameRequestID(t *testing.T) {
	w := newWorld(t)
	f := w.withHelper()
	f.answer = []error{&tg.APIError{Code: 429, Description: "Too Many Requests", RetryAfter: 30 * time.Second}}
	w.capable(false)
	w.premiumBanner(true, false)
	w.advance(at(10, 2), 5*time.Second)
	w.expectDisplay("posted after the wait", 1001)
	if len(f.asked) != 2 || f.asked[0].ID != f.asked[1].ID || w.ownSends() != 0 {
		t.Fatal(f.asked, w.ownSends())
	}
}

func TestAnUnconfirmedHelperPostIsNotRepeatedByAnyBot(t *testing.T) {
	w := newWorld(t)
	f := w.withHelper()
	f.answer = []error{&tg.APIError{Code: 400, Description: "Bad Request: the helper's post is unconfirmed and is not repeated"}}
	w.capable(false)
	w.premiumBanner(true, false)
	w.advance(at(10, 5), time.Minute)
	w.expectDisplay("nothing from either bot")
	if len(f.asked) != 1 || w.ownSends() != 0 {
		t.Fatal(f.asked, w.ownSends())
	}
}
