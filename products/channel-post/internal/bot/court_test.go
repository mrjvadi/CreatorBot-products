package bot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/channel-post/internal/bot"
)

// Court P0: the anonymous sender's cancel button must work for a non-admin.
func TestAnonymousSenderCancelWorks(t *testing.T) {
	b, tg, svc := setup(t)
	ctx := context.Background()
	st, _ := svc.Store.Settings("inst")
	b.Handle(ctx, bot.Update{UpdateID: 1, Message: &bot.Message{MessageID: 1, ChatID: 777, FromID: 777,
		Text: "/start inbox_" + st.InboxCode}})
	b.Handle(ctx, bot.Update{UpdateID: 2, Callback: &bot.Callback{ID: "c", FromID: 777, ChatID: 777, MessageID: 9, Data: "cancel"}})
	last := tg.Edits[len(tg.Edits)-1].Msg.Text
	if !strings.Contains(last, "لغو شد") || strings.Contains(last, "دسترسی") {
		t.Fatalf("non-admin cancel must cancel, got %q", last)
	}
	// After cancel, a stray text is not submitted as anonymous message.
	b.Handle(ctx, bot.Update{UpdateID: 3, Message: &bot.Message{MessageID: 2, ChatID: 777, FromID: 777, Text: "نباید برسد"}})
	if msgs, _ := svc.InboxList("inst", 1); len(msgs) != 0 {
		t.Fatalf("cancelled sender message was submitted: %+v", msgs)
	}
}

// Court P0: direct sendconfirm / ibpubok without armed confirmation do nothing;
// sendnow with nothing picked explains instead of silently redrawing.
func TestPublishNeedsArmedConfirmation(t *testing.T) {
	b, tg, svc := setup(t)
	ctx := context.Background()
	b.Handle(ctx, bot.Update{UpdateID: 1, Callback: &bot.Callback{ID: "a", FromID: 1, ChatID: 1, MessageID: 5, Data: "sendconfirm"}})
	b.Handle(ctx, bot.Update{UpdateID: 2, Callback: &bot.Callback{ID: "b", FromID: 1, ChatID: 1, MessageID: 5, Data: "ibpubok:whatever"}})
	b.Handle(ctx, bot.Update{UpdateID: 3, Callback: &bot.Callback{ID: "c", FromID: 1, ChatID: 1, MessageID: 5, Data: "ibblockok:whatever"}})
	if len(tg.Sent) != 0 {
		t.Fatalf("unarmed confirm published something: %+v", tg.Sent)
	}
	for _, e := range tg.Edits {
		if !strings.Contains(e.Msg.Text, "قدیمی") {
			t.Fatalf("unarmed confirm must be stale, got %q", e.Msg.Text)
		}
	}
	// Compose, pick nothing, sendnow -> clear guidance, no publish.
	b.Handle(ctx, bot.Update{UpdateID: 4, Callback: &bot.Callback{ID: "d", FromID: 1, ChatID: 1, MessageID: 5, Data: "compose"}})
	b.Handle(ctx, bot.Update{UpdateID: 5, Message: &bot.Message{MessageID: 6, ChatID: 1, FromID: 1, Text: "پست"}})
	before := len(tg.Sent)
	b.Handle(ctx, bot.Update{UpdateID: 6, Callback: &bot.Callback{ID: "e", FromID: 1, ChatID: 1, MessageID: 7, Data: "sendnow"}})
	if len(tg.Sent) != before {
		t.Fatal("sendnow with no destination published")
	}
	if got := tg.Edits[len(tg.Edits)-1].Msg.Text; !strings.Contains(got, "حداقل 1 کانال") {
		t.Fatalf("pick-none guidance missing: %q", got)
	}
	_ = svc
}
