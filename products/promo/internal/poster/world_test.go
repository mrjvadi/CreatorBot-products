package poster_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"slices"
	"sync"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/channels"
	"github.com/mrjvadi/products/kit/schedule"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/botcopy"
	"github.com/mrjvadi/products/promo/internal/jobs"
	"github.com/mrjvadi/products/promo/internal/poster"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/testdb"
)

const chat = int64(-100)

// at is a Tehran moment on Saturday 2026-12-12.
func at(h, m int) time.Time { return time.Date(2026, 12, 12, h, m, 0, 0, schedule.Tehran()) }

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// fakeAPI is the Bot API as the poster sees it: it numbers the messages it
// makes, remembers which are on display, and can be told to fail a method.
type fakeAPI struct {
	mu     sync.Mutex
	next   int64
	up     map[int64]bool // messages on display
	copied []tg.CopyOpts
	pins   []int64
	edits  map[int64]*tg.InlineKeyboardMarkup
	fail   map[string][]error // method -> errors to return, one per call, in order
	calls  map[string]int
	sent   []sentText
	// keepsEmoji says Telegram keeps a custom emoji entity of a message the bot
	// sends, as it does for a bot with a Fragment username.
	keepsEmoji bool
	// afterCopy runs once a copy succeeded, before the bot can note it: a crash.
	afterCopy func()
}

func newAPI() *fakeAPI {
	return &fakeAPI{next: 1000, up: map[int64]bool{}, edits: map[int64]*tg.InlineKeyboardMarkup{}, fail: map[string][]error{}, calls: map[string]int{}}
}

func (f *fakeAPI) failure(method string) error {
	f.calls[method]++
	if errs := f.fail[method]; len(errs) > 0 {
		f.fail[method] = errs[1:]
		return errs[0]
	}
	return nil
}

// external is a post someone else made: it takes the next message number, as
// every message of a channel does.
func (f *fakeAPI) external() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	return f.next
}

func (f *fakeAPI) CopyMessage(_ context.Context, _, _, _ int64, o tg.CopyOpts) (tg.MessageID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failure("copy"); err != nil {
		return tg.MessageID{}, err
	}
	f.next++
	f.up[f.next] = true
	f.copied = append(f.copied, o)
	if f.afterCopy != nil {
		f.afterCopy()
	}
	return tg.MessageID{MessageID: f.next}, nil
}

// sentText is a message made from text, not by copying.
type sentText struct {
	id   int64
	text string
	opts tg.SendOpts
}

func (f *fakeAPI) SendMessageOpts(_ context.Context, _ int64, text string, o tg.SendOpts) (tg.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failure("send"); err != nil {
		return tg.Message{}, err
	}
	f.next++
	f.up[f.next] = true
	f.sent = append(f.sent, sentText{f.next, text, o})
	m := tg.Message{MessageID: f.next, Text: text}
	for _, e := range o.CaptionEntities {
		if e.Type != "custom_emoji" || f.keepsEmoji {
			m.Entities = append(m.Entities, e)
		}
	}
	return m, nil
}

func (f *fakeAPI) DeleteMessage(_ context.Context, _, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failure("delete"); err != nil {
		return err
	}
	delete(f.up, id)
	return nil
}

func (f *fakeAPI) PinChatMessage(_ context.Context, _, id int64, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pins = append(f.pins, id)
	return f.failure("pin")
}

func (f *fakeAPI) EditMessageReplyMarkup(_ context.Context, _, id int64, kb *tg.InlineKeyboardMarkup) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failure("edit"); err != nil {
		return err
	}
	f.edits[id] = kb
	return nil
}

func (f *fakeAPI) display() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []int64
	for id := range f.up {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func apiErr(code int, desc string) error {
	return &tg.APIError{Method: "x", Code: code, Description: desc}
}

type notes struct {
	mu  sync.Mutex
	got []string
}

// Notify renders the notice as the bot's notifier sends it.
func (n *notes) Notify(ctx context.Context, to int64, text string) {
	botcopy.Defaults().Notifier(n, quiet()).Notify(ctx, to, text) //nolint:contextcheck // the shipped wording needs no context
}

func (n *notes) SendMessage(_ context.Context, to int64, html string, _ *tg.InlineKeyboardMarkup) (tg.Message, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.got = append(n.got, fmt.Sprint(to, ": ", html))
	return tg.Message{}, nil
}

// lostHealth is what the production wiring does on a lost channel: stop its work.
type lostHealth struct {
	st   *store.Store
	lost []int64
}

func (h *lostHealth) Lost(ctx context.Context, c int64, _ error) {
	h.lost = append(h.lost, c)
	_, _ = h.st.Registry().Observe(ctx, channels.Observation{ChatID: c, Title: "News", Reason: channels.ReasonNoPostRight, By: 1, At: time.Now()})
	_ = h.st.CancelChannelWork(ctx, c)
}

// world is one account with a virtual clock.
type world struct {
	t    *testing.T
	st   *store.Store
	api  *fakeAPI
	out  *notes
	hl   *lostHealth
	pl   *jobs.Planner
	ex   *jobs.Executor
	post *poster.Poster
	now  time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	st, err := store.Open(context.Background(), testdb.New(t).AppDSN, "inst_W")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	w := &world{t: t, st: st, api: newAPI(), out: &notes{}, now: at(10, 0)}
	w.hl = &lostHealth{st: st}
	clock := func() time.Time { return w.now }
	w.post = poster.New(w.api, st, w.out, clock, quiet())
	w.pl = jobs.NewPlanner(st, rand.New(rand.NewSource(3)).Intn, clock, quiet())
	w.ex = jobs.NewExecutor(st, w.post, jobs.NewLimiter(jobs.Limits{PerChatGap: 0, PerChatPerMinute: 1000, GlobalPerSecond: 1000}), w.hl,
		jobs.DefaultConfig(), clock, quiet())
	_, _ = st.Registry().Observe(context.Background(), channels.Observation{ChatID: chat, Title: "News", OK: true, IsAdmin: true,
		Rights: channels.Rights{PostMessages: true, EditMessages: true, DeleteMessage: true}, By: 1, At: w.now})
	_ = st.EnsureOwner(context.Background(), 1)
	return w
}

func (w *world) banner(name string, mod func(*banner.Spec), replyMins ...int) store.Banner {
	w.t.Helper()
	sp := banner.Spec{Name: name}
	for i, m := range replyMins {
		sp.Replies = append(sp.Replies, banner.ReplySpec{Message: int64(200 + i), Minutes: m})
	}
	if mod != nil {
		mod(&sp)
	}
	b, err := w.st.CreateBanner(context.Background(), 7, 100, sp, 1)
	if err != nil {
		w.t.Fatal(err)
	}
	return b
}

func (w *world) campaign(mod func(*banner.CampaignSpec), bs ...store.Banner) store.Campaign {
	w.t.Helper()
	sp := banner.CampaignSpec{Name: "c", IntervalMinutes: 60, Chats: []int64{chat}, Windows: []linkv1.Window{}}
	for _, b := range bs {
		sp.Banners = append(sp.Banners, b.ID)
	}
	if mod != nil {
		mod(&sp)
	}
	c, err := w.st.CreateCampaign(context.Background(), sp, 1)
	if err != nil {
		w.t.Fatal(err)
	}
	c, err = w.st.ChangeCampaignState(context.Background(), c.ID, c.Version, banner.Resume)
	if err != nil {
		w.t.Fatal(err)
	}
	return c
}

// advance moves the clock to until in steps, planning and working the queue at
// every step, like the two loops of the real bot.
func (w *world) advance(until time.Time, step time.Duration) {
	w.t.Helper()
	ctx := context.Background()
	for ; !w.now.After(until); w.now = w.now.Add(step) {
		if err := w.pl.Tick(ctx); err != nil {
			w.t.Fatal(err)
		}
		for {
			n, err := w.ex.Tick(ctx)
			if err != nil {
				w.t.Fatal(err)
			}
			if n == 0 {
				break
			}
		}
	}
}
