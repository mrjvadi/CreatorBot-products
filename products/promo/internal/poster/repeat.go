package poster

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/jobs"
)

// replyStep shows reply number idx of a sequential banner, or repeat number
// idx of one that repeats its replies. It runs while the send is locked.
func (p *Poster) replyStep(ctx context.Context, j jobs.Job, l jobs.Locked, out *jobs.Outcome, follow *[]jobs.NewJob) *post {
	r := l.Get()
	switch r.State {
	case jobs.Planned:
		*out = jobs.Outcome{Action: jobs.Wait, After: 5 * time.Second}
		return nil
	case jobs.Live:
	default:
		return nil
	}
	b, err := p.st.BannerContent(ctx, r.Banner)
	if err != nil {
		return nil
	}
	if b.IsRepeat() {
		return p.repeatStep(ctx, j.Arg, l, out, r, b, follow)
	}
	idx := int(j.Arg)
	if r.ReplyIndex >= idx || idx >= len(b.Replies) {
		return nil // already shown
	}
	if !p.dropReplies(ctx, l, out, r) {
		return nil
	}
	m, err := p.copyTo(ctx, r.Chat, b.Source, b.Replies[idx].Message, b.Replies[idx].Content, b.Premium, replyOpts(r.Main))
	if err != nil {
		*out = classify(err)
		return nil
	}
	p.save(ctx, l, out, jobs.Progress{State: jobs.Live, Main: r.Main, ReplyIndex: idx, Live: []int64{r.Main, m.MessageID},
		NewPosted: []int64{m.MessageID}, Pinned: r.Pinned})
	return &post{id: m.MessageID, banner: b, chat: r.Chat, res: r.ID}
}

// repeatStep is one reply of one repeat: the copy of that reply left by the
// previous repeat goes and a fresh one comes under the main post, so a repeat
// replaces the set reply by reply. Each reply is a job of its own, which keeps
// the one-message-a-second gap of a chat. A step that already ran (its job
// came back after a crash) posts nothing but still plans what follows: that is
// the idempotence per (send, repeat, reply). What follows is added to follow,
// to be queued once the step has been saved.
func (p *Poster) repeatStep(ctx context.Context, arg int64, l jobs.Locked, out *jobs.Outcome, r jobs.Reservation, b banner.Banner, follow *[]jobs.NewJob) *post {
	k, i := banner.SplitRepeat(arg)
	if i >= len(b.Replies) {
		return nil
	}
	if next, ok := p.nextStep(r, b, k, i); ok {
		*follow = append(*follow, next)
	}
	if r.ReplyIndex >= int(arg) || !p.now().Before(r.End) {
		return nil
	}
	if i+1 < len(r.Live) {
		if err := p.tg.DeleteMessage(ctx, r.Chat, r.Live[1+i]); err != nil && !gone(err) {
			*out = classify(err)
			return nil
		}
	}
	rep := b.Replies[i]
	m, err := p.copyTo(ctx, r.Chat, b.Source, rep.Message, rep.Content, b.Premium, replyOpts(r.Main))
	if err != nil {
		*out = classify(err)
		return nil
	}
	live := slices.Clone(r.Live)
	if i+1 < len(live) {
		live[1+i] = m.MessageID
	} else {
		live = append(live, m.MessageID)
	}
	p.save(ctx, l, out, jobs.Progress{State: jobs.Live, Main: r.Main, ReplyIndex: int(arg), Live: live, NewPosted: []int64{m.MessageID}, Pinned: r.Pinned})
	*follow = append(*follow, p.deleteAfter(r.Chat, m.MessageID, b)...)
	return &post{id: m.MessageID, banner: b, chat: r.Chat, res: r.ID}
}

// nextStep is the job after reply i of repeat k: the next reply a second later,
// or, after the last, the first reply of the next repeat when it still falls
// inside the cycle.
func (p *Poster) nextStep(r jobs.Reservation, b banner.Banner, k, i int) (jobs.NewJob, bool) {
	at, arg := p.now().Add(time.Second), banner.RepeatArg(k, i+1)
	if i+1 >= len(b.Replies) {
		start := banner.RepeatAt(r.At, r.Chat, banner.EffectiveEvery(b), k+1)
		if !start.Before(r.End) {
			return jobs.NewJob{}, false
		}
		at, arg = start.Add(time.Second), banner.RepeatArg(k+1, 0)
	}
	return jobs.NewJob{Kind: jobs.Reply, Chat: r.Chat, Reservation: r.ID, Arg: arg, RunAt: at,
		Key: jobs.ReplyKey(r.Campaign, r.Chat, r.At, int(arg))}, true
}

// deleteAfter queues the removal of a copy RepeatDelete after it was posted,
// when that comes before the next repeat would replace it anyway.
func (p *Poster) deleteAfter(chat, id int64, b banner.Banner) []jobs.NewJob {
	if b.RepeatDelete <= 0 || b.RepeatDelete >= banner.EffectiveEvery(b) {
		return nil
	}
	return []jobs.NewJob{{Kind: jobs.Delete, Chat: chat, Arg: id, RunAt: p.now().Add(b.RepeatDelete), Key: fmt.Sprintf("d%d:%d", chat, id)}}
}
