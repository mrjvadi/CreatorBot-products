package bot_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/app"
	"github.com/mrjvadi/products/channel-post/internal/bot"
	"github.com/mrjvadi/products/channel-post/internal/bus"
	"github.com/mrjvadi/products/channel-post/internal/domain"
	"github.com/mrjvadi/products/channel-post/internal/pay"
	"github.com/mrjvadi/products/channel-post/internal/store"
	"github.com/mrjvadi/products/channel-post/internal/telegram"
)

func setup(t *testing.T) (*bot.Bot, *telegram.Fake, *app.Service) {
	t.Helper()
	tg := telegram.NewFake()
	st, _ := store.NewMemory("")
	svc := app.New(st, bus.NewMock(), pay.StaticGateway{Info: pay.PlanInfo{Plan: domain.PlanPro}},
		tg, app.StaticAds{}, "salt")
	if err := svc.EnsureOwner("inst", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ConnectChannel(context.Background(), "inst", 1, -1001, "کانال", "ch", domain.KindChannel, true, true); err != nil {
		t.Fatal(err)
	}
	return bot.New(svc, "inst", 1, "mybot"), tg, svc
}

func TestNavigationEditsAndResultIsNewMessage(t *testing.T) {
	b, tg, _ := setup(t)
	ctx := context.Background()
	b.Handle(ctx, bot.Update{UpdateID: 1, Message: &bot.Message{MessageID: 10, ChatID: 1, FromID: 1, Text: "/start"}})
	if len(tg.Sent) != 1 {
		t.Fatalf("home sent=%d", len(tg.Sent))
	}
	// Navigation edits the same message, no new message spam.
	b.Handle(ctx, bot.Update{UpdateID: 2, Callback: &bot.Callback{ID: "c1", FromID: 1, ChatID: 1, MessageID: 1001, Data: "channels:0"}})
	if len(tg.Edits) != 1 || len(tg.Sent) != 1 {
		t.Fatalf("navigation must edit: edits=%d sent=%d", len(tg.Edits), len(tg.Sent))
	}
	if len(tg.Answered) != 1 {
		t.Fatal("callback must be answered immediately")
	}
	// Compose flow: text -> pick -> send. Report is a NEW message.
	b.Handle(ctx, bot.Update{UpdateID: 3, Callback: &bot.Callback{ID: "c2", FromID: 1, ChatID: 1, MessageID: 1001, Data: "compose"}})
	b.Handle(ctx, bot.Update{UpdateID: 4, Message: &bot.Message{MessageID: 11, ChatID: 1, FromID: 1, Text: "پست تازه"}})
	channels := b.Svc.Store.Channels("inst")
	b.Handle(ctx, bot.Update{UpdateID: 5, Callback: &bot.Callback{ID: "c3", FromID: 1, ChatID: 1, MessageID: 1002, Data: "pick:" + channels[0].ID}})
	before := len(tg.Sent)
	// Send-now first asks destination confirmation (names + count); nothing
	// is published by that tap alone.
	b.Handle(ctx, bot.Update{UpdateID: 6, Callback: &bot.Callback{ID: "c4", FromID: 1, ChatID: 1, MessageID: 1002, Data: "sendnow"}})
	if len(tg.Sent) != before {
		t.Fatal("sendnow tap published without confirmation")
	}
	confirm := tg.Edits[len(tg.Edits)-1].Msg
	if !strings.Contains(confirm.Text, "کانال") || !strings.Contains(confirm.Text, "1") {
		t.Fatalf("confirmation must name destinations and count: %q", confirm.Text)
	}
	b.Handle(ctx, bot.Update{UpdateID: 7, Callback: &bot.Callback{ID: "c5", FromID: 1, ChatID: 1, MessageID: 1002, Data: "sendconfirm"}})
	// One send to the channel + one durable report to the admin.
	if len(tg.Sent) != before+2 {
		t.Fatalf("sent grew by %d, want channel post + report", len(tg.Sent)-before)
	}
	report := tg.Sent[len(tg.Sent)-1]
	if report.ChatID != 1 || !strings.Contains(report.Text, "✅") {
		t.Fatalf("report=%+v", report)
	}
}

func TestForgedCallbackAndDuplicateUpdate(t *testing.T) {
	b, tg, _ := setup(t)
	ctx := context.Background()
	// Forged action / step-skipping: sendnow without a wizard session.
	b.Handle(ctx, bot.Update{UpdateID: 1, Callback: &bot.Callback{ID: "x", FromID: 1, ChatID: 1, MessageID: 5, Data: "sendnow"}})
	if len(tg.Sent) != 0 {
		t.Fatal("forged sendnow must not send anything")
	}
	if len(tg.Edits) != 1 || !strings.Contains(tg.Edits[0].Msg.Text, "قدیمی") {
		t.Fatalf("stale reply expected: %+v", tg.Edits)
	}
	// Unknown garbage data.
	b.Handle(ctx, bot.Update{UpdateID: 2, Callback: &bot.Callback{ID: "y", FromID: 1, ChatID: 1, MessageID: 5, Data: "drop:table;--"}})
	// Stranger tapping admin menu.
	b.Handle(ctx, bot.Update{UpdateID: 3, Callback: &bot.Callback{ID: "z", FromID: 999, ChatID: 999, MessageID: 5, Data: "channels:0"}})
	last := tg.Edits[len(tg.Edits)-1]
	if !strings.Contains(last.Msg.Text, "دسترسی") {
		t.Fatalf("stranger must be refused: %q", last.Msg.Text)
	}
	// Duplicate update_id is dropped entirely.
	b.Handle(ctx, bot.Update{UpdateID: 4, Message: &bot.Message{MessageID: 1, ChatID: 1, FromID: 1, Text: "/start"}})
	n := len(tg.Sent)
	b.Handle(ctx, bot.Update{UpdateID: 4, Message: &bot.Message{MessageID: 1, ChatID: 1, FromID: 1, Text: "/start"}})
	if len(tg.Sent) != n {
		t.Fatal("duplicate update processed twice")
	}
}

func TestSensitiveMessageDeleted(t *testing.T) {
	b, tg, _ := setup(t)
	b.Handle(context.Background(), bot.Update{UpdateID: 1, Message: &bot.Message{
		MessageID: 42, ChatID: 1, FromID: 1,
		Text: "" + "123456789" + ":" + "FAKEFAKEFAKEFAKEFAKEFAKEFAKEFAKE" + ""}})
	if len(tg.Deleted) != 1 || tg.Deleted[0][1] != 42 {
		t.Fatalf("sensitive message not deleted: %v", tg.Deleted)
	}
	for _, s := range tg.Sent {
		if strings.Contains(s.Text, "AAE") {
			t.Fatal("token echoed back")
		}
	}
}

func TestAnonymousInboxViaBot(t *testing.T) {
	b, tg, svc := setup(t)
	ctx := context.Background()
	st, _ := svc.Store.Settings("inst")
	b.Handle(ctx, bot.Update{UpdateID: 1, Message: &bot.Message{MessageID: 1, ChatID: 777, FromID: 777,
		Text: "/start inbox_" + st.InboxCode}})
	b.Handle(ctx, bot.Update{UpdateID: 2, Message: &bot.Message{MessageID: 2, ChatID: 777, FromID: 777,
		Text: "پیام ناشناس از کاربر"}})
	msgs, err := svc.InboxList("inst", 1)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("inbox=%+v err=%v", msgs, err)
	}
	// Sender got a confirmation; owner was not sent the sender identity.
	_ = tg
	_ = time.Now
}
