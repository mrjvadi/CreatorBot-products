package bot

import (
	"context"
	"errors"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/uploader/internal/botcopy"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// Every message a person who is not an admin reads is a declared text
// (internal/botcopy) and goes out through say, so the owner's wording is what
// they see and one Telegram refuses is replaced by the default.

// say sends (or edits into editMsg) the text of key with kb under it. tail is
// what the bot itself writes below the owner's words (a list, a history), as
// HTML. It returns the message now showing the text, 0 when nothing could be
// sent.
func (b *Bot) say(ctx context.Context, chat, editMsg int64, key string, vals bottext.Values, kb *tg.InlineKeyboardMarkup, tail string) int64 {
	var (
		id   int64
		last string
	)
	kb = botcopy.Arranged(ctx, b.words, key, kb)
	err := b.words.Say(ctx, chat, key, vals, func(html string) error {
		if tail != "" {
			html += "\n\n" + tail
		}
		last = html
		var err error
		id, err = b.push(ctx, chat, editMsg, html, kb)
		return err
	})
	if isParseError(err) {
		// The default wording (or the bot's own tail) was refused too.
		id, err = b.pushPlain(ctx, chat, last, kb)
	}
	if err != nil {
		b.sendFailedTo(ctx, chat, err)
		return 0
	}
	return id
}

// push edits editMsg into text, or sends it as a new message.
func (b *Bot) push(ctx context.Context, chat, editMsg int64, text string, kb *tg.InlineKeyboardMarkup) (int64, error) {
	if editMsg != 0 {
		// "message is not modified" and friends: fall through to a new one.
		if err := b.tg.EditMessageText(ctx, chat, editMsg, text, kb); err == nil {
			return editMsg, nil
		}
	}
	m, err := b.tg.SendMessage(ctx, chat, text, kb)
	return m.MessageID, err
}

// pushPlain sends the same words without markup, so a person never gets silence.
func (b *Bot) pushPlain(ctx context.Context, chat int64, text string, kb *tg.InlineKeyboardMarkup) (int64, error) {
	b.log.Error("send: HTML rejected, retrying as plain text", "cmd", cmdFromCtx(ctx), "chat", chat)
	os, ok := b.optSender()
	if !ok {
		return 0, errors.New("bot: the message was refused")
	}
	m, err := os.SendMessageOpts(ctx, chat, plainText(text), tg.SendOpts{ReplyMarkup: kb})
	return m.MessageID, err
}

// sendFailedTo is what a failed send leads to.
func (b *Bot) sendFailedTo(ctx context.Context, chat int64, err error) {
	var apiErr *tg.APIError
	if errors.As(err, &apiErr) {
		switch {
		case apiErr.IsBlocked():
			_ = b.store.MarkBlocked(ctx, chat)
			return
		case apiErr.IsTooManyRequests():
			b.limited(ctx, apiErr.RetryAfter)
		}
	}
	b.log.Warn("send", "chat", chat, "err", err)
	b.noteError(err)
}

// word is a toast: the text of key without styles.
func (b *Bot) word(ctx context.Context, key string) string { return b.words.Words(ctx, key, nil) }

// toast answers a button press with the text of key in a popup.
func (b *Bot) toast(ctx context.Context, key string) CallbackAnswer {
	return CallbackAnswer{Text: b.word(ctx, key), Alert: true}
}

// label is the owner's words for a declared button.
func (b *Bot) label(ctx context.Context, key string) string { return b.words.Button(ctx, key) }

// panelOwned reports whether the panel's texts page, not this setting, says
// what the text is.
func (b *Bot) panelOwned(ctx context.Context, setting string) bool {
	key, ok := texts.BotKey(setting)
	return ok && b.value(ctx, texts.OwnPrefix+key) != ""
}
