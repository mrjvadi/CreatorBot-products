package bot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/channel-post/internal/bot"
)

// Jury P0: non-admin anonymous sender cancel must work.
func TestAnonymousCancelWorksForNonAdmin(t *testing.T) {
	b, tg, svc := setup(t)
	ctx := context.Background()
	st, _ := svc.Store.Settings("inst")
	b.Handle(ctx, bot.Update{UpdateID: 1, Message: &bot.Message{MessageID: 1, ChatID: 777, FromID: 777,
		Text: "/start inbox_" + st.InboxCode}})
	b.Handle(ctx, bot.Update{UpdateID: 2, Callback: &bot.Callback{ID: "x", FromID: 777, ChatID: 777, MessageID: 9, Data: "cancel"}})
	last := tg.Edits[len(tg.Edits)-1].Msg.Text
	if strings.Contains(last, "دسترسی") || !strings.Contains(last, "لغو") {
		t.Fatalf("cancel for sender = %q", last)
	}
	// After cancel, a plain message is not submitted as anonymous inbox.
	b.Handle(ctx, bot.Update{UpdateID: 3, Message: &bot.Message{MessageID: 2, ChatID: 777, FromID: 777, Text: "سلام"}})
	msgs, _ := svc.InboxList("inst", 1)
	if len(msgs) != 0 {
		t.Fatalf("cancelled sender message submitted: %+v", msgs)
	}
}

// Jury: schedule button exists and queues; forged schedok without the
// schedule step is stale; savetpl after send is stale.
func TestScheduleFlowAndStaleButtons(t *testing.T) {
	b, tg, svc := setup(t)
	ctx := context.Background()
	b.Handle(ctx, bot.Update{UpdateID: 1, Callback: &bot.Callback{ID: "a", FromID: 1, ChatID: 1, MessageID: 5, Data: "schedok:60"}})
	if !strings.Contains(tg.Edits[len(tg.Edits)-1].Msg.Text, "قدیمی") {
		t.Fatal("forged schedok must be stale")
	}
	b.Handle(ctx, bot.Update{UpdateID: 2, Callback: &bot.Callback{ID: "b", FromID: 1, ChatID: 1, MessageID: 5, Data: "compose"}})
	b.Handle(ctx, bot.Update{UpdateID: 3, Message: &bot.Message{MessageID: 6, ChatID: 1, FromID: 1, Text: "پست زمان‌بندی"}})
	pick := tg.Sent[len(tg.Sent)-1]
	foundSchedule := false
	for _, row := range pick.Buttons {
		for _, btn := range row {
			if btn.Key == "schedule" {
				foundSchedule = true
			}
		}
	}
	if !foundSchedule {
		t.Fatal("pick screen has no schedule button")
	}
	ch := svc.Store.Channels("inst")[0]
	b.Handle(ctx, bot.Update{UpdateID: 4, Callback: &bot.Callback{ID: "c", FromID: 1, ChatID: 1, MessageID: 7, Data: "pick:" + ch.ID}})
	b.Handle(ctx, bot.Update{UpdateID: 5, Callback: &bot.Callback{ID: "d", FromID: 1, ChatID: 1, MessageID: 7, Data: "schedule"}})
	b.Handle(ctx, bot.Update{UpdateID: 6, Callback: &bot.Callback{ID: "e", FromID: 1, ChatID: 1, MessageID: 7, Data: "sched:60"}})
	confirm := tg.Edits[len(tg.Edits)-1].Msg.Text
	if !strings.Contains(confirm, ch.Title) {
		t.Fatalf("schedule confirmation must name destination: %q", confirm)
	}
	before := len(tg.Sent)
	b.Handle(ctx, bot.Update{UpdateID: 7, Callback: &bot.Callback{ID: "f", FromID: 1, ChatID: 1, MessageID: 7, Data: "schedok:60"}})
	pubs := svc.Store.Publications("inst")
	if len(pubs) != 1 || pubs[0].ScheduledAt == nil {
		t.Fatalf("scheduled publication missing: %+v", pubs)
	}
	// Only the durable scheduled report is sent; nothing posted to channel yet.
	if len(tg.Sent)-before != 1 || tg.Sent[len(tg.Sent)-1].ChatID != 1 {
		t.Fatalf("schedule sent %d messages", len(tg.Sent)-before)
	}
	b.Handle(ctx, bot.Update{UpdateID: 8, Callback: &bot.Callback{ID: "g", FromID: 1, ChatID: 1, MessageID: 7, Data: "savetpl"}})
	if !strings.Contains(tg.Edits[len(tg.Edits)-1].Msg.Text, "قدیمی") {
		t.Fatal("stale savetpl after scheduling must be rejected")
	}
}
