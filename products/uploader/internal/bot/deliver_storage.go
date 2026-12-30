package bot

import (
	"context"
	"errors"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// The storage channel, delivery side (Lane G, P-50).
//
// Two things use the copy:
//
//   - itemFallback: one item could not be sent by file_id. It is copied from
//     the storage channel only when the failure is a dead file_id, or the item
//     belongs to another token. A user who blocked the bot (403) or a rate
//     limit (429) would fail the copy too, so neither ever reaches it.
//   - stepStorageAll: every item of the code is another token's but has a copy
//     (a restore onto a new bot). Trying a file_id that cannot work, one failed
//     request per item, is pointless, so the whole delivery goes by copy, with
//     whole albums kept together by copyMessages when their copies are
//     consecutive.
//
// The bot copies only from the storage channel it is configured with, never
// from a chat id that came out of a row it did not check.

func init() {
	RegisterItemFallback(ItemFallback{Name: "storage", Order: 10, Run: storageFallback})
	// Before Lane B's renderer (-100): when every item needs the copy there is
	// nothing for it to send.
	RegisterDeliveryStep(DeliveryStep{Name: "storage_all", Stage: StageSend, Order: -150, Run: stepStorageAll})
}

// copyable reports whether item it may be copied from storage: it has a copy in
// the configured channel, and either its file_id is dead or it is another
// token's.
func (b *Bot) copyable(it code.Item, chat int64, err error) bool {
	if chat == 0 || !it.Storage.IsSet() || it.Storage.ChatID != chat {
		return false
	}
	var ae *tg.APIError
	if errors.As(err, &ae) {
		if ae.IsBlocked() || ae.IsTooManyRequests() {
			return false
		}
		return ae.IsBadFileID() || it.TokenFingerprint != b.fingerprint
	}
	return err == nil && it.TokenFingerprint != b.fingerprint
}

// goneMessage reports Telegram saying the source message no longer exists.
func goneMessage(err error) bool {
	var ae *tg.APIError
	if !errors.As(err, &ae) || ae.Code != 400 {
		return false
	}
	d := strings.ToLower(ae.Description)
	return strings.Contains(d, "message to copy not found") || strings.Contains(d, "message_id_invalid")
}

// noteCopy records how copying one item from the storage channel went. It
// NEVER deletes the reference: "message to copy not found" also means the bot
// is not an admin of the channel yet, the channel was swapped, or Telegram had
// a hiccup, and the reference is the only pointer to the customer's file. A
// failure only stamps the item (the storage page shows it and the owner may
// forget it on purpose); a success clears the stamp.
func (b *Bot) noteCopy(ctx context.Context, codeID code.ID, it code.Item, ok bool) {
	ss, has := storeAs[storageStore](b)
	if !has {
		return
	}
	if err := ss.NoteStorageCopy(ctx, string(codeID), it.Position, ok); err != nil {
		b.log.Warn("note storage copy", "err", err)
		return
	}
	if !ok {
		b.log.Warn("storage copy not readable; the reference is kept", "message", it.Storage.MessageID, "position", it.Position)
	}
}

func storageFallback(ctx context.Context, b *Bot, d *Delivery, it code.Item, err error) (tg.Message, bool) {
	chat := b.storageChat(ctx)
	if !b.copyable(it, chat, err) {
		return tg.Message{}, false
	}
	cp, ok := b.copier()
	if !ok {
		return tg.Message{}, false
	}
	res, cerr := cp.CopyMessage(ctx, d.Chat, it.Storage.ChatID, it.Storage.MessageID, tg.CopyOpts{ProtectContent: d.Code.ProtectContent})
	if cerr != nil {
		if goneMessage(cerr) {
			b.noteCopy(ctx, d.Code.ID, it, false)
		} else {
			b.log.Warn("copy from storage", "slug", d.Code.Slug, "position", it.Position, "err", cerr)
		}
		return tg.Message{}, false
	}
	b.noteCopy(ctx, d.Code.ID, it, true)
	return tg.Message{MessageID: res.MessageID, Chat: tg.Chat{ID: d.Chat}}, true
}

// stepStorageAll delivers a code whose every item is another token's but has a
// storage copy.
func stepStorageAll(ctx context.Context, b *Bot, d *Delivery) {
	if d.ItemsDone || len(d.Code.Items) == 0 {
		return
	}
	chat := b.storageChat(ctx)
	if chat == 0 {
		return
	}
	for _, it := range d.Code.Items {
		if it.TokenFingerprint == b.fingerprint || !it.Storage.IsSet() || it.Storage.ChatID != chat {
			return // a mixed code: the ordinary renderer and the per-item fallback handle it
		}
	}
	cp, ok := b.copier()
	if !ok {
		return
	}
	set, _ := b.deliverySettings(ctx)
	downloads := 0
	if set.SignatureOn && strings.Contains(set.Signature, "{downloads}") {
		downloads = b.totalDeliveries(ctx, d)
	}
	r := code.Render(code.RenderInput{Code: d.Code, Settings: set, Fingerprint: b.fingerprint, Downloads: downloads})
	b.keyedRender(ctx, &r)
	d.ItemsDone = true

	fail := func(err error, it code.Item) {
		var ae *tg.APIError
		switch {
		case errors.As(err, &ae) && ae.IsBlocked():
			d.Aborted = true
			return
		case errors.As(err, &ae) && ae.IsTooManyRequests():
			b.limited(ctx, ae.RetryAfter)
		}
		if goneMessage(err) {
			b.noteCopy(ctx, d.Code.ID, it, false)
			b.sayKey(ctx, d.Chat, 0, "delivery.storage_gone", nil)
		} else {
			b.log.Error("copy files", "slug", d.Code.Slug, "err", err)
			b.noteError(err)
			b.sayKey(ctx, d.Chat, 0, "text.send_failed", nil)
		}
		d.Failed = true
	}

	for _, p := range r.Plans {
		if p.Album && albumByCopy(p) {
			ids := make([]int64, len(p.Items))
			for i, pi := range p.Items {
				ids[i] = pi.Src.Storage.MessageID
			}
			out, err := cp.CopyMessages(ctx, d.Chat, chat, ids, r.Protect)
			if err == nil {
				for _, m := range out {
					d.Sent = append(d.Sent, m.MessageID)
				}
				for _, pi := range p.Items {
					b.noteCopy(ctx, d.Code.ID, pi.Src, true)
				}
				continue
			}
			if !goneMessage(err) {
				fail(err, p.Items[0].Src)
				return
			}
			// One of the copies is gone: find which by going item by item.
		}
		for _, pi := range p.Items {
			o := tg.CopyOpts{ProtectContent: r.Protect, ShowCaptionAbove: pi.CaptionAbove}
			if pi.Caption != pi.Src.Caption { // the signature was added: the copy must say so
				o.CaptionSet, o.Caption = true, pi.Caption
				for _, e := range pi.Entities {
					o.CaptionEntities = append(o.CaptionEntities, tg.MessageEntity{Type: e.Type, Offset: e.Offset, Length: e.Length, URL: e.URL, Language: e.Language, CustomEmojiID: e.CustomEmojiID})
				}
			}
			m, err := cp.CopyMessage(ctx, d.Chat, chat, pi.Src.Storage.MessageID, o)
			if err != nil {
				fail(err, pi.Src)
				return
			}
			d.Sent = append(d.Sent, m.MessageID)
			b.noteCopy(ctx, d.Code.ID, pi.Src, true)
		}
	}
	if r.Trailer != "" {
		if t, ok := b.optSender(); ok {
			if m, err := t.SendMessageOpts(ctx, d.Chat, r.Trailer, tg.SendOpts{ProtectContent: r.Protect}); err == nil {
				d.Sent = append(d.Sent, m.MessageID)
			}
		}
	}
}

// albumByCopy reports whether a whole album can go through copyMessages: the
// copies are consecutive messages of one channel (so Telegram keeps them
// grouped) and the plan did not change the last caption (copyMessages cannot
// override one).
func albumByCopy(p code.Plan) bool {
	for i, pi := range p.Items {
		if pi.Caption != pi.Src.Caption {
			return false
		}
		if i > 0 && pi.Src.Storage.MessageID != p.Items[i-1].Src.Storage.MessageID+1 {
			return false
		}
	}
	return true
}
