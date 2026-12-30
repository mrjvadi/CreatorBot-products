package bot

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/codelink"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// Named links. A link's payload is carried wherever the code's own name would
// be (the join button, the password wait, the payment, «send again»), so every
// later step opens the link again and a revoked link stops there.

type linkStore interface {
	LinkByPayload(ctx context.Context, payload string) (codelink.Link, error)
	NamedLinksOnly(ctx context.Context, id code.ID) (bool, error)
	LinkPeople(ctx context.Context, link, user int64) (taken int, holds bool, err error)
	OpenLink(ctx context.Context, link, user int64, at time.Time) error
	ClaimLinkPlace(ctx context.Context, link, user int64, now time.Time) error
	ReleaseLinkPlace(ctx context.Context, link, user int64) error
	RecordLinkDelivery(ctx context.Context, link, user, delivery int64, at time.Time) error
	DeliveryLink(ctx context.Context, delivery int64) (payload string, viaLink bool, err error)
}

func (b *Bot) links() (linkStore, bool) { return storeAs[linkStore](b) }

type linkKey struct{}

func withLink(ctx context.Context, l codelink.Link) context.Context {
	return context.WithValue(ctx, linkKey{}, l)
}

func linkFrom(ctx context.Context, id code.ID) (codelink.Link, bool) {
	l, ok := ctx.Value(linkKey{}).(codelink.Link)
	return l, ok && l.CodeID == id
}

// isLinkTo reports whether s is a named link of the code.
func (b *Bot) isLinkTo(ctx context.Context, s string, id code.ID) bool {
	ls, ok := b.links()
	if !ok {
		return false
	}
	l, err := ls.LinkByPayload(ctx, s)
	return err == nil && l.CodeID == id
}

// entryOf is how the user reached the code: the link's payload, else its name.
func entryOf(ctx context.Context, c code.Code) code.Slug {
	if l, ok := linkFrom(ctx, c.ID); ok {
		return code.Slug(l.Payload)
	}
	return c.Slug
}

// openEntry finds the code a typed name or start payload leads to: a code's own
// name first, then a named link. It answers the user itself when nothing may be
// opened.
func (b *Bot) openEntry(ctx context.Context, chat, edit, user int64, slug code.Slug) (context.Context, code.Code, bool) {
	c, err := b.store.CodeBySlug(ctx, slug)
	switch {
	case err == nil:
		if b.ownLinkClosed(ctx, c, user) {
			b.sayNotFound(ctx, chat, edit)
			return ctx, c, false
		}
		return ctx, c, true
	case !errors.Is(err, store.ErrNotFound):
		b.log.Error("code lookup", "err", err)
		b.sayKey(ctx, chat, edit, texts.KeyTryLater, nil)
		return ctx, c, false
	}
	ls, ok := b.links()
	if !ok {
		b.sayNotFound(ctx, chat, edit)
		return ctx, c, false
	}
	l, err := ls.LinkByPayload(ctx, string(slug))
	if errors.Is(err, store.ErrNotFound) {
		b.sayNotFound(ctx, chat, edit)
		return ctx, c, false
	}
	if err == nil {
		if !b.linkUsable(ctx, ls, chat, edit, user, l) {
			return ctx, c, false
		}
		c, err = b.store.Code(ctx, l.CodeID)
	}
	if err != nil {
		b.log.Error("link lookup", "err", err)
		b.sayKey(ctx, chat, edit, texts.KeyTryLater, nil)
		return ctx, c, false
	}
	if err := ls.OpenLink(ctx, l.ID, user, b.now()); err != nil {
		b.log.Warn("link open not recorded", "link", l.ID, "err", err)
	}
	return withLink(ctx, l), c, true
}

// ownLinkClosed is true when the code opens only through named links and this
// person did not come through one. Admins and holders of a guardian ticket
// pass. When it cannot be read the link counts as closed.
func (b *Bot) ownLinkClosed(ctx context.Context, c code.Code, user int64) bool {
	ls, ok := b.links()
	if !ok {
		return false
	}
	only, err := ls.NamedLinksOnly(ctx, c.ID)
	if err != nil {
		b.log.Warn("read code link option", "err", err)
		return true
	}
	if !only {
		return false
	}
	if _, ok := b.grantFor(ctx, user, c.Slug); ok {
		return false
	}
	_, err = b.store.Admin(ctx, user)
	return err != nil
}

// linkUsable answers for a link that is off, expired or full; none of those
// texts names the code.
func (b *Bot) linkUsable(ctx context.Context, ls linkStore, chat, edit, user int64, l codelink.Link) bool {
	taken, holds, err := ls.LinkPeople(ctx, l.ID, user)
	if err != nil {
		b.log.Warn("count link people", "link", l.ID, "err", err)
		b.sayKey(ctx, chat, edit, texts.KeyTryLater, nil)
		return false
	}
	switch l.StateFor(b.now(), taken, holds) {
	case codelink.Off:
		b.sayDeadLink(ctx, chat, edit, "link.off")
	case codelink.Expired:
		b.sayDeadLink(ctx, chat, edit, "link.expired")
	case codelink.Full:
		b.sayDeadLink(ctx, chat, edit, "link.full")
	case codelink.OK:
		return true
	}
	return false
}

func (b *Bot) sayDeadLink(ctx context.Context, chat, edit int64, key string) {
	b.ack(ctx, "")
	b.saySupportable(ctx, chat, edit, key)
}

// passwordEntry checks, before a password is tried, that the way the user came
// is still open: a link may have been revoked while the bot waited.
func (b *Bot) passwordEntry(ctx context.Context, chat, user int64, st pendingState) (context.Context, bool) {
	c, err := b.store.Code(ctx, st.codeID)
	if err != nil {
		b.sayKey(ctx, chat, 0, texts.KeyUnavailable, nil)
		return ctx, false
	}
	ls, ok := b.links()
	if !ok {
		return ctx, true
	}
	if st.slug != c.Slug && codelink.ValidPayload(string(st.slug)) {
		l, err := ls.LinkByPayload(ctx, string(st.slug))
		if err != nil || l.CodeID != c.ID {
			b.sayDeadLink(ctx, chat, 0, "link.off")
			return ctx, false
		}
		if !b.linkUsable(ctx, ls, chat, 0, user, l) {
			return ctx, false
		}
		return withLink(ctx, l), true
	}
	if b.ownLinkClosed(ctx, c, user) {
		b.sayNotFound(ctx, chat, 0)
		return ctx, false
	}
	return ctx, true
}

// codeByEntry is the code a button's name or link payload stands for. It opens
// nothing: whatever delivers goes through openEntry.
func (b *Bot) codeByEntry(ctx context.Context, entry code.Slug) (code.Code, error) {
	c, err := b.store.CodeBySlug(ctx, entry)
	ls, ok := b.links()
	if !errors.Is(err, store.ErrNotFound) || !ok {
		return c, err
	}
	l, err := ls.LinkByPayload(ctx, string(entry))
	if err != nil {
		return code.Code{}, err
	}
	return b.store.Code(ctx, l.CodeID)
}

// resendEntry keeps the «send again» button of a message pointing where it
// did when the buttons are redrawn.
func resendEntry(m *tg.Message, slug code.Slug) code.Slug {
	if m == nil || m.ReplyMarkup == nil {
		return slug
	}
	for _, row := range m.ReplyMarkup.InlineKeyboard {
		for _, btn := range row {
			if entry, ok := strings.CutPrefix(btn.CallbackData, "rs:"); ok {
				return code.Slug(entry)
			}
		}
	}
	return slug
}

// ── delivery ───────────────────────────────────────────────────────────────

func init() {
	// After every other step that can refuse, so no place is held for nothing.
	RegisterDeliveryStep(DeliveryStep{Name: "link.place", Stage: StageBefore, Order: 1000, Run: stepLinkPlace})
	RegisterDeliveryStep(DeliveryStep{Name: "link.record", Stage: StageAfter, Order: 910, Run: stepLinkRecord})
}

func stepLinkPlace(ctx context.Context, b *Bot, d *Delivery) {
	l, ok := linkFrom(ctx, d.Code.ID)
	ls, have := b.links()
	if !ok || !have {
		return
	}
	err := ls.ClaimLinkPlace(ctx, l.ID, d.User, b.now())
	if err == nil {
		d.LinkID = l.ID
		return
	}
	d.Skip = true
	b.releaseReserved(ctx, d)
	switch {
	case errors.Is(err, store.ErrLinkOff):
		b.sayDeadLink(ctx, d.Chat, 0, "link.off")
	case errors.Is(err, store.ErrLinkExpired):
		b.sayDeadLink(ctx, d.Chat, 0, "link.expired")
	case errors.Is(err, store.ErrLinkFull):
		b.sayDeadLink(ctx, d.Chat, 0, "link.full")
	default:
		b.log.Error("claim link place", "link", l.ID, "err", err)
		b.sayKey(ctx, d.Chat, 0, texts.KeyTryLater, nil)
	}
}

// releaseLink gives the place back when nothing reached the user.
func (b *Bot) releaseLink(ctx context.Context, d *Delivery) {
	if ls, ok := b.links(); ok && d.LinkID != 0 {
		if err := ls.ReleaseLinkPlace(ctx, d.LinkID, d.User); err != nil {
			b.log.Error("release link place", "link", d.LinkID, "err", err)
		}
		d.LinkID = 0
	}
}

func stepLinkRecord(ctx context.Context, b *Bot, d *Delivery) {
	ls, ok := b.links()
	if !ok || d.LinkID == 0 {
		return
	}
	row := d.DeliveryID
	if row == 0 {
		row = d.ReservedID
	}
	if err := ls.RecordLinkDelivery(ctx, d.LinkID, d.User, row, b.now()); err != nil {
		b.log.Error("record link delivery", "link", d.LinkID, "err", err)
	}
}
