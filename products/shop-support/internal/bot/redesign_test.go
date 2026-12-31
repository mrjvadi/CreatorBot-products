package bot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/shop-support/internal/bot"
)

// Redesign: product search in chat + cart rows never wider than 2 buttons.
func TestSearchAndCartRows(t *testing.T) {
	f := newFixture(t)
	f.tap("v1:search")
	f.upd++
	f.bot.Handle(context.Background(), bot.Update{UpdateID: f.upd, InstanceID: "shop-a",
		ChatID: 42, UserID: 42, LangCode: "fa", Text: "اشتراک"})
	if len(f.sender.Sent) == 0 {
		t.Fatal("search sent no results message")
	}
	res := f.sender.Sent[len(f.sender.Sent)-1].Msg
	if findCallback(res, "v1:prod:") == "" {
		t.Fatalf("search results have no product button: %+v", res)
	}
	f.upd++
	f.bot.Handle(context.Background(), bot.Update{UpdateID: f.upd, InstanceID: "shop-a",
		ChatID: 42, UserID: 42, LangCode: "fa", Text: "/start"})
	f.tap("v1:add:" + f.prod.ID)
	f.tap("v1:cart")
	cart := lastEdit(t, f)
	for _, row := range cart.Keyboard {
		if len(row) > 2 {
			t.Fatalf("cart row wider than 2: %+v", row)
		}
	}
	if !strings.Contains(cart.Text, "سبد") {
		t.Fatalf("cart text: %q", cart.Text)
	}
}
