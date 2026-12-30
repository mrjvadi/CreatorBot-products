package bot

import (
	"context"
	"errors"
	"fmt"
	"html"
	"sort"
	"strconv"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/gate"
	"github.com/mrjvadi/products/uploader/internal/sendplan"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

// The delivery pipeline. A verdict of "allowed" becomes a Delivery that passes
// through steps in three stages:
//
//	StageBefore  decide whether to deliver at all (spam throttle, global cap)
//	StageSend    put the code's items in the user's chat
//	StageAfter   things that follow the files (warning, buttons, the record)
//
// The core registers three steps: "items" (send each item with plain SendFile),
// "warn" (the auto-delete notice) and "record" (the delivery row). Lanes add
// theirs from their own files:
//
//	B  a StageSend step with Order < 0 that sends albums/captions/covers and
//	   sets d.ItemsDone, so the core "items" step does nothing;
//	D  a StageAfter step with Order in (0, 900) for the buttons under the file;
//	G  an ItemFallback for items whose file_id died.
//
// Steps in a stage run in ascending Order, ties by Name.

// Delivery is the state one delivery carries through the pipeline.
type Delivery struct {
	Chat    int64
	User    int64
	Code    code.Code
	Verdict gate.Verdict

	// Sent are the ids of messages sent for this delivery. They are what
	// auto-delete removes later, so a step that sends something the user
	// should not keep appends it here.
	Sent []int64

	// Carriers are messages that hold the "send again" button. They are never
	// auto-deleted, so the user can always ask for the files again.
	Carriers []int64

	// ResendOn is set when the send-again button is on for this delivery.
	ResendOn bool

	// ItemsDone is set by a step that has sent the code's items itself.
	ItemsDone bool

	// Skip stops the delivery before anything is sent. The step that sets it
	// has already told the user why.
	Skip bool

	// Failed marks that sending an item failed; the user was told.
	Failed bool

	// Aborted means nothing more may be said or recorded (the user blocked the
	// bot).
	Aborted bool

	// ReservedID is a delivery row already written for this delivery (Lane B's
	// total cap takes its place before sending). The record step completes it
	// instead of inserting a second one.
	ReservedID int64

	// LinkID is the named link whose place this delivery holds, and
	// DeliveryID the row the record step wrote.
	LinkID     int64
	DeliveryID int64

	// WarnDone is set by a step that has handled the auto-delete notice (sent
	// it, or decided there is none), so the core "warn" step stays quiet.
	WarnDone bool
}

// DeliveryStage orders the pipeline.
type DeliveryStage int

// The stages.
const (
	StageBefore DeliveryStage = iota
	StageSend
	StageAfter
)

// DeliveryStep is one step.
type DeliveryStep struct {
	Name  string
	Stage DeliveryStage
	Order int
	Run   func(ctx context.Context, b *Bot, d *Delivery)
}

var deliverySteps []DeliveryStep

// RegisterDeliveryStep adds a step.
func RegisterDeliveryStep(s DeliveryStep) {
	if s.Name == "" || s.Run == nil || s.Stage < StageBefore || s.Stage > StageAfter {
		panic("bot: a delivery step needs a name, a stage and a Run")
	}
	for _, o := range deliverySteps {
		if o.Name == s.Name {
			panic(fmt.Sprintf("bot: delivery step %q is registered twice", s.Name))
		}
	}
	deliverySteps = append(deliverySteps, s)
	sort.SliceStable(deliverySteps, func(i, j int) bool {
		a, c := deliverySteps[i], deliverySteps[j]
		if a.Stage != c.Stage {
			return a.Stage < c.Stage
		}
		if a.Order != c.Order {
			return a.Order < c.Order
		}
		return a.Name < c.Name
	})
}

// ItemFallback is asked when sending an item failed. If it can deliver the
// item some other way (Lane G: copyMessage from the storage channel) it
// returns the sent message and true.
type ItemFallback struct {
	Name  string
	Order int
	Run   func(ctx context.Context, b *Bot, d *Delivery, it code.Item, err error) (tg.Message, bool)
}

var itemFallbacks []ItemFallback

// RegisterItemFallback adds a fallback.
func RegisterItemFallback(f ItemFallback) {
	if f.Name == "" || f.Run == nil {
		panic("bot: an item fallback needs a name and a Run")
	}
	for _, o := range itemFallbacks {
		if o.Name == f.Name {
			panic(fmt.Sprintf("bot: item fallback %q is registered twice", f.Name))
		}
	}
	itemFallbacks = append(itemFallbacks, f)
	sort.SliceStable(itemFallbacks, func(i, j int) bool {
		if itemFallbacks[i].Order != itemFallbacks[j].Order {
			return itemFallbacks[i].Order < itemFallbacks[j].Order
		}
		return itemFallbacks[i].Name < itemFallbacks[j].Name
	})
}

func init() {
	RegisterDeliveryStep(DeliveryStep{Name: "items", Stage: StageSend, Order: 0, Run: stepItems})
	RegisterDeliveryStep(DeliveryStep{Name: "warn", Stage: StageAfter, Order: 100, Run: stepWarn})
	RegisterDeliveryStep(DeliveryStep{Name: "record", Stage: StageAfter, Order: 900, Run: stepRecord})
}

// deliver sends the files and records that it did.
func (b *Bot) deliver(ctx context.Context, chatID, user int64, c code.Code, v gate.Verdict) {
	if c.FromSharedArchive() && !b.sharedArchiveEnabled(ctx) {
		b.sayKey(ctx, chatID, 0, "delivery.archive_gone", nil)
		return
	}
	if v.AutoDeleteAfter > 0 && !b.switchedOn(ctx, switches.AutoDelete) {
		v.AutoDeleteAfter = 0 // nothing new is scheduled; promised deletions still happen
	}
	d := &Delivery{Chat: chatID, User: user, Code: c, Verdict: v}
	b.runStage(ctx, d, StageBefore)
	if d.Skip || d.Aborted {
		return
	}
	b.runStage(ctx, d, StageSend)
	if d.Aborted || len(d.Sent) == 0 {
		b.releaseReserved(ctx, d) // nothing was delivered: give the place back
		b.releaseLink(ctx, d)
		return
	}
	b.runStage(ctx, d, StageAfter)
	if !d.Failed {
		b.spendGrant(ctx, user, c.Slug) // a guardian ticket is good for one delivery
	}
}

func (b *Bot) runStage(ctx context.Context, d *Delivery, stage DeliveryStage) {
	for _, s := range deliverySteps {
		if s.Stage != stage {
			continue
		}
		s.Run(ctx, b, d)
		if d.Aborted || (stage == StageBefore && d.Skip) {
			return
		}
	}
}

// stepItems sends each item with the plain SendFile, one by one.
func stepItems(ctx context.Context, b *Bot, d *Delivery) {
	if d.ItemsDone {
		return
	}
	for _, it := range d.Code.Items {
		var (
			m   tg.Message
			err error
		)
		if it.Kind == code.KindLink {
			text := html.EscapeString(b.keyedCaption(ctx, it))
			if text == "" {
				text = sendplan.LinkText
			}
			m, err = b.tg.SendMessage(ctx, d.Chat, text, &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{{
				{Text: it.Link.Text, URL: it.Link.URL}}}})
		} else {
			m, err = b.tg.SendFile(ctx, d.Chat, string(it.Kind), it.FileID, b.keyedCaption(ctx, it))
		}
		if err != nil {
			recovered := false
			for _, f := range itemFallbacks {
				if fm, ok := f.Run(ctx, b, d, it, err); ok {
					m, recovered = fm, true
					break
				}
			}
			if !recovered {
				var apiErr *tg.APIError
				if errors.As(err, &apiErr) && apiErr.IsBlocked() {
					d.Aborted = true // they will not see anything we say either
					return
				}
				if errors.As(err, &apiErr) && apiErr.IsTooManyRequests() {
					b.limited(ctx, apiErr.RetryAfter)
				}
				b.log.Error("send file", "slug", d.Code.Slug, "position", it.Position, "err", err)
				b.noteError(err)
				b.saySendFailed(ctx, d.Chat, entryOf(ctx, d.Code))
				d.Failed = true
				break
			}
		}
		d.Sent = append(d.Sent, m.MessageID)
	}
	d.ItemsDone = true
}

// stepWarn tells the user their files are about to be deleted.
func stepWarn(ctx context.Context, b *Bot, d *Delivery) {
	if d.WarnDone || d.Verdict.AutoDeleteAfter <= 0 {
		return
	}
	b.sayWarn(ctx, d)
}

// sayWarn sends the auto-delete notice and returns its message id.
func (b *Bot) sayWarn(ctx context.Context, d *Delivery) {
	after := d.Verdict.AutoDeleteAfter
	sec := int(after / time.Second)
	id := b.sayKey(ctx, d.Chat, 0, "delivery.warn", nil, "time", humanWait(after),
		"sec", strconv.Itoa(sec), "min", strconv.Itoa((sec+59)/60))
	if id != 0 {
		d.Sent = append(d.Sent, id)
	}
}

// stepRecord writes the delivery row: it counts toward the limit, and carries
// the message ids auto-delete will remove. With the send-again button on, the
// messages that carry it are recorded apart and are never removed; with it off
// everything is removed, as it always was.
func stepRecord(ctx context.Context, b *Bot, d *Delivery) {
	rec := store.DeliveryRecord{Files: d.Sent, Resend: d.ResendOn, DeleteAfter: d.Verdict.AutoDeleteAfter}
	if d.ResendOn {
		rec.Carriers = d.Carriers
	} else {
		rec.Files = append(append([]int64(nil), d.Sent...), d.Carriers...)
	}
	if d.Verdict.AutoDeleteAfter <= 0 {
		rec.Files = nil // nothing to delete later; the delivery still counts
	}
	if d.ReservedID != 0 {
		finishReserved(ctx, b, d, rec)
		return
	}
	id, err := b.store.RecordDeliveryRecord(ctx, d.Code.ID, d.User, rec)
	if err != nil {
		b.log.Error("record delivery", "slug", d.Code.Slug, "err", err)
	}
	d.DeliveryID = id
}
