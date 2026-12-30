package poster_test

import (
	"context"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/promo/internal/banner"
)

type tgEntity = tg.MessageEntity

// styled is a post with bold text and one custom emoji, as an admin sends it.
func styled(caption bool) banner.Content {
	return banner.Content{Text: "hi 👍", Caption: caption, Entities: []banner.Entity{
		{Type: "bold", Offset: 0, Length: 2},
		{Type: banner.CustomEmoji, Offset: 3, Length: 2, CustomEmojiID: "5368324170671202286"},
	}}
}

func (w *world) capable(yes bool) {
	w.t.Helper()
	if err := w.st.SavePremium(context.Background(), yes, chat, w.now); err != nil {
		w.t.Fatal(err)
	}
}

// premiumBanner is a banner with premium text asked for or not.
func (w *world) premiumBanner(wanted, caption bool, replies ...banner.Content) {
	w.campaign(nil, w.banner("p", func(s *banner.Spec) {
		s.Premium, s.Content = wanted, styled(caption)
		for i, c := range replies {
			s.Replies[i].Content = c
		}
	}, tens(len(replies))...))
}

func tens(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = 10
	}
	return out
}

func hasCustom(es []banner.Entity) bool { return banner.Content{Entities: es}.HasCustomEmoji() }

func TestAPremiumBannerOnACapableBotIsAPlainCopyThatKeepsEveryEntity(t *testing.T) {
	w := newWorld(t)
	w.capable(true)
	w.premiumBanner(true, false)
	w.advance(at(10, 0), tick)
	w.expectDisplay("posted", 1001)
	if len(w.api.sent) != 0 || w.copies() != 1 {
		t.Fatal("copyMessage keeps the custom emoji; nothing is rebuilt:", w.api.sent)
	}
}

func TestAPremiumBannerOnABotThatCannotGoesOutWithNormalEmojiAndNeverFails(t *testing.T) {
	w := newWorld(t)
	w.capable(false)
	w.premiumBanner(true, false)
	w.advance(at(10, 0), tick)
	w.expectDisplay("it was posted, not refused", 1001)
	if len(w.api.sent) != 1 || w.copies() != 0 {
		t.Fatal("a text banner is rebuilt from its text:", w.api.sent, w.copies())
	}
	got := w.api.sent[0]
	if got.text != "hi 👍" || len(got.opts.CaptionEntities) != 1 || got.opts.CaptionEntities[0].Type != "bold" {
		t.Fatalf("the text and the bold stay, the custom emoji entity goes: %+v", got)
	}
}

func TestABotThatWasNeverCheckedCountsAsNotCapable(t *testing.T) {
	w := newWorld(t)
	w.premiumBanner(true, false)
	w.advance(at(10, 0), tick)
	if len(w.api.sent) != 1 {
		t.Fatal("without a check the safe way is normal emoji")
	}
}

func TestABannerThatDidNotAskForPremiumGoesOutWithNormalEmojiEvenOnACapableBot(t *testing.T) {
	w := newWorld(t)
	w.capable(true)
	w.premiumBanner(false, false)
	w.advance(at(10, 0), tick)
	if len(w.api.sent) != 1 || hasCustom(entitiesOf(w.api.sent[0].opts.CaptionEntities)) {
		t.Fatal("premium is off for this banner:", w.api.sent)
	}
}

func TestAMediaBannerWithoutPremiumKeepsItsMediaAndRewritesOnlyItsCaption(t *testing.T) {
	w := newWorld(t)
	w.capable(false)
	w.premiumBanner(true, true)
	w.advance(at(10, 0), tick)
	if w.copies() != 1 || len(w.api.sent) != 0 {
		t.Fatal("a photo is copied, never rebuilt as text:", w.copies(), w.api.sent)
	}
	o := w.api.copied[0]
	if !o.CaptionSet || o.Caption != "hi 👍" || len(o.CaptionEntities) != 1 || o.CaptionEntities[0].Type != "bold" {
		t.Fatalf("%+v", o)
	}
}

func TestARepliesPremiumEmojiAreStrippedLikeTheMainPostsAndStayUnderIt(t *testing.T) {
	w := newWorld(t)
	w.capable(false)
	w.premiumBanner(true, false, styled(false))
	w.advance(at(10, 1), time.Minute)
	w.expectDisplay("main and reply", 1001, 1002)
	if len(w.api.sent) != 2 || w.api.sent[1].opts.ReplyTo != 1001 || hasCustom(entitiesOf(w.api.sent[1].opts.CaptionEntities)) {
		t.Fatalf("%+v", w.api.sent)
	}
}

func entitiesOf(es []tgEntity) []banner.Entity {
	out := make([]banner.Entity, len(es))
	for i, e := range es {
		out[i] = banner.Entity{Type: e.Type}
	}
	return out
}
