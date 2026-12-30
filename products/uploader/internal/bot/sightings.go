package bot

import (
	"context"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/switches"
)

// Sighter is told that a user was shown ad buttons. Saw must not block;
// *promoplan.Reporter implements it.
type Sighter interface {
	Saw(user int64, buttons []linkv1.PlanButton)
}

// saw reports the ads whose buttons are in the message just delivered;
// delivered is its id, 0 when nothing reached the user.
func (b *Bot) saw(ctx context.Context, user, delivered int64, kb *tg.InlineKeyboardMarkup) {
	if b.sightings == nil || delivered == 0 || kb == nil {
		return
	}
	if r, ok := storeAs[switches.Reader](b); ok && !switches.On(ctx, r, b.log, switches.AdSightings) {
		return
	}
	shown := map[string]bool{}
	for _, row := range kb.InlineKeyboard {
		for _, button := range row {
			shown[button.URL] = true
		}
	}
	var ads []linkv1.PlanButton
	for _, a := range b.activeAds(ctx) {
		if a.URL != "" && shown[a.URL] {
			ads = append(ads, a)
		}
	}
	if len(ads) > 0 {
		b.sightings.Saw(user, ads)
	}
}
