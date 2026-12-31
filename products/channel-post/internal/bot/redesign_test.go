package bot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/channel-post/internal/bot"
)

// Redesign: templates are clickable (rebuild in one tap); a forged/foreign
// template id is a stale menu and publishes nothing.
func TestTemplateClickableAndForgedStale(t *testing.T) {
	b, tg, _ := setup(t)
	ctx := context.Background()
	tap := func(id int64, data string) {
		b.Handle(ctx, bot.Update{UpdateID: id, Callback: &bot.Callback{ID: "c", FromID: 1, ChatID: 1, MessageID: 100, Data: data}})
	}
	tap(1, "compose")
	b.Handle(ctx, bot.Update{UpdateID: 2, Message: &bot.Message{MessageID: 11, ChatID: 1, FromID: 1, Text: "پست قالبی"}})
	tap(3, "savetpl")
	tap(4, "templates:0")
	last := tg.Edits[len(tg.Edits)-1].Msg
	var use string
	for _, row := range last.Buttons {
		if len(row) > 2 {
			t.Fatalf("row wider than 2: %+v", row)
		}
		for _, btn := range row {
			if strings.HasPrefix(btn.Key, "usetpl:") {
				use = btn.Key
			}
		}
	}
	if use == "" {
		t.Fatalf("templates screen has no clickable template: %+v", last)
	}
	tap(5, use)
	if got := tg.Edits[len(tg.Edits)-1].Msg.Text; !strings.Contains(got, "قالب") {
		t.Fatalf("use template should land on destination picker: %q", got)
	}
	before := len(tg.Sent)
	tap(6, "usetpl:does-not-exist")
	if len(tg.Sent) != before || !strings.Contains(tg.Edits[len(tg.Edits)-1].Msg.Text, "قدیمی") {
		t.Fatal("forged template id must be stale and send nothing")
	}
}
