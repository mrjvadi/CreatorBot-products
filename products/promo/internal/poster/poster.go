// Package poster performs the steps of the banner engine against Telegram: it
// copies a banner's messages into a channel (no "forwarded from"), shows its
// replies one after another, closes cycles, reposts a banner that wants to
// stay last, adds the channel's buttons under other posts, and reminds the
// admins. It decides nothing about WHEN: the planner and the queue do, through
// jobs.Steps.
package poster

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/channels"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/botcopy"
	"github.com/mrjvadi/products/promo/internal/jobs"
	"github.com/mrjvadi/products/promo/internal/store"
)

// Telegram is the part of the Bot API the steps use; *tg.Client implements it.
type Telegram interface {
	CopyMessage(ctx context.Context, chatID, fromChatID, messageID int64, o tg.CopyOpts) (tg.MessageID, error)
	SendMessageOpts(ctx context.Context, chatID int64, text string, o tg.SendOpts) (tg.Message, error)
	DeleteMessage(ctx context.Context, chatID, messageID int64) error
	PinChatMessage(ctx context.Context, chatID, messageID int64, silent bool) error
	EditMessageReplyMarkup(ctx context.Context, chatID, messageID int64, kb *tg.InlineKeyboardMarkup) error
}

// Store is what the steps read and write; *store.Store implements it.
type Store interface {
	WithReservation(ctx context.Context, id int64, fn func(context.Context, jobs.Locked) error) error
	Reservation(ctx context.Context, id int64) (jobs.Reservation, error)
	BannerContent(ctx context.Context, id int32) (banner.Banner, error)
	Channel(ctx context.Context, chat int64) (store.Channel, error)
	CanServe(ctx context.Context, chat int64) (bool, error)
	OwnsPost(ctx context.Context, chat, id int64) (bool, error)
	LiveInChat(ctx context.Context, chat int64) ([]jobs.LiveRes, error)
	PostButtons(ctx context.Context, chat int64) (store.PostButtons, error)
	NotifyTargets(ctx context.Context) ([]int64, error)
	ReminderLead(ctx context.Context) (time.Duration, error)
	// PremiumCapable is the result of the last premium check; false when none ran.
	PremiumCapable(ctx context.Context) (bool, error)
	Enqueue(ctx context.Context, js ...jobs.NewJob) error
	BeginFlight(ctx context.Context, id, job int64, step string, now time.Time) (jobs.Flight, error)
	ClearFlight(ctx context.Context, id int64) error
}

// Poster implements jobs.Steps and handles channel posts.
type Poster struct {
	tg  Telegram
	st  Store
	out channels.Notifier
	now func() time.Time
	log *slog.Logger
	// helper sends what our own bot cannot; nil: there are no helpers.
	helper Helper
}

// New builds a poster; now and log may be nil.
func New(t Telegram, s Store, n channels.Notifier, now func() time.Time, log *slog.Logger) *Poster {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	return &Poster{tg: t, st: s, out: n, now: now, log: log}
}

// Run performs one job.
func (p *Poster) Run(ctx context.Context, j jobs.Job) jobs.Outcome {
	ctx = context.WithValue(ctx, jobKey{}, j.ID)
	switch j.Kind {
	case jobs.Send:
		return p.send(ctx, j)
	case jobs.Reply:
		return p.reply(ctx, j)
	case jobs.EndCycle:
		return p.endCycle(ctx, j)
	case jobs.KeepLast:
		return p.keepLast(ctx, j)
	case jobs.Delete:
		return p.deleteOne(ctx, j.Chat, j.Arg)
	case jobs.Reminder:
		return p.remind(ctx, j)
	case jobs.Buttons:
		return p.buttons(ctx, j)
	}
	return jobs.Outcome{Action: jobs.Permanent, Err: errors.New("unknown job kind " + string(j.Kind))}
}

// keyboard turns link-button rows into an inline keyboard; nil when none.
func keyboard(rows [][]banner.Button) *tg.InlineKeyboardMarkup {
	if len(rows) == 0 {
		return nil
	}
	kb := &tg.InlineKeyboardMarkup{}
	for _, row := range rows {
		var line []tg.InlineKeyboardButton
		for _, b := range row {
			line = append(line, tg.InlineKeyboardButton{Text: b.Text, URL: b.URL, Style: b.Style, IconCustomEmojiID: b.Icon})
		}
		kb.InlineKeyboard = append(kb.InlineKeyboard, line)
	}
	return kb
}

// classify turns a Bot API failure into what the executor should do.
func classify(err error) jobs.Outcome {
	var api *tg.APIError
	if !errors.As(err, &api) {
		return jobs.Outcome{Action: jobs.Transient, Err: err}
	}
	d := strings.ToLower(api.Description)
	switch {
	case api.IsTooManyRequests():
		return jobs.Outcome{Action: jobs.Rate, After: api.RetryAfter, Err: err}
	case api.Code == 403 || lostRights(d):
		return jobs.Outcome{Action: jobs.Lost, Err: err}
	case api.Code >= 500:
		return jobs.Outcome{Action: jobs.Transient, Err: err}
	}
	return jobs.Outcome{Action: jobs.Permanent, Err: err}
}

// lostRights recognises the 400 answers that mean "you may not do this here".
func lostRights(d string) bool {
	for _, s := range []string{"not enough rights", "chat_admin_required", "have no rights", "need administrator rights",
		"bot is not a member", "chat not found", "bot was kicked", "not a member of the channel"} {
		if strings.Contains(d, s) {
			return true
		}
	}
	return false
}

// gone reports an error that says the message is already not there, which is
// what a delete wants.
func gone(err error) bool {
	var api *tg.APIError
	if !errors.As(err, &api) || api.Code != 400 {
		return false
	}
	d := strings.ToLower(api.Description)
	return strings.Contains(d, "message to delete not found") || strings.Contains(d, "message_id_invalid") ||
		strings.Contains(d, "message to edit not found")
}

func (p *Poster) deleteOne(ctx context.Context, chat, id int64) jobs.Outcome {
	if err := p.tg.DeleteMessage(ctx, chat, id); err != nil && !gone(err) {
		return classify(err)
	}
	return jobs.Outcome{}
}

// remind tells the admins a send is coming.
func (p *Poster) remind(ctx context.Context, j jobs.Job) jobs.Outcome {
	r, err := p.st.Reservation(ctx, j.Reservation)
	if err != nil || r.State != jobs.Planned {
		return jobs.Outcome{} // cancelled or already posted: nothing to announce
	}
	b, err := p.st.BannerContent(ctx, r.Banner)
	if err != nil {
		return jobs.Outcome{}
	}
	ch, err := p.st.Channel(ctx, r.Chat)
	if err != nil {
		return jobs.Outcome{}
	}
	lead, _ := p.st.ReminderLead(ctx)
	targets, err := p.st.NotifyTargets(ctx)
	if err != nil {
		return jobs.Outcome{Action: jobs.Transient, Err: err}
	}
	text := botcopy.Reminder(b.Name, ch.Title, r.At, int(lead/time.Minute))
	for _, id := range targets {
		p.out.Notify(ctx, id, text)
	}
	return jobs.Outcome{}
}
