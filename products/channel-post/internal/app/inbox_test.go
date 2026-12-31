package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/channel-post/internal/domain"
)

func TestAnonymousInboxFlow(t *testing.T) {
	f := newFixture(domain.PlanPro)
	ctx := context.Background()
	ch := f.setup(t, "inst-a", 1)
	st, _ := f.svc.Store.Settings("inst-a")

	msg, err := f.svc.SubmitInbox("inst-a", st.InboxCode, 777, 777, "سلام، این پیام ناشناس است", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Owner list never exposes the sender hash (or id).
	msgs, err := f.svc.InboxList("inst-a", 1)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("inbox=%+v err=%v", msgs, err)
	}
	if msgs[0].SenderHash != "" {
		t.Fatal("sender hash leaked to owner view")
	}
	// Anonymous reply reaches the sender chat.
	if err := f.svc.ReplyInbox(ctx, "inst-a", 1, msg.ID, "ممنون از پیامتان"); err != nil {
		t.Fatal(err)
	}
	if len(f.tg.Sent) != 1 || f.tg.Sent[0].ChatID != 777 {
		t.Fatalf("reply sent=%+v", f.tg.Sent)
	}
	// Publish to channel: sender identity nowhere in the post.
	pub, err := f.svc.PublishInbox(ctx, "inst-a", 1, msg.ID, []string{ch.ID})
	if err != nil {
		t.Fatal(err)
	}
	f.svc.DeliverPending(ctx, "inst-a")
	last := f.tg.Sent[len(f.tg.Sent)-1]
	if strings.Contains(last.Text, "777") {
		t.Fatal("sender id leaked into published post")
	}
	_ = pub
	// Block: further messages refused; rotating code kills the old link.
	msg2, err := f.svc.SubmitInbox("inst-a", st.InboxCode, 888, 888, "اسپم", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.BlockInboxSender("inst-a", 1, msg2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SubmitInbox("inst-a", st.InboxCode, 888, 888, "دوباره", nil); err == nil {
		t.Fatal("blocked sender accepted")
	}
	newCode, err := f.svc.RotateInboxCode("inst-a", 1)
	if err != nil || newCode == st.InboxCode {
		t.Fatalf("rotate: %v", err)
	}
	if _, err := f.svc.SubmitInbox("inst-a", st.InboxCode, 999, 999, "لینک قدیمی", nil); err == nil {
		t.Fatal("old inbox code still works after rotation")
	}
	// Disabled inbox refuses everyone.
	if _, err := f.svc.UpdateSettings("inst-a", 1, func(s *domain.Settings) { s.InboxEnabled = false }); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SubmitInbox("inst-a", newCode, 999, 999, "خاموش", nil); err == nil {
		t.Fatal("disabled inbox accepted a message")
	}
}
