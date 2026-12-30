package bot

import (
	"context"
	"errors"
	"slices"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/code"
)

func init() {
	// Before the storage and ordinary renderers: a ref item has no file_id.
	RegisterDeliveryStep(DeliveryStep{Name: "archive_refs", Stage: StageSend, Order: -170, Run: stepArchiveRefs})
}

// allRefs reports whether the code is made only of archive references.
func allRefs(c code.Code) bool {
	return len(c.Items) > 0 && !slices.ContainsFunc(c.Items, func(it code.Item) bool { return it.Kind != code.KindRef })
}

// stepArchiveRefs delivers a code whose items are messages of the archive
// group with copyMessage, so the user gets clean copies and an album stays an
// album. The code's protect setting applies and its signature follows as a
// text message. A copy that fails is told honestly and logged; nothing is
// deleted, because "not found" also means the bot is not in the group yet.
func stepArchiveRefs(ctx context.Context, b *Bot, d *Delivery) {
	if d.ItemsDone || !allRefs(d.Code) {
		return
	}
	d.ItemsDone = true
	cp, ok := b.copier()
	if !ok || !b.refsFromArchive(d.Code) {
		b.archiveFailed(ctx, d, errors.New("archive copy is not available"))
		return
	}
	if err := b.copyRefs(ctx, cp, d); err != nil {
		var ae *tg.APIError
		if errors.As(err, &ae) && ae.IsBlocked() {
			d.Aborted = true
			return
		}
		if errors.As(err, &ae) && ae.IsTooManyRequests() {
			b.limited(ctx, ae.RetryAfter)
		}
		b.archiveFailed(ctx, d, err)
		return
	}
	b.archiveSignature(ctx, d)
}

// refsFromArchive makes sure the bot copies only from the configured group,
// never from a chat id that merely sits in a row.
func (b *Bot) refsFromArchive(c code.Code) bool {
	for _, it := range c.Items {
		if it.Ref.ChatID != b.archive.Group {
			return false
		}
	}
	return true
}

func (b *Bot) copyRefs(ctx context.Context, cp Copier, d *Delivery) error {
	ids := make([]int64, len(d.Code.Items))
	for i, it := range d.Code.Items {
		ids[i] = it.Ref.MessageID
	}
	group := b.archive.Group
	if slices.IsSorted(ids) && len(slices.Compact(slices.Clone(ids))) == len(ids) && len(ids) <= 100 {
		out, err := cp.CopyMessages(ctx, d.Chat, group, ids, d.Code.ProtectContent)
		if err != nil {
			return err
		}
		for _, m := range out {
			d.Sent = append(d.Sent, m.MessageID)
		}
		return nil
	}
	for _, id := range ids {
		m, err := cp.CopyMessage(ctx, d.Chat, group, id, tg.CopyOpts{ProtectContent: d.Code.ProtectContent})
		if err != nil {
			return err
		}
		d.Sent = append(d.Sent, m.MessageID)
	}
	return nil
}

func (b *Bot) archiveSignature(ctx context.Context, d *Delivery) {
	set, _ := b.deliverySettings(ctx)
	r := code.Render(code.RenderInput{Code: d.Code, Settings: set, Fingerprint: b.fingerprint, Downloads: b.totalDeliveries(ctx, d)})
	if r.Trailer == "" {
		return
	}
	if t, ok := b.optSender(); ok {
		if m, err := t.SendMessageOpts(ctx, d.Chat, r.Trailer, tg.SendOpts{ProtectContent: r.Protect}); err == nil {
			d.Sent = append(d.Sent, m.MessageID)
		}
	}
}

func (b *Bot) archiveFailed(ctx context.Context, d *Delivery, err error) {
	b.log.Error("shared archive copy", "slug", d.Code.Slug, "err", err)
	b.noteError(err)
	b.sayKey(ctx, d.Chat, 0, "delivery.archive_gone", nil)
	d.Failed = true
}
