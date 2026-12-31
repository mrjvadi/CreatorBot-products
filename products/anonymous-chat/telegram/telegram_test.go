package telegram

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mrjvadi/products/anonymous-chat/inbox"
)

// fakeSender records every call in order, so tests can assert
// answerCallbackQuery happens first and edit-vs-new behaviour is right.
type fakeSender struct {
	calls       []string
	sent        []sentMsg
	edited      []sentMsg
	nextID      int64
	failPremium bool
}

type sentMsg struct {
	chatID int64
	msgID  int64
	text   string
	kb     Keyboard
}

func (f *fakeSender) Send(_ context.Context, chatID int64, text string, kb Keyboard) (int64, error) {
	f.calls = append(f.calls, "send")
	if f.failPremium {
		for _, row := range kb {
			for _, b := range row {
				if b.CustomEmojiID != "" {
					return 0, errors.New("premium not supported")
				}
			}
		}
	}
	f.nextID++
	f.sent = append(f.sent, sentMsg{chatID, f.nextID, text, kb})
	return f.nextID, nil
}

func (f *fakeSender) Edit(_ context.Context, chatID, msgID int64, text string, kb Keyboard) error {
	f.calls = append(f.calls, "edit")
	f.edited = append(f.edited, sentMsg{chatID, msgID, text, kb})
	return nil
}

func (f *fakeSender) AnswerCallback(_ context.Context, id, text string) error {
	f.calls = append(f.calls, "answer")
	return nil
}

const (
	inst    = inbox.InstanceID("tg-instance")
	ownerID = int64(1001)
	sender  = int64(555001)
)

func newHandler(t *testing.T) (*Handler, *fakeSender, string) {
	t.Helper()
	svc, err := inbox.New(inbox.Config{
		Store:  inbox.NewMemoryStore(),
		Secret: []byte("test-secret-test-secret-test-secret-0123456789"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Configure(inst, ownerID, nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := svc.RotateLink(inst, ownerID, 0)
	if err != nil {
		t.Fatal(err)
	}
	fs := &fakeSender{}
	h := &Handler{Service: svc, InstanceID: inst, BotUsername: "DemoBot", Sender: fs}
	return h, fs, token
}

func findButton(kb Keyboard, substr string) (Button, bool) {
	for _, row := range kb {
		for _, b := range row {
			if strings.Contains(b.Text, substr) {
				return b, true
			}
		}
	}
	return Button{}, false
}

// Full sender flow: start (new) -> compose (edit) -> preview (edit) ->
// send (owner gets NEW message, sender receipt edits preview).
func TestSenderFlowEditVsNew(t *testing.T) {
	h, fs, token := newHandler(t)
	ctx := context.Background()

	if err := h.HandleStart(ctx, Message{ChatID: sender, FromID: sender,
		StartArg: inbox.StartPayload(token)}); err != nil {
		t.Fatal(err)
	}
	if len(fs.sent) != 1 || len(fs.edited) != 0 {
		t.Fatalf("welcome must be a new message: sent=%d edited=%d", len(fs.sent), len(fs.edited))
	}
	composeBtn, ok := findButton(fs.sent[0].kb, "نوشتن")
	if !ok {
		t.Fatal("compose button missing")
	}
	welcomeMsgID := fs.sent[0].msgID

	fs.calls = nil
	if err := h.HandleCallback(ctx, Callback{ID: "c1", FromID: sender, ChatID: sender,
		MsgID: welcomeMsgID, Data: composeBtn.Data}); err != nil {
		t.Fatal(err)
	}
	if len(fs.calls) == 0 || fs.calls[0] != "answer" {
		t.Fatalf("callback not answered first: %v", fs.calls)
	}
	if len(fs.edited) != 1 || fs.edited[0].msgID != welcomeMsgID {
		t.Fatal("compose step must edit the same message")
	}

	handled, err := h.HandleMessage(ctx, Message{ChatID: sender, FromID: sender, Text: "سلام، سؤال دارم"})
	if err != nil || !handled {
		t.Fatalf("compose message not handled: %v %v", handled, err)
	}
	if len(fs.edited) != 2 {
		t.Fatal("preview must edit the prompt message")
	}
	sendBtn, ok := findButton(fs.edited[1].kb, "ارسال")
	if !ok {
		t.Fatal("send button missing in preview")
	}

	sentBefore := len(fs.sent)
	if err := h.HandleCallback(ctx, Callback{ID: "c2", FromID: sender, ChatID: sender,
		MsgID: welcomeMsgID, Data: sendBtn.Data}); err != nil {
		t.Fatal(err)
	}
	// Exactly one new message: the owner's incoming anonymous message.
	if len(fs.sent) != sentBefore+1 {
		t.Fatalf("owner delivery must be one new message, sent=%d", len(fs.sent))
	}
	ownerMsg := fs.sent[len(fs.sent)-1]
	if ownerMsg.chatID != ownerID {
		t.Fatalf("delivered to %d, want owner", ownerMsg.chatID)
	}
	if strings.Contains(ownerMsg.text, "555001") {
		t.Fatal("owner message leaks sender id")
	}
	// Sender receipt edited the preview (no extra sender message).
	lastEdit := fs.edited[len(fs.edited)-1]
	if lastEdit.chatID != sender || !strings.Contains(lastEdit.text, "رسید") {
		t.Fatalf("receipt wrong: %+v", lastEdit)
	}

	// Owner replies: prompt is new, reply to sender is new.
	replyBtn, ok := findButton(ownerMsg.kb, "پاسخ")
	if !ok {
		t.Fatal("reply button missing")
	}
	if err := h.HandleCallback(ctx, Callback{ID: "c3", FromID: ownerID, ChatID: ownerID,
		MsgID: ownerMsg.msgID, Data: replyBtn.Data}); err != nil {
		t.Fatal(err)
	}
	handled, err = h.HandleMessage(ctx, Message{ChatID: ownerID, FromID: ownerID, Text: "پاسخ من"})
	if err != nil || !handled {
		t.Fatalf("owner reply not handled: %v %v", handled, err)
	}
	// Owner reply now has preview+confirm (jury): nothing reaches the
	// sender until "ارسال پاسخ" is pressed.
	preview := fs.edited[len(fs.edited)-1]
	sendBtn, ok2 := findButton(preview.kb, "ارسال پاسخ")
	if !ok2 || !strings.Contains(preview.text, "پیش‌نمایش پاسخ") {
		t.Fatalf("reply preview missing: %+v", preview)
	}
	if err := h.HandleCallback(ctx, Callback{ID: "c4", FromID: ownerID, ChatID: ownerID,
		MsgID: preview.msgID, Data: sendBtn.Data}); err != nil {
		t.Fatal(err)
	}
	last := fs.sent[len(fs.sent)-1]
	// Second-to-last is the sender's reply delivery.
	found := false
	for _, m := range fs.sent {
		if m.chatID == sender && strings.Contains(m.text, "پاسخ من") {
			found = true
			if strings.Contains(m.text, "1001") {
				t.Fatal("reply leaks owner id")
			}
		}
	}
	if !found {
		t.Fatalf("sender never got reply; last=%+v", last)
	}
}

func TestForwardAndMediaRejected(t *testing.T) {
	h, fs, token := newHandler(t)
	ctx := context.Background()
	_ = h.HandleStart(ctx, Message{ChatID: sender, FromID: sender, StartArg: inbox.StartPayload(token)})
	btn, _ := findButton(fs.sent[0].kb, "نوشتن")
	_ = h.HandleCallback(ctx, Callback{ID: "c", FromID: sender, ChatID: sender, MsgID: fs.sent[0].msgID, Data: btn.Data})

	for _, msg := range []Message{
		{ChatID: sender, FromID: sender, Text: "x", Forwarded: true},
		{ChatID: sender, FromID: sender, Media: true},
	} {
		handled, err := h.HandleMessage(ctx, msg)
		if err != nil || !handled {
			t.Fatalf("reject path broken: %v %v", handled, err)
		}
	}
	// Nothing was delivered to the owner.
	for _, m := range fs.sent {
		if m.chatID == ownerID {
			t.Fatal("forward/media reached owner")
		}
	}
}

func TestForgedCallbackDoesNothing(t *testing.T) {
	h, fs, _ := newHandler(t)
	ctx := context.Background()
	err := h.HandleCallback(ctx, Callback{ID: "x", FromID: ownerID, ChatID: ownerID,
		MsgID: 1, Data: "ai1.blockc.ABC123.forged"})
	if err != nil {
		t.Fatal(err)
	}
	if len(fs.sent) != 0 || len(fs.edited) != 0 {
		t.Fatal("forged callback changed state")
	}
	if len(fs.calls) == 0 || fs.calls[0] != "answer" {
		t.Fatal("even forged callbacks must be answered immediately")
	}
}

func TestBlockConfirmationIsNewMessagePreservingOriginal(t *testing.T) {
	h, fs, token := newHandler(t)
	ctx := context.Background()
	// Deliver one message to the owner via the service.
	res, err := h.Service.Submit(ctx, inst, token, sender, "پیام", "fa")
	if err != nil {
		t.Fatal(err)
	}
	blockBtn := Button{Data: h.Service.SignCallbackForUser(inst, ownerID, inbox.ActionBlock, res.Code)}
	if err := h.HandleCallback(ctx, Callback{ID: "b1", FromID: ownerID, ChatID: ownerID,
		MsgID: 42, Data: blockBtn.Data}); err != nil {
		t.Fatal(err)
	}
	// Jury P0: confirmation is a NEW message; the delivered anonymous
	// message (42) is never edited away.
	if len(fs.edited) != 0 || len(fs.sent) != 1 {
		t.Fatalf("block confirmation must be a new message: edited=%d sent=%d", len(fs.edited), len(fs.sent))
	}
	confirmBtn, ok := findButton(fs.sent[0].kb, "بلاک کن")
	if !ok {
		t.Fatal("confirm button missing")
	}
	if err := h.HandleCallback(ctx, Callback{ID: "b2", FromID: ownerID, ChatID: ownerID,
		MsgID: fs.sent[0].msgID, Data: confirmBtn.Data}); err != nil {
		t.Fatal(err)
	}
	// Sender is now silently blocked.
	if _, err := h.Service.Submit(ctx, inst, token, sender, "باز", "fa"); err == nil {
		t.Fatal("block did not take effect")
	}
}

func TestPremiumFallback(t *testing.T) {
	h, fs, token := newHandler(t)
	h.Premium = true
	h.PremiumEmoji = map[string]string{"✍️": "123456789"}
	fs.failPremium = true
	ctx := context.Background()
	if err := h.HandleStart(ctx, Message{ChatID: sender, FromID: sender,
		StartArg: inbox.StartPayload(token)}); err != nil {
		t.Fatalf("premium failure must fall back, got %v", err)
	}
	if len(fs.sent) != 1 {
		t.Fatal("fallback message not sent")
	}
	btn, _ := findButton(fs.sent[0].kb, "نوشتن")
	if btn.CustomEmojiID != "" {
		t.Fatal("fallback must be plain")
	}
}

func TestOwnerListPaginationEdits(t *testing.T) {
	h, fs, token := newHandler(t)
	ctx := context.Background()
	for i := 0; i < 10; i++ {
		// Distinct senders avoid the per-sender rate limit.
		if _, err := h.Service.Submit(ctx, inst, token, sender+int64(i),
			"پیام تست", "fa"); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.ShowInbox(ctx, ownerID, ownerID); err != nil {
		t.Fatal(err)
	}
	listMsg := fs.sent[len(fs.sent)-1]
	nextBtn, ok := findButton(listMsg.kb, "بعدی")
	if !ok {
		t.Fatal("next button missing")
	}
	editsBefore := len(fs.edited)
	if err := h.HandleCallback(ctx, Callback{ID: "p", FromID: ownerID, ChatID: ownerID,
		MsgID: listMsg.msgID, Data: nextBtn.Data}); err != nil {
		t.Fatal(err)
	}
	if len(fs.edited) != editsBefore+1 {
		t.Fatal("pagination must edit, not send new")
	}
}
