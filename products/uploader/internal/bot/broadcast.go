package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/broadcast"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

// Broadcasts: one message to everyone who has ever used the bot. The queue,
// the pacing, the retries and the deletes are kit/broadcast's; this file says
// how the uploader's Telegram client, codes and admin screen plug into it.

// broadcastPace is the gap between two sends: 20 a second, under Telegram's
// ~30/s ceiling with room for the bot's other traffic.
const broadcastPace = broadcast.DefaultPace

// broadcastRetrySlack is added to Telegram's retry_after: the wait is a
// minimum, not an appointment. A variable so tests do not wait for it.
var broadcastRetrySlack = time.Second

// bcRunStore is the part of the store the admin screens need beyond the core
// BroadcastStore. *store.Store has it; a fake without it degrades.
type bcRunStore interface {
	FailBroadcast(ctx context.Context, id int64, reason string) error
	SetBroadcastNotify(ctx context.Context, id, chatID, messageID int64) error
	Broadcast(ctx context.Context, id int64) (store.Broadcast, error)
}

func (b *Bot) bcRun() (bcRunStore, bool) { r, ok := b.store.(bcRunStore); return r, ok }

// RunBroadcasts polls for work. Nothing happens until a broadcast is queued.
func (b *Bot) RunBroadcasts(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = 5 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		b.runOneBroadcast(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (b *Bot) runOneBroadcast(ctx context.Context) {
	r, err := b.broadcastRunner()
	if err == nil {
		err = r.Drive(ctx)
	}
	if err != nil && ctx.Err() == nil {
		b.log.Warn("broadcast interrupted", "err", err)
	}
}

func (b *Bot) broadcastRunner() (*broadcast.Runner, error) {
	sender := b.broadcastTelegram()
	return broadcast.NewRunner(broadcast.Options{
		Queue: b.store.Queue(), Pace: broadcastPace, Sleep: b.sleep, Log: b.log,
		Blocked: b.store.MarkBlocked,
		Enabled: b.broadcastOn,
		Open: func(ctx context.Context, bc broadcast.Broadcast) (broadcast.Delivery, error) {
			rs, ok := b.bcRun()
			if !ok {
				return nil, errors.New("this store cannot read a broadcast")
			}
			post, err := rs.Broadcast(ctx, bc.ID)
			if err != nil {
				return nil, err
			}
			b.log.Info("broadcast running", "id", post.ID, "kind", post.Kind, "total", post.Total, "from", post.Cursor)
			return sender.Open(ctx, post)
		},
		Moved: func(ctx context.Context, id int64) {
			if rs, ok := b.bcRun(); ok {
				if post, err := rs.Broadcast(ctx, id); err == nil {
					b.notifyBroadcast(ctx, post)
				}
			}
		},
	})
}

// broadcastOn is the owner's switch.
func (b *Bot) broadcastOn(ctx context.Context) bool {
	r, ok := storeAs[switches.Reader](b)
	return !ok || switches.On(ctx, r, b.log, switches.Broadcast)
}

// broadcastTelegram is this bot's client as the sender sees it. A client
// without one of the optional methods makes what needs it unavailable.
func (b *Bot) broadcastTelegram() broadcast.Telegram {
	t := broadcast.Telegram{
		Client: b.tg, Files: b.tg, Items: b.broadcastFiles, Sleep: b.sleep, Slack: broadcastRetrySlack, Log: b.log,
		Prepare: func(ctx context.Context, text string, html bool) string {
			// service keys are filled once here, not once per recipient
			if html {
				return b.keyedMarkup(ctx, text)
			}
			return b.keyedPlain(ctx, text)
		},
		Record: func(ctx context.Context, p broadcast.Post, chat, message int64) {
			if err := b.store.RecordBroadcastMessage(ctx, p.ID, chat, message, p.AutoDeleteAfter); err != nil {
				b.log.Warn("record broadcast message", "id", p.ID, "user", chat, "err", err)
			}
		},
		Limited: func(ctx context.Context, id int64, after, wait time.Duration) {
			b.limited(ctx, after)
			_ = b.store.LimitBroadcast(ctx, id, time.Now().Add(wait))
		},
	}
	if o, ok := b.optSender(); ok {
		t.Options = o
	}
	if c, ok := b.copier(); ok {
		t.Copier = c
	}
	if p, ok := b.pinner(); ok {
		t.Pinner = p
	}
	return t
}

// broadcastFiles are a code's items for a code broadcast. The gate is not
// asked (BroadcastBlocker refuses every gated code) and no delivery is
// recorded: a broadcast is not a download.
func (b *Bot) broadcastFiles(ctx context.Context, p broadcast.Post) ([]broadcast.File, error) {
	c, err := b.store.Code(ctx, code.ID(p.CodeID))
	if errors.Is(err, store.ErrNotFound) {
		return nil, &broadcast.GoneError{Reason: "the code was deleted"}
	}
	if err != nil {
		return nil, err // a database hiccup: the next pass tries again
	}
	if why := c.BroadcastBlocker(b.fingerprint, b.now(), b.sharedArchiveEnabled(ctx)); why != "" {
		return nil, &broadcast.GoneError{Reason: "the code cannot be broadcast: " + why}
	}
	var files []broadcast.File
	for _, it := range b.keyedItems(ctx, c.Items) {
		f := broadcast.File{Kind: string(it.Kind), FileID: it.FileID, Caption: it.Caption,
			CaptionAbove: it.CaptionAbove, Protect: c.ProtectContent}
		for _, e := range it.CaptionEntities {
			f.Entities = append(f.Entities, tg.MessageEntity(e))
		}
		files = append(files, f)
	}
	return files, nil
}

// sweepBroadcastDeletes deletes broadcast messages whose time has come.
func (b *Bot) sweepBroadcastDeletes(ctx context.Context) {
	broadcast.Sweeper{Store: b.store, Delete: b.tg.DeleteMessage, Limited: b.limited, Sleep: b.sleep,
		Slack: broadcastRetrySlack, Log: b.log}.Sweep(ctx)
}

// ── commands ───────────────────────────────────────────────────────────────

// cmdBroadcast queues the rest of the message as a broadcast. Buttons and
// auto-delete are the panel's; the command is for the quick case.
func (b *Bot) cmdBroadcast(ctx context.Context, by int64, text string) string {
	text = strings.TrimSpace(text)
	if text != "" && !b.broadcastOn(ctx) {
		return msgBroadcastOff
	}
	if text == "" {
		b.openBroadcast(ctx, by, "bc:h") // no text: the page (a private chat has the admin's id)
		return ""
	}
	bc, err := b.store.CreateBroadcast(ctx, store.Broadcast{Text: text, CreatedBy: by})
	if err != nil {
		return "ثبت نشد: " + strings.TrimSuffix(err.Error(), ": "+store.ErrInvalid.Error())
	}
	st, _ := b.store.UserStats(ctx)
	return fmt.Sprintf("پیام همگانی %d در صف قرار گرفت و برای حدود %d نفر ارسال می‌شود. پیشرفت را در پنل ببینید.", bc.ID, st.Reachable)
}

// cmdStats is the numbers, for an admin who is in Telegram and not the panel.
func (b *Bot) cmdStats(ctx context.Context) string {
	u, err := b.store.UserStats(ctx)
	if err != nil {
		return "آمار در دسترس نیست."
	}
	d, _ := b.store.DeliveryStats(ctx)
	c, _ := b.store.CodeStats(ctx)
	return fmt.Sprintf(
		"👥 کاربران: %d (فعال 7 روز: %d، 30 روز: %d، امروز جدید: %d، مسدودکرده: %d)\n"+
			"📦 تحویل فایل: امروز %d، 7 روز %d، 30 روز %d، کل %d\n"+
			"🔑 کدها: %d (فعال %d)، فایل‌ها: %d",
		u.Total, u.Active7d, u.Active30d, u.NewToday, u.Blocked,
		d.Today, d.D7, d.D30, d.Total,
		c.Total, c.Enabled, c.Files)
}
