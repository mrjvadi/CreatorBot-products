package pipeline

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/mrjvadi/mediaarchive/internal/parse"
	"github.com/mrjvadi/mediaarchive/internal/store"
	"github.com/mrjvadi/mediaarchive/internal/tg"
)

// What walking a bot's buttons may cost. A post is taken whole, never chased:
// the walk stays inside the one conversation the post's link opened.
const (
	// maxNavPages bounds the seasons and next-page buttons opened per link.
	maxNavPages = 10
	// maxNavPresses bounds every press per link, however few files they bring.
	maxNavPresses = 120
)

type reply int

const (
	replyPlain reply = iota
	replyFile
	replyGate
	replyMenu
)

// classifyReply says what the bot's message asks of us. A gate is a message
// that asks to join chats; a message that only offers more files is a menu.
func classifyReply(m tg.Message, maxJoins int) reply {
	switch {
	case m.IsFile():
		return replyFile
	case len(GateTargets(m, maxJoins)) > 0:
		return replyGate
	case len(NavButtons(m)) > 0 && !hasCheckButton(m):
		return replyMenu
	case len(m.Buttons()) > 0:
		return replyGate
	}
	return replyPlain
}

func hasCheckButton(m tg.Message) bool {
	for _, b := range m.Buttons() {
		if b.Kind != "url" && reCheckText.MatchString(b.Text) {
			return true
		}
	}
	return false
}

// flowNav takes in what the bot has sent and presses the next button that may
// lead to more files of this post. One press per step; a press is a Telegram
// write and is made at most once.
func (w *Worker) flowNav(ctx context.Context, src store.Source, tgx Telegram, it store.Item) {
	msgs, err := tgx.ReadMessages(ctx, botPeer(it), botRead, 0, int(it.FlowStartID))
	if err != nil {
		w.navFail(ctx, src, it, err)
		return
	}
	if it.FileMsgID != 0 {
		if err := w.addParts(ctx, it, botFiles(botPeer(it), msgs)); err != nil {
			w.log.Error("add parts", "item", it.ID, "err", err)
			return
		}
		if n, _, err := w.st.LinkFiles(ctx, it.SourceID, it.PostID, it.Part/store.PartsPerLink); err == nil && n >= maxFiles {
			note(&it, "file bound")
			w.endCrawl(ctx, it)
			return
		}
	}
	p, ok := w.nextPress(ctx, &it, msgs)
	if !ok {
		note(&it, "walk done")
		w.endCrawl(ctx, it)
		return
	}
	key := ClickKey(p.msg, p.btn)
	if !w.begin(ctx, src, it, "nav:"+key) {
		return
	}
	if err := tgx.Click(ctx, botPeer(it), p.msg.ID, p.btn.Text); err != nil {
		w.pressFailed(ctx, src, it, key, err)
		return
	}
	it.CrawlClicked = append(it.CrawlClicked, key)
	if p.btn.Kind == NavSeason || p.btn.Kind == NavPage {
		it.CrawlPages++
	}
	u := w.now().Add(w.cfg.FlowTimeout)
	it.FlowUntil, it.FlowAfterID, it.Step = &u, newestID(msgs), "fetch.navwait"
	note(&it, "press")
	w.save(ctx, it)
}

type press struct {
	msg tg.Message
	btn NavButton
}

// nextPress picks the button to press now: not pressed before on that screen,
// within the bounds, and not for an episode already archived or queued. What it
// skips is recorded so it is not weighed again.
func (w *Worker) nextPress(ctx context.Context, it *store.Item, msgs []tg.Message) (press, bool) {
	if len(it.CrawlClicked) >= maxNavPresses {
		return press{}, false
	}
	for _, p := range w.candidates(it, msgs) {
		if (p.btn.Kind == NavSeason || p.btn.Kind == NavPage) && it.CrawlPages >= maxNavPages {
			continue
		}
		if w.alreadyHeld(ctx, *it, p) {
			it.CrawlClicked = append(it.CrawlClicked, ClickKey(p.msg, p.btn))
			note(it, "skip held")
			continue
		}
		return p, true
	}
	return press{}, false
}

// candidates are the unpressed buttons of the bot's messages, episodes first.
func (w *Worker) candidates(it *store.Item, msgs []tg.Message) []press {
	sort.SliceStable(msgs, func(i, j int) bool { return msgs[i].ID < msgs[j].ID })
	var out []press
	for _, m := range msgs {
		if m.Out {
			continue
		}
		for _, b := range NavButtons(m) {
			if !slices.Contains(it.CrawlClicked, ClickKey(m, b)) {
				out = append(out, press{msg: m, btn: b})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].btn.Kind.prefer() < out[j].btn.Kind.prefer() })
	return out
}

// alreadyHeld says an episode button leads to a file this post's title already
// has: published, queued or waiting for review. Seasons, qualities and pages
// are never held, they are only ways to episodes.
func (w *Worker) alreadyHeld(ctx context.Context, it store.Item, p press) bool {
	if p.btn.Kind != NavEpisode || it.GroupKey == "" || strings.HasPrefix(it.GroupKey, "u|") {
		return false
	}
	season := p.btn.Season
	if season == 0 {
		season = parse.Parse(p.msg.Text).Season
	}
	if season == 0 {
		season = it.Season
	}
	held, err := w.st.HasEpisode(ctx, it.GroupKey, season, p.btn.Episode, p.btn.Quality)
	if err != nil {
		w.log.Error("episode lookup", "item", it.ID, "err", err)
		return false
	}
	return held
}

// pressFailed handles a button that could not be pressed. A flood wait waits;
// anything else is recorded as pressed (never tried again) and the walk goes
// on, since one dead button says nothing about the files already taken.
func (w *Worker) pressFailed(ctx context.Context, src store.Source, it store.Item, key string, err error) {
	if d, ok := tg.IsFlood(err); ok {
		w.clearFlight(ctx, it)
		w.floodPause(ctx, src.ID, d)
		return
	}
	it.CrawlClicked = append(it.CrawlClicked, key)
	note(&it, "press failed "+errText(err))
	w.save(ctx, it) // clears the flight mark with the outcome
}

// navFail ends the walk on a read or wait error that is not a flood wait; the
// files already taken stand.
func (w *Worker) navFail(ctx context.Context, src store.Source, it store.Item, err error) {
	if d, ok := tg.IsFlood(err); ok {
		w.floodPause(ctx, src.ID, d)
		return
	}
	w.sourceError(ctx, src, "walk bot buttons", err)
	note(&it, "walk error "+errText(err))
	w.endCrawl(ctx, it)
}

// endCrawl finishes the bot flow: the item goes on to its metadata, with the
// first file the bot gave (an item whose bot gave none failed).
func (w *Worker) endCrawl(ctx context.Context, it store.Item) {
	if it.FileMsgID == 0 {
		w.park(ctx, it, store.StateFailed, ReasonNoFileFromBot)
		return
	}
	it.State, it.Step, it.NextAt = store.StateQueued, "metadata", time.Time{}
	w.save(ctx, it)
}

// recoverPress handles a press whose outcome was never stored (a restart in
// between): it is taken as made and recorded, so it is never made twice.
func (w *Worker) recoverPress(ctx context.Context, it store.Item) {
	it.CrawlClicked = append(it.CrawlClicked, strings.TrimPrefix(it.FlightStep, "nav:"))
	it.Step = "fetch.nav"
	note(&it, "press recovered")
	w.save(ctx, it)
}

func newestID(msgs []tg.Message) int64 {
	var id int64
	for _, m := range msgs {
		id = max(id, int64(m.ID))
	}
	return id
}
