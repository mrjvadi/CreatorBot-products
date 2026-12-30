package bot

import (
	"context"
	"errors"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/sendplan"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// Delivery rendering (Lane B): albums, caption entities, protect_content,
// video covers, show_caption_above_media, the signature, the auto-delete
// notice and the total cap. It plugs into the pipeline of deliver.go with
// three steps and changes nothing about who gets a file; that is the gate's.

// The store methods this lane adds. Declared here, asserted where used (see
// storeAs), so the core Store interface does not grow.
type deliverySettingsStore interface {
	DeliverySettings(ctx context.Context) (code.DeliverySettings, error)
	SaveDeliverySettings(ctx context.Context, v code.DeliverySettings) error
}

type capStore interface {
	ReserveDelivery(ctx context.Context, id code.ID, telegramID int64) (int64, error)
	ReleaseDelivery(ctx context.Context, deliveryID int64) error
	SetDeliveryRecord(ctx context.Context, deliveryID int64, r store.DeliveryRecord) error
	CodeDeliveries(ctx context.Context, id code.ID) (int, error)
}

type previewStore interface {
	PreviewChats(ctx context.Context) ([]store.PreviewChat, error)
	AddPreviewChat(ctx context.Context, chatID int64, title string) error
	RemovePreviewChat(ctx context.Context, chatID int64) error
}

const (
	msgCapReached = texts.DefaultCapReached
)

func init() {
	// The cap is the last "may we deliver at all" question: every cheaper
	// step that could say no runs before it, so a place is only taken for a
	// delivery that is going ahead.
	RegisterDeliveryStep(DeliveryStep{Name: "cap", Stage: StageBefore, Order: 900, Run: stepCap})
	RegisterDeliveryStep(DeliveryStep{Name: "render", Stage: StageSend, Order: -100, Run: stepRender})
	RegisterDeliveryStep(DeliveryStep{Name: "warn_custom", Stage: StageAfter, Order: 90, Run: stepWarnCustom})
}

// deliverySettings reads the instance's delivery settings; ok is false when
// the wired store has none or the read failed (the caller then renders with
// the defaults, which is exactly the pre-Lane-B behaviour).
func (b *Bot) deliverySettings(ctx context.Context) (code.DeliverySettings, bool) {
	ss, ok := storeAs[deliverySettingsStore](b)
	if !ok {
		return code.DeliverySettings{}, false
	}
	s, err := ss.DeliverySettings(ctx)
	if err != nil {
		b.log.Warn("delivery settings", "err", err)
		return code.DeliverySettings{}, false
	}
	return s, true
}

// applyNewCodeDefaults gives a code about to be created the instance's
// default forward lock and auto-delete (P-42, P-43).
func (b *Bot) applyNewCodeDefaults(ctx context.Context, c code.Code) code.Code {
	if s, ok := b.deliverySettings(ctx); ok {
		return s.ApplyDefaults(c)
	}
	return c
}

// ── the total cap ──────────────────────────────────────────────────────────

func stepCap(ctx context.Context, b *Bot, d *Delivery) {
	if d.Code.Gates.MaxTotalDeliveries <= 0 {
		return
	}
	cs, ok := storeAs[capStore](b)
	if !ok {
		// A cap that cannot be enforced must not be skipped: fail closed.
		b.sayKey(ctx, d.Chat, 0, texts.KeyUnavailable, nil)
		d.Skip = true
		return
	}
	id, err := cs.ReserveDelivery(ctx, d.Code.ID, d.User)
	switch {
	case err == nil:
		d.ReservedID = id
	case errors.Is(err, store.ErrCapReached):
		b.saySupportable(ctx, d.Chat, 0, texts.KeyCapReached)
		d.Skip = true
	default:
		b.log.Error("reserve delivery", "slug", d.Code.Slug, "err", err)
		b.noteError(err)
		b.sayKey(ctx, d.Chat, 0, texts.KeyTryLater, nil)
		d.Skip = true
	}
}

// releaseReserved gives a reserved place back when nothing was delivered.
func (b *Bot) releaseReserved(ctx context.Context, d *Delivery) {
	if d.ReservedID == 0 {
		return
	}
	if cs, ok := storeAs[capStore](b); ok {
		if err := cs.ReleaseDelivery(ctx, d.ReservedID); err != nil {
			b.log.Error("release delivery", "slug", d.Code.Slug, "err", err)
		}
	}
	d.ReservedID = 0
}

// finishReserved completes a reserved delivery row with the messages sent.
func finishReserved(ctx context.Context, b *Bot, d *Delivery, rec store.DeliveryRecord) {
	if len(rec.Files) == 0 && len(rec.Carriers) == 0 {
		return
	}
	cs, ok := storeAs[capStore](b)
	if !ok {
		return
	}
	if err := cs.SetDeliveryRecord(ctx, d.ReservedID, rec); err != nil {
		b.log.Error("record delivery messages", "slug", d.Code.Slug, "err", err)
	}
}

// ── sending ────────────────────────────────────────────────────────────────

func stepRender(ctx context.Context, b *Bot, d *Delivery) {
	if d.ItemsDone {
		return // an earlier step (storage copy, archive copy) delivered everything
	}
	t, ok := b.optSender()
	if !ok {
		return // a Telegram without send options: the core step sends plainly
	}
	set, _ := b.deliverySettings(ctx)
	downloads := 0
	if set.SignatureOn && strings.Contains(set.Signature, "{downloads}") {
		downloads = b.totalDeliveries(ctx, d)
	}
	r := code.Render(code.RenderInput{
		Code: d.Code, Settings: set, Fingerprint: b.fingerprint, Downloads: downloads,
	})
	b.keyedRender(ctx, &r)
	res := sendplan.Send(ctx, t, d.Chat, r, func(ctx context.Context, it code.Item, err error) (tg.Message, bool) {
		for _, f := range itemFallbacks {
			if m, ok := f.Run(ctx, b, d, it, err); ok {
				return m, true
			}
		}
		return tg.Message{}, false
	})
	d.Sent = append(d.Sent, res.IDs...)
	d.ItemsDone = true
	if res.Err == nil {
		return
	}
	var apiErr *tg.APIError
	if errors.As(res.Err, &apiErr) && apiErr.IsBlocked() {
		d.Aborted = true // they will not see anything we say either
		return
	}
	if errors.As(res.Err, &apiErr) && apiErr.IsTooManyRequests() {
		b.limited(ctx, apiErr.RetryAfter)
	}
	b.log.Error("send files", "slug", d.Code.Slug, "err", res.Err)
	b.noteError(res.Err)
	b.saySendFailed(ctx, d.Chat, entryOf(ctx, d.Code))
	d.Failed = true
}

// totalDeliveries is the number {downloads} shows: every delivery of the code
// so far, this one included.
func (b *Bot) totalDeliveries(ctx context.Context, d *Delivery) int {
	cs, ok := storeAs[capStore](b)
	if !ok {
		return 0
	}
	n, err := cs.CodeDeliveries(ctx, d.Code.ID)
	if err != nil {
		return 0
	}
	if d.ReservedID == 0 {
		n++ // not recorded yet
	}
	return n
}

// ── the auto-delete notice ─────────────────────────────────────────────────

// stepWarnCustom replaces the core notice with the renter's: their text, an
// off switch, and a "keep it" switch that leaves the notice out of the
// messages auto-delete removes. It runs before the core step and marks the
// notice handled, so the core one only speaks when settings were unreadable.
func stepWarnCustom(ctx context.Context, b *Bot, d *Delivery) {
	if d.Verdict.AutoDeleteAfter <= 0 {
		return
	}
	set, ok := b.deliverySettings(ctx)
	if !ok {
		return
	}
	d.WarnDone = true
	if set.WarnOff {
		return
	}
	before := len(d.Sent)
	b.sayWarn(ctx, d)
	if set.WarnKeep {
		d.Sent = d.Sent[:before]
	}
}
