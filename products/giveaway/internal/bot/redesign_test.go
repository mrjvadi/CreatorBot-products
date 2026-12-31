package bot_test

import (
	"testing"

	"github.com/mrjvadi/products/giveaway/internal/bot"
	"github.com/mrjvadi/products/giveaway/internal/domain"
)

// Redesign: join-wall channels are one button per row; no row wider than 2.
func TestJoinWallOneChannelPerRow(t *testing.T) {
	h := newHarness(domain.PlanPro, false)
	_ = h.b.Handle(h.ctx, bot.Update{UpdateID: 1, ChatID: 100, UserID: 100, Text: "/start"})
	h.click(t, 100, h.callbackData("کمپین‌های فعال"))
	h.click(t, 100, h.callbackData("قرعه‌کشی"))
	card := h.tg.Edited[len(h.tg.Edited)-1]
	wall := 0
	for _, row := range card.Buttons {
		if len(row) > 2 {
			t.Fatalf("row wider than 2: %+v", row)
		}
		for _, btn := range row {
			if btn.URL != "" {
				wall++
				if len(row) != 1 {
					t.Fatalf("join-wall button must be alone in its row: %+v", row)
				}
			}
		}
	}
	if wall == 0 {
		t.Fatal("campaign card has no join-wall channel button")
	}
}
