package telegram

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/anonymous-chat/inbox"
)

// Jury P0: Back from report/block/delete prompts never touches the
// original anonymous message; close needs confirmation.
func TestBackPreservesOriginalAndCloseConfirms(t *testing.T) {
	h, fs, token := newHandler(t)
	ctx := context.Background()
	res, err := h.Service.Submit(ctx, inst, token, sender, "پیام مهم", "fa")
	if err != nil {
		t.Fatal(err)
	}
	const origID = 42
	for _, action := range []string{inbox.ActionReport, inbox.ActionBlock, inbox.ActionDelete, inbox.ActionClose} {
		fs.sent, fs.edited = nil, nil
		data := h.Service.SignCallbackForUser(inst, ownerID, action, res.Code)
		if err := h.HandleCallback(ctx, Callback{ID: "a", FromID: ownerID, ChatID: ownerID, MsgID: origID, Data: data}); err != nil {
			t.Fatal(err)
		}
		if len(fs.edited) != 0 {
			t.Fatalf("%s edited the original message: %+v", action, fs.edited)
		}
		if len(fs.sent) != 1 {
			t.Fatalf("%s prompt must be a new message", action)
		}
		back, ok := findButton(fs.sent[0].kb, "بازگشت")
		if !ok {
			t.Fatalf("%s prompt has no back button", action)
		}
		promptID := fs.sent[0].msgID
		if err := h.HandleCallback(ctx, Callback{ID: "b", FromID: ownerID, ChatID: ownerID, MsgID: promptID, Data: back.Data}); err != nil {
			t.Fatal(err)
		}
		for _, e := range fs.edited {
			if e.msgID == origID {
				t.Fatalf("back from %s edited original message", action)
			}
		}
		if !strings.Contains(fs.edited[len(fs.edited)-1].text, "سر جایش ماند") {
			t.Fatalf("back text: %q", fs.edited[len(fs.edited)-1].text)
		}
	}
	// Thread is still open (close was never confirmed) and list can open it.
	if err := h.ShowInbox(ctx, ownerID, ownerID); err != nil {
		t.Fatal(err)
	}
	list := fs.sent[len(fs.sent)-1]
	open, ok := findButton(list.kb, "باز کردن")
	if !ok {
		t.Fatalf("list has no open button: %+v", list.kb)
	}
	if strings.Contains(list.text, "open") {
		t.Fatalf("raw state in list: %q", list.text)
	}
	if err := h.HandleCallback(ctx, Callback{ID: "o", FromID: ownerID, ChatID: ownerID, MsgID: list.msgID, Data: open.Data}); err != nil {
		t.Fatal(err)
	}
	opened := fs.sent[len(fs.sent)-1]
	if _, ok := findButton(opened.kb, "پاسخ"); !ok {
		t.Fatalf("opened thread has no reply button: %+v", opened)
	}
	// Confirmed close actually closes.
	closeData := h.Service.SignCallbackForUser(inst, ownerID, inbox.ActionClose, res.Code)
	_ = h.HandleCallback(ctx, Callback{ID: "c1", FromID: ownerID, ChatID: ownerID, MsgID: origID, Data: closeData})
	confirm, ok := findButton(fs.sent[len(fs.sent)-1].kb, "بله، این گفت‌وگو را ببند")
	if !ok {
		t.Fatal("close confirmation button missing")
	}
	_ = h.HandleCallback(ctx, Callback{ID: "c2", FromID: ownerID, ChatID: ownerID,
		MsgID: fs.sent[len(fs.sent)-1].msgID, Data: confirm.Data})
	if !strings.Contains(fs.edited[len(fs.edited)-1].text, "بسته شد") {
		t.Fatalf("close confirm result: %q", fs.edited[len(fs.edited)-1].text)
	}
}

// Defensive hacker: a button minted for the owner does nothing when
// pressed by another user.
func TestCallbackBoundToUser(t *testing.T) {
	h, fs, token := newHandler(t)
	ctx := context.Background()
	res, err := h.Service.Submit(ctx, inst, token, sender, "پیام", "fa")
	if err != nil {
		t.Fatal(err)
	}
	data := h.Service.SignCallbackForUser(inst, ownerID, inbox.ActionClose, res.Code)
	fs.sent, fs.edited = nil, nil
	_ = h.HandleCallback(ctx, Callback{ID: "x", FromID: 999999, ChatID: 999999, MsgID: 42, Data: data})
	if len(fs.sent) != 0 || len(fs.edited) != 0 {
		t.Fatalf("cross-user button acted: sent=%d edited=%d", len(fs.sent), len(fs.edited))
	}
}
