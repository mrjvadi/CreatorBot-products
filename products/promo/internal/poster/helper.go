package poster

import (
	"context"
	"fmt"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/helper"
)

// Helper sends a post through a platform helper bot; *helper.Engine
// implements it.
type Helper interface {
	Post(ctx context.Context, r helper.Request) (id int64, handled bool, err error)
	// Made reports whether a helper made this message for us.
	Made(chat, message int64) bool
}

// UseHelper turns on sending through helpers. Call before any job runs.
func (p *Poster) UseHelper(h Helper) { p.helper = h }

type jobKey struct{}

// byHelper sends a post through a helper when the banner wants premium emoji
// our own bot cannot send, in the text or on a button. handled is false when
// our own bot is the one to send it.
func (p *Poster) byHelper(ctx context.Context, chat, msg int64, c banner.Content, wanted bool, o tg.CopyOpts) (int64, bool, error) {
	if !wanted || p.helper == nil || !c.HasCustomEmoji() && !hasIcons(o.ReplyMarkup) {
		return 0, false, nil
	}
	job, ok := ctx.Value(jobKey{}).(int64)
	if !ok {
		return 0, false, nil // without a job there is no id to repeat safely
	}
	return p.helper.Post(ctx, helper.Request{ID: fmt.Sprintf("job:%d:%d:%d", job, chat, msg), Chat: chat, Content: c,
		Buttons: o.ReplyMarkup, ReplyTo: o.ReplyTo})
}

func hasIcons(kb *tg.InlineKeyboardMarkup) bool {
	if kb == nil {
		return false
	}
	for _, row := range kb.InlineKeyboard {
		for _, b := range row {
			if b.IconCustomEmojiID != "" {
				return true
			}
		}
	}
	return false
}

// helperMade reports whether a channel post is a helper's post of our own.
func (p *Poster) helperMade(chat, message int64) bool {
	return p.helper != nil && p.helper.Made(chat, message)
}
