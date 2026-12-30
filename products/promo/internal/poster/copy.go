package poster

import (
	"context"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/promo/internal/banner"
)

// copyTo puts a copy of message msg of chat from into chat. A post whose
// premium emoji may not go out (the banner did not ask for them, or the bot
// cannot post them) is rebuilt from its text without those entities, so it
// goes out with normal emoji instead of failing. Everything else is a plain
// copy, which keeps all formatting.
func (p *Poster) copyTo(ctx context.Context, chat, from, msg int64, c banner.Content, premium bool, o tg.CopyOpts) (tg.MessageID, error) {
	capable := p.premiumCapable(ctx)
	if id, handled, err := p.byHelper(ctx, chat, msg, c, premium && !capable, o); handled {
		return tg.MessageID{MessageID: id}, err
	}
	if !banner.NeedsRebuild(c, premium, capable) {
		return p.tg.CopyMessage(ctx, chat, from, msg, o)
	}
	plain := c.WithoutCustomEmoji()
	if plain.Caption {
		o.CaptionSet, o.Caption, o.CaptionEntities, o.ParseMode = true, plain.Text, entitiesOf(plain.Entities), ""
		return p.tg.CopyMessage(ctx, chat, from, msg, o)
	}
	m, err := p.tg.SendMessageOpts(ctx, chat, plain.Text, tg.SendOpts{CaptionEntities: entitiesOf(plain.Entities), ReplyMarkup: o.ReplyMarkup, ReplyTo: o.ReplyTo})
	return tg.MessageID{MessageID: m.MessageID}, err
}

// premiumCapable is what the last premium check found; a bot that was never
// checked, or a store that cannot say, counts as not capable.
func (p *Poster) premiumCapable(ctx context.Context) bool {
	ok, err := p.st.PremiumCapable(ctx)
	if err != nil {
		p.log.Warn("reading the premium check", "err", err)
		return false
	}
	return ok
}

func entitiesOf(es []banner.Entity) []tg.MessageEntity {
	out := make([]tg.MessageEntity, len(es))
	for i, e := range es {
		out[i] = tg.MessageEntity{Type: e.Type, Offset: e.Offset, Length: e.Length, URL: e.URL, Language: e.Language, CustomEmojiID: e.CustomEmojiID}
	}
	return out
}

// copyReplies copies every reply of b under the main post main, in order; it
// returns the ids it made, and the error that stopped it (the ids made before
// it are still returned).
func (p *Poster) copyReplies(ctx context.Context, chat, main int64, b banner.Banner) ([]int64, error) {
	var ids []int64
	for _, r := range b.Replies {
		m, err := p.copyTo(ctx, chat, b.Source, r.Message, r.Content, b.Premium, tg.CopyOpts{ReplyTo: main})
		if err != nil {
			return ids, err
		}
		ids = append(ids, m.MessageID)
	}
	return ids, nil
}
