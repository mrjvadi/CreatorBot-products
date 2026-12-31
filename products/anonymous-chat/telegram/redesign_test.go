package telegram

import (
	"context"
	"testing"
)

// Redesign: welcome offers compose AND cancel (no forced first step).
func TestWelcomeHasComposeAndCancel(t *testing.T) {
	h, fs, token := newHandler(t)
	if err := h.HandleStart(context.Background(), Message{FromID: sender, ChatID: sender, StartArg: "ask_" + token}); err != nil {
		t.Fatal(err)
	}
	if len(fs.sent) != 1 {
		t.Fatalf("welcome sent=%d", len(fs.sent))
	}
	if _, ok := findButton(fs.sent[0].kb, "نوشتن پیام ناشناس"); !ok {
		t.Fatal("welcome has no compose button")
	}
	if _, ok := findButton(fs.sent[0].kb, "لغو"); !ok {
		t.Fatal("welcome has no cancel button")
	}
	for _, row := range fs.sent[0].kb {
		if len(row) > 2 {
			t.Fatalf("row wider than 2: %+v", row)
		}
	}
}
