package poster

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/botcopy"
	"github.com/mrjvadi/products/promo/internal/jobs"
	"github.com/mrjvadi/products/promo/internal/store"
)

// held is a step that runs while the send's row is locked. It may only touch
// Telegram and the send itself; a failure it wants the executor to see goes
// into out, and the progress it saved is kept either way.
type held func(ctx context.Context, l jobs.Locked, out *jobs.Outcome) (posted *post)

// post is a message a step made, for the keep-last rule.
type post struct {
	id     int64
	banner banner.Banner
	chat   int64
	res    int64
}

// within runs step on the locked send and, after it is saved, lets the other
// banners of the channel react to the new message.
func (p *Poster) within(ctx context.Context, j jobs.Job, flight string, step held) jobs.Outcome {
	if flight != "" {
		if early, stop := p.beginFlight(ctx, j, flight); stop {
			return early
		}
	}
	var out jobs.Outcome
	var made *post
	err := p.st.WithReservation(ctx, j.Reservation, func(ctx context.Context, l jobs.Locked) error {
		made = step(ctx, l, &out)
		return nil
	})
	switch {
	case err != nil && isNotFound(err):
		return jobs.Outcome{} // the send is gone with its campaign
	case err != nil:
		return jobs.Outcome{Action: jobs.Transient, Err: err}
	}
	if made == nil && flight != "" {
		// No message was created (a refusal, or nothing to do): the mark must
		// not make a retry look uncertain. A created message always returns a
		// post, even when saving it failed, and keeps the mark.
		if cerr := p.st.ClearFlight(ctx, j.Reservation); cerr != nil {
			p.log.Warn("clearing an in-flight mark", "err", cerr)
		}
	}
	if made != nil && banner.TriggersKeepLast(made.banner) {
		p.afterPost(ctx, made)
	}
	return out
}

// send posts the main message of a banner.
func (p *Poster) send(ctx context.Context, j jobs.Job) jobs.Outcome {
	return p.within(ctx, j, "send", func(ctx context.Context, l jobs.Locked, out *jobs.Outcome) *post {
		r := l.Get()
		if r.State != jobs.Planned {
			return nil // cancelled, cut or already posted
		}
		ok, err := p.st.CanServe(ctx, r.Chat)
		if err != nil || !ok {
			p.save(ctx, l, out, jobs.Progress{State: jobs.Cancelled, ReplyIndex: -1})
			return nil
		}
		b, err := p.st.BannerContent(ctx, r.Banner)
		if err != nil {
			p.save(ctx, l, out, jobs.Progress{State: jobs.Cancelled, ReplyIndex: -1})
			return nil
		}
		m, err := p.copyTo(ctx, r.Chat, b.Source, b.Main, b.Content, b.Premium, tg.CopyOpts{ReplyMarkup: keyboard(b.Buttons)})
		if err != nil {
			*out = classify(err)
			if out.Action == jobs.Permanent {
				p.save(ctx, l, out, jobs.Progress{State: jobs.Failed, ReplyIndex: -1})
				p.tellFailed(ctx, b, r.Chat)
			}
			return nil
		}
		pinned := p.pin(ctx, r.Chat, m.MessageID, b.Pin)
		p.save(ctx, l, out, jobs.Progress{State: jobs.Live, Main: m.MessageID, ReplyIndex: -1, Live: []int64{m.MessageID},
			NewPosted: []int64{m.MessageID}, Pinned: pinned})
		return &post{id: m.MessageID, banner: b, chat: r.Chat, res: r.ID}
	})
}

// save stores progress; a failure becomes the step's outcome.
func (p *Poster) save(ctx context.Context, l jobs.Locked, out *jobs.Outcome, pr jobs.Progress) {
	if err := l.Save(ctx, pr); err != nil {
		*out = jobs.Outcome{Action: jobs.Transient, Err: err}
	}
}

// pin pins a message when the banner asks; a refusal is logged and the banner
// stays up unpinned (a missing pin right must not take the banner down).
func (p *Poster) pin(ctx context.Context, chat, id int64, want bool) int64 {
	if !want {
		return 0
	}
	if err := p.tg.PinChatMessage(ctx, chat, id, true); err != nil {
		p.log.Info("pinning a banner", "chat", chat, "err", err)
		return 0
	}
	return id
}

func (p *Poster) tellFailed(ctx context.Context, b banner.Banner, chat int64) {
	title := fmt.Sprint(chat)
	if ch, err := p.st.Channel(ctx, chat); err == nil {
		title = ch.Title
	}
	targets, _ := p.st.NotifyTargets(ctx)
	for _, id := range targets {
		p.out.Notify(ctx, id, botcopy.SendFailed(b.Name, title))
	}
}

// reply shows reply number j.Arg: the one before it goes away, this one comes
// under the main post. For a banner that repeats its replies it is repeat
// number j.Arg: the previous copy of the set is replaced by a new one.
func (p *Poster) reply(ctx context.Context, j jobs.Job) jobs.Outcome {
	var follow []jobs.NewJob
	out := p.within(ctx, j, "reply:"+strconv.FormatInt(j.Arg, 10), func(ctx context.Context, l jobs.Locked, out *jobs.Outcome) *post {
		return p.replyStep(ctx, j, l, out, &follow)
	})
	// A repeat that failed for good (its source is gone) still plans the next
	// reply: one bad reply must not end the repeats.
	if (out.Action == jobs.Done || out.Action == jobs.Permanent) && len(follow) > 0 {
		if err := p.st.Enqueue(ctx, follow...); err != nil {
			p.log.Warn("queueing what follows a repeat", "chat", j.Chat, "err", err)
		}
	}
	return out
}

func replyOpts(main int64) tg.CopyOpts { return tg.CopyOpts{ReplyTo: main} }

// dropReplies deletes the replies on display (everything live but the main
// post) and saves that, so a retry after a later failure starts clean.
func (p *Poster) dropReplies(ctx context.Context, l jobs.Locked, out *jobs.Outcome, r jobs.Reservation) bool {
	if len(r.Live) <= 1 {
		return true
	}
	for _, id := range r.Live[1:] {
		if err := p.tg.DeleteMessage(ctx, r.Chat, id); err != nil && !gone(err) {
			*out = classify(err)
			return false
		}
	}
	p.save(ctx, l, out, jobs.Progress{State: jobs.Live, Main: r.Main, ReplyIndex: r.ReplyIndex, Live: r.Live[:1], Pinned: r.Pinned})
	return out.Action == jobs.Done
}

func isNotFound(err error) bool { return errors.Is(err, store.ErrNotFound) }

// uncertain is a step that was started and never reported: the message may or
// may not be up, and its id is unknown. Posting again could duplicate it in the
// customer's channel, so nothing is posted. A main post given up closes the
// send (its replies find it closed); a reply or a repost is skipped; the admins
// are told once, since the mark is cleared.
func (p *Poster) uncertain(ctx context.Context, j jobs.Job) jobs.Outcome {
	var title, name string
	err := p.st.WithReservation(ctx, j.Reservation, func(ctx context.Context, l jobs.Locked) error {
		r := l.Get()
		pr := jobs.Progress{State: r.State, Main: r.Main, ReplyIndex: r.ReplyIndex, Live: r.Live, Pinned: r.Pinned, EndFlight: true}
		if j.Kind == jobs.Send {
			pr = jobs.Progress{State: jobs.Failed, ReplyIndex: -1, EndFlight: true}
		}
		if b, err := p.st.BannerContent(ctx, r.Banner); err == nil {
			name = b.Name
		}
		if ch, err := p.st.Channel(ctx, r.Chat); err == nil {
			title = ch.Title
		}
		return l.Save(ctx, pr)
	})
	if err != nil {
		if isNotFound(err) {
			return jobs.Outcome{}
		}
		return jobs.Outcome{Action: jobs.Transient, Err: err}
	}
	targets, _ := p.st.NotifyTargets(ctx)
	for _, id := range targets {
		p.out.Notify(ctx, id, botcopy.Uncertain(name, title))
	}
	return jobs.Outcome{}
}

// beginFlight marks the step as started; stop says the step must not run, and
// early is what the job then answers.
func (p *Poster) beginFlight(ctx context.Context, j jobs.Job, flight string) (early jobs.Outcome, stop bool) {
	f, err := p.st.BeginFlight(ctx, j.Reservation, j.ID, flight, p.now())
	switch {
	case isNotFound(err):
		return jobs.Outcome{}, true // the send is gone with its campaign
	case err != nil:
		return jobs.Outcome{Action: jobs.Transient, Err: err}, true
	case f == jobs.FlightBusy:
		return jobs.Outcome{Action: jobs.Wait, After: 10 * time.Second}, true
	case f == jobs.FlightUncertain:
		return p.uncertain(ctx, j), true
	}
	return jobs.Outcome{}, false
}
