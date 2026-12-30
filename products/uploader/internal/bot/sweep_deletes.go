package bot

import (
	"context"
	"errors"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/botcopy"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// sweepDeletes removes the files of deliveries whose time has come. A message
// that could not be deleted for a passing reason (rate limit, server error,
// network) stays on the delivery and is tried again on the next pass.
func (b *Bot) sweepDeletes(ctx context.Context) {
	pending, err := b.store.PendingDelete(ctx, 100)
	if err != nil {
		b.log.Warn("pending deletes", "err", err)
		return
	}
	for _, p := range pending {
		remaining, limited := b.deleteMessages(ctx, p)
		if err := b.store.KeepMessages(ctx, p.DeliveryID, remaining); err != nil {
			b.log.Warn("mark deleted", "delivery", p.DeliveryID, "err", err)
			continue
		}
		if len(remaining) == 0 && p.NeedsNotice {
			b.postResendNotice(ctx, p)
		}
		if limited {
			return // Telegram asked us to slow down; the rest wait for the next pass
		}
	}
}

// deleteMessages returns the ids still to delete, and whether Telegram asked
// for a pause (in which case it has been honoured and the pass should end).
func (b *Bot) deleteMessages(ctx context.Context, p store.PendingDelete) (remaining []int64, limited bool) {
	for i, mid := range p.MessageIDs {
		err := b.tg.DeleteMessage(ctx, p.TelegramID, mid)
		if err == nil {
			continue
		}
		var apiErr *tg.APIError
		if errors.As(err, &apiErr) && apiErr.IsTooManyRequests() {
			b.limited(ctx, apiErr.RetryAfter)
			return append(remaining, p.MessageIDs[i:]...), true
		}
		if retryableDelete(err) {
			b.log.Warn("auto-delete will be retried", "user", p.TelegramID, "message", mid, "err", err)
			remaining = append(remaining, mid)
			continue
		}
		// Already deleted ("message to delete not found"), too old, or the chat
		// is gone: trying again changes nothing.
		b.log.Info("auto-delete", "user", p.TelegramID, "message", mid, "err", err)
	}
	return remaining, false
}

// retryableDelete is true for a failure that says nothing about the message:
// a server error or a network error. A definite answer from Telegram that the
// message cannot be deleted (including "not found") is final.
func retryableDelete(err error) bool {
	var apiErr *tg.APIError
	if !errors.As(err, &apiErr) {
		return true
	}
	return apiErr.Code >= 500
}

// postResendNotice posts the one short message that carries the send-again
// button when the button was on a file that is now gone.
func (b *Bot) postResendNotice(ctx context.Context, p store.PendingDelete) {
	entry := string(p.Slug)
	if ls, ok := b.links(); ok {
		payload, viaLink, err := ls.DeliveryLink(ctx, p.DeliveryID)
		if err != nil || (viaLink && payload == "") {
			return // the link is gone (or unreadable): no button that would open the code another way
		}
		if viaLink {
			entry = payload
		}
	}
	data := "rs:" + entry
	if len(data) > 64 {
		return
	}
	ok, err := b.store.ClaimResendNotice(ctx, p.DeliveryID)
	if err != nil || !ok {
		if err != nil {
			b.log.Warn("claim resend notice", "delivery", p.DeliveryID, "err", err)
		}
		return
	}
	kb := &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{
		{{Text: b.label(ctx, "btn.resend"), CallbackData: data}},
	}}
	kb = botcopy.Arranged(ctx, b.words, "delivery.resend_gone", kb)
	err = b.words.Say(ctx, p.TelegramID, "delivery.resend_gone", nil, func(html string) error {
		_, err := b.tg.SendMessage(ctx, p.TelegramID, html, kb)
		return err
	})
	if err != nil {
		b.log.Info("resend notice", "user", p.TelegramID, "err", err)
	}
}
