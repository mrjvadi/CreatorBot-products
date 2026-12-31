package bot

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/paid-subscription/internal/i18n"
)

// Redesign: pre-purchase help is reachable from home and edits in place,
// with a way to plans and home (never a dead end).
func TestHelpBeforeBuying(t *testing.T) {
	b, tg, _ := fixture(t)
	ctx := context.Background()
	if err := b.Home(ctx, 42, i18n.FA, 0); err != nil {
		t.Fatal(err)
	}
	home := tg.Sent[len(tg.Sent)-1]
	found := false
	for _, row := range home.Buttons {
		if len(row) > 2 {
			t.Fatalf("row wider than 2: %+v", row)
		}
		for _, btn := range row {
			if strings.Contains(btn.Text, "سؤال قبل از خرید") {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("home has no ask-before-buying button")
	}
	if err := b.HandleCallback(ctx, "cb", 42, 10, i18n.FA, b.Sign(42, "help", "")); err != nil {
		t.Fatal(err)
	}
	help := tg.Edited[len(tg.Edited)-1]
	if !strings.Contains(help.Text, "بعد از پرداخت") || len(help.Buttons) == 0 {
		t.Fatalf("help screen incomplete: %+v", help)
	}
}
