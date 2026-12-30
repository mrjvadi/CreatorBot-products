package bot

import (
	"context"
	"html"

	"github.com/mrjvadi/platform-sdk-go/textkeys"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// Service keys ({{currency.bitcoin}}, {{news.headlines}}, ...) in texts the
// OWNER wrote. Two flavours, by how the owner's text is sent
// (the bot's own messages are filled by the text book):
//
//   - keyedPlain: the text is sent as plain text (no parse mode).
//   - keyedMarkup: the text is Telegram HTML the owner wrote on purpose; only
//     the inserted values are escaped.
//
// None of these may ever see an end user's input (names, search words,
// messages). Substitute first, insert user values after. A nil client (no bus)
// leaves every text as written and never errors; a slow panel costs at most
// textkeys.Timeout.

func (b *Bot) keyedPlain(ctx context.Context, text string) string {
	return b.keys.Render(ctx, text)
}

func (b *Bot) keyedMarkup(ctx context.Context, text string) string {
	return b.keys.RenderEscaped(ctx, text, html.EscapeString)
}

// maxCaptionUnits is Telegram's caption limit in UTF-16 code units.
const maxCaptionUnits = 1024

func utf16Units(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// keyedRender fills service keys into what a delivery is about to send: the
// owner's captions (plain text) and the signature/trailer. A caption that has
// formatting entities is left as written, because replacing text would shift
// the offsets of every entity after it; so is a result Telegram would refuse
// as too long.
func (b *Bot) keyedRender(ctx context.Context, r *code.Rendered) {
	if b.keys == nil {
		return
	}
	for i := range r.Plans {
		for j := range r.Plans[i].Items {
			it := &r.Plans[i].Items[j]
			if len(it.Entities) > 0 || !textkeys.Has(it.Caption) {
				continue
			}
			if out := b.keyedPlain(ctx, it.Caption); utf16Units(out) <= maxCaptionUnits {
				it.Caption = out
			}
		}
	}
	if textkeys.Has(r.Trailer) {
		if out := b.keyedPlain(ctx, r.Trailer); utf16Units(out) <= 4096 {
			r.Trailer = out
		}
	}
}

// keyedCaption is one item's caption with its keys filled (see keyedRender
// for why captions with entities or an over-long result stay as written).
func (b *Bot) keyedCaption(ctx context.Context, it code.Item) string {
	if b.keys == nil || len(it.CaptionEntities) > 0 || !textkeys.Has(it.Caption) {
		return it.Caption
	}
	if out := b.keyedPlain(ctx, it.Caption); utf16Units(out) <= maxCaptionUnits {
		return out
	}
	return it.Caption
}

// keyedItems returns a copy of items with captions filled in (the originals,
// which are the stored code, are never touched).
func (b *Bot) keyedItems(ctx context.Context, items []code.Item) []code.Item {
	if b.keys == nil {
		return items
	}
	out := append([]code.Item(nil), items...)
	for i := range out {
		out[i].Caption = b.keyedCaption(ctx, out[i])
	}
	return out
}
