package bot

import (
	"context"
	"time"

	"github.com/mrjvadi/products/uploader/internal/viewad"
)

// The banner before the files. It is a send step ahead of every other, so the
// user sees it first; it never adds to Sent (it is not a delivery, and the
// auto-delete sweep must not count or remove it) and it never sets Failed or
// Skip: whatever happens here, the files go out.

func init() {
	RegisterDeliveryStep(DeliveryStep{Name: "view_ad", Stage: StageSend, Order: -200, Run: stepViewAd})
}

func stepViewAd(ctx context.Context, b *Bot, d *Delivery) {
	if b.views == nil || d.Chat != d.User || d.User <= 0 {
		return // only a private chat gets a banner
	}
	sh, ok := b.viewShower()
	if !ok {
		return
	}
	sh.show(ctx, b.views.Views(), d.Chat, d.User)
}

// viewShower builds the shower over the bot's own pieces. It reports false when
// the wired Telegram cannot send with options.
func (b *Bot) viewShower() (*viewShower, bool) {
	o, ok := b.optSender()
	if !ok {
		return nil, false
	}
	return &viewShower{
		tg: o, memory: b.replay, now: b.now, log: b.log,
		cooldown: func(ctx context.Context) time.Duration {
			raw, _ := b.store.Setting(ctx, viewad.SettingCooldown) // unreadable: the default
			return viewad.ParseCooldown(raw)
		},
		report: b.reportView,
	}, true
}
