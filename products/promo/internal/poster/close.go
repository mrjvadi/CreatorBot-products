package poster

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/jobs"
)

// endCycle closes a send: it deletes what is on display unless the mode says
// the messages stay, and marks the send done (or cut short).
func (p *Poster) endCycle(ctx context.Context, j jobs.Job) jobs.Outcome {
	return p.within(ctx, j, "", func(ctx context.Context, l jobs.Locked, out *jobs.Outcome) *post {
		r := l.Get()
		switch r.State {
		case jobs.Planned:
			p.save(ctx, l, out, jobs.Progress{State: jobs.Cancelled, ReplyIndex: -1})
			return nil
		case jobs.Live:
		default:
			return nil
		}
		if j.Arg == jobs.CloseReplies {
			p.closeReplies(ctx, l, out, r)
			return nil
		}
		live := r.Live
		if j.Arg != jobs.CloseOnly {
			if live = p.deleteLive(ctx, r.Chat, live, out); out.Action != jobs.Done && len(live) > 0 {
				p.save(ctx, l, out, jobs.Progress{State: jobs.Live, Main: r.Main, ReplyIndex: r.ReplyIndex, Live: live, Pinned: r.Pinned})
				return nil // the rest is deleted by the retry
			}
		}
		state := jobs.Closed
		if j.Arg == jobs.CloseCut {
			state = jobs.CutShort
		}
		p.save(ctx, l, out, jobs.Progress{State: state, Main: r.Main, ReplyIndex: -1, Live: nil, Pinned: r.Pinned})
		return nil
	})
}

// closeReplies ends a repeating banner that stays: the copy of the replies on
// display goes, the main post is left.
func (p *Poster) closeReplies(ctx context.Context, l jobs.Locked, out *jobs.Outcome, r jobs.Reservation) {
	if len(r.Live) > 1 {
		if rest := p.deleteLive(ctx, r.Chat, r.Live[1:], out); out.Action != jobs.Done && len(rest) > 0 {
			p.save(ctx, l, out, jobs.Progress{State: jobs.Live, Main: r.Main, ReplyIndex: r.ReplyIndex, Live: append(r.Live[:1:1], rest...), Pinned: r.Pinned})
			return // the rest is deleted by the retry
		}
	}
	p.save(ctx, l, out, jobs.Progress{State: jobs.Closed, Main: r.Main, ReplyIndex: -1, Pinned: r.Pinned})
}

// deleteLive deletes messages one by one, treating "already gone" as done, and
// returns the ones that are still up (the rest of the list after a failure).
func (p *Poster) deleteLive(ctx context.Context, chat int64, ids []int64, out *jobs.Outcome) []int64 {
	for i, id := range ids {
		if err := p.tg.DeleteMessage(ctx, chat, id); err != nil && !gone(err) {
			*out = classify(err)
			return ids[i:]
		}
	}
	return nil
}

// keepLast reposts a banner that wants to stay the last message of the
// channel after post j.Arg (made by someone else, or by a banner that does not
// stay last). It copies the main post and the reply on display again; the
// earlier copies are deleted when the banner says so.
func (p *Poster) keepLast(ctx context.Context, j jobs.Job) jobs.Outcome {
	var stale []int64
	out := p.within(ctx, j, "keep:"+strconv.FormatInt(j.Arg, 10), func(ctx context.Context, l jobs.Locked, out *jobs.Outcome) *post {
		r := l.Get()
		b, err := p.st.BannerContent(ctx, r.Banner)
		if err != nil || r.State != jobs.Live {
			return nil
		}
		if !(banner.Live{LiveIDs: r.Live, Posted: r.Posted, Banner: b}).NeedsRepost(j.Arg) {
			return nil // a repost already happened, or the banner moved on
		}
		ids, ok := p.repost(ctx, r, b, out)
		if !ok {
			return nil
		}
		if b.DeletePrevious {
			stale = r.Live
		}
		p.save(ctx, l, out, jobs.Progress{State: jobs.Live, Main: ids[0], ReplyIndex: r.ReplyIndex, Live: ids, NewPosted: ids,
			Pinned: p.pin(ctx, r.Chat, ids[0], b.Pin)})
		return &post{id: ids[0], banner: b, chat: r.Chat, res: r.ID}
	})
	if out.Action == jobs.Done && len(stale) > 0 {
		p.dropLater(ctx, j.Chat, stale)
	}
	return out
}

// repost copies the main post and the reply on display again.
func (p *Poster) repost(ctx context.Context, r jobs.Reservation, b banner.Banner, out *jobs.Outcome) ([]int64, bool) {
	main, err := p.copyTo(ctx, r.Chat, b.Source, b.Main, b.Content, b.Premium, tg.CopyOpts{ReplyMarkup: keyboard(b.Buttons)})
	if err != nil {
		*out = classify(err)
		return nil, false
	}
	ids := []int64{main.MessageID}
	if r.ReplyIndex < 0 {
		return ids, true
	}
	var more []int64
	if b.IsRepeat() {
		more, err = p.copyReplies(ctx, r.Chat, main.MessageID, b)
	} else if r.ReplyIndex < len(b.Replies) {
		rp := b.Replies[r.ReplyIndex]
		var m tg.MessageID
		if m, err = p.copyTo(ctx, r.Chat, b.Source, rp.Message, rp.Content, b.Premium, replyOpts(main.MessageID)); err == nil {
			more = []int64{m.MessageID}
		}
	}
	if err != nil {
		*out = classify(err) // the main copy is up and is kept; the retry finds it done
	}
	return append(ids, more...), true
}

// dropLater queues the deletion of the old copies, each as a job of its own,
// so one that fails is retried alone.
func (p *Poster) dropLater(ctx context.Context, chat int64, ids []int64) {
	js := make([]jobs.NewJob, len(ids))
	for i, id := range ids {
		js[i] = jobs.NewJob{Kind: jobs.Delete, Chat: chat, Arg: id, RunAt: p.now(), Key: fmt.Sprintf("d%d:%d", chat, id)}
	}
	if err := p.st.Enqueue(ctx, js...); err != nil {
		p.log.Warn("queueing the deletion of old copies", "chat", chat, "err", err)
	}
}

// afterPost lets the other banners of the channel that want to stay last
// repost: one job each, oldest send first so the newest lands at the bottom.
func (p *Poster) afterPost(ctx context.Context, m *post) {
	live, err := p.st.LiveInChat(ctx, m.chat)
	if err != nil {
		p.log.Warn("looking for banners that stay last", "chat", m.chat, "err", err)
		return
	}
	now := p.now()
	var js []jobs.NewJob
	for _, l := range live {
		if l.Reservation == m.res || !l.AsLive().NeedsRepost(m.id) {
			continue
		}
		js = append(js, jobs.NewJob{Kind: jobs.KeepLast, Chat: m.chat, Reservation: l.Reservation, Arg: m.id,
			RunAt: now.Add(time.Duration(len(js)) * time.Second), Key: fmt.Sprintf("k%d:%d", l.Reservation, m.id)})
	}
	if len(js) > 0 {
		if err := p.st.Enqueue(ctx, js...); err != nil {
			p.log.Warn("queueing a repost", "chat", m.chat, "err", err)
		}
	}
}
