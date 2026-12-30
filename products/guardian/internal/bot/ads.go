package bot

import (
	"context"
	"html"
	"strconv"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/forcejoin"
	kitlang "github.com/mrjvadi/products/kit/lang"
)

// wallItems is what the forced-join step asks of the user: the owner's locks,
// then the ads, each only when its feature is on. A mandatory ad is required
// like a lock; an optional one, and one with no chat behind it, is only
// offered. Ads are decoration: no promo bot, no plan or an expired one means no
// buttons.
func (b *Bot) wallItems(ctx context.Context, on features.Set, tx texts.Set) ([]forcejoin.Item, error) {
	var items []forcejoin.Item
	if on.On(texts.FeatureLock) {
		locks, err := b.st.Locks(ctx)
		if err != nil {
			return nil, err
		}
		items = forcejoin.Items(locks)
		if b.cfg.Reports != nil {
			items = b.cfg.Reports.Waiting(ctx, items)
		}
	}
	if b.cfg.Ads == nil || !on.On(texts.FeatureAds) {
		return items, nil
	}
	for _, a := range b.cfg.Ads.Active(ctx, b.now(), tx.Int(texts.KeyAdMax)) {
		// The URL carries the attribution: as given.
		items = append(items, forcejoin.Item{ChatID: a.ChatID, Title: a.Title, URL: a.URL, Style: a.Style, Optional: !a.Mandatory})
	}
	return items, nil
}

// linkMark stands before a channel's name on its button.
const linkMark = "🔗 "

// joinWall is the buttons of the chats still to join. A chat nobody could check
// has no button: joining it again would not help.
func (b *Bot) joinWall(ctx context.Context, r forcejoin.Result, again string) *tg.InlineKeyboardMarkup {
	r.Unknown = nil
	return b.wall.Keyboard(ctx, r, forcejoin.Words{Prefix: linkMark, Default: b.cfg.Words.Button(ctx, texts.KeyBtnJoinDef),
		Joined: b.cfg.Words.Button(ctx, texts.KeyBtnJoined), Data: again, Style: "success"})
}

// lockBroken tells the admins who manage locks that one cannot be checked.
func (b *Bot) lockBroken(ctx context.Context, it forcejoin.Item) {
	name := it.Title
	if name == "" {
		name = strconv.FormatInt(it.ChatID, 10)
	}
	b.TellLockAdmins(ctx, func(p kitlang.Printer) string {
		return p.T("admin.lock_broken", kitlang.V{"lock": html.EscapeString(name)})
	})
}
