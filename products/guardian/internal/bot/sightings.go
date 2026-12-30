package bot

import (
	"context"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/kit/features"
)

// Sighter is told that a user was shown ad buttons. Saw must not block;
// *promoplan.Reporter implements it.
type Sighter interface {
	Saw(user int64, buttons []linkv1.PlanButton)
}

// saw reports the ads whose buttons are in the keyboard just delivered.
func (b *Bot) saw(ctx context.Context, on features.Set, tx texts.Set, user int64, kb *tg.InlineKeyboardMarkup) {
	if b.cfg.Sightings == nil || b.cfg.Ads == nil || kb == nil || !on.On(texts.FeatureAdSightings) {
		return
	}
	shown := map[string]bool{}
	for _, row := range kb.InlineKeyboard {
		for _, button := range row {
			shown[button.URL] = true
		}
	}
	var ads []linkv1.PlanButton
	for _, a := range b.cfg.Ads.Active(ctx, b.now(), tx.Int(texts.KeyAdMax)) {
		if shown[a.URL] {
			ads = append(ads, a)
		}
	}
	if len(ads) > 0 {
		b.cfg.Sightings.Saw(user, ads)
	}
}
