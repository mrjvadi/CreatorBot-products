// Package publish is what every pool member-bot does for channel publishers
// (ads/PUBLISHERS-SPEC §0, §2, §4): it tells ads which channels it was made
// admin of, samples their size, posts and removes ads, asks the channel owner
// for approval in private, creates and revokes the invite links that attribute
// joins to a publisher, and reports those joins.
//
// Groups are not this package's job: only channels are ever registered here.
// All state is in memory with an optional JSON snapshot, so a restart keeps the
// registered channels, post keys, open asks and attributed users.
package publish

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	publisherv1 "github.com/mrjvadi/platform-contracts/publisher/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

// Telegram is the Bot API the agent uses; *tg.Client satisfies it.
type Telegram interface {
	GetChatMemberCount(ctx context.Context, chatID int64) (int, error)
	SendFileOpts(ctx context.Context, chatID int64, kind, fileID, caption string, o tg.SendOpts) (tg.Message, error)
	SendMessageOpts(ctx context.Context, chatID int64, text string, o tg.SendOpts) (tg.Message, error)
	DeleteMessage(ctx context.Context, chatID, messageID int64) error
	CreateChatInviteLink(ctx context.Context, chatID int64, o tg.InviteLinkOpts) (tg.ChatInviteLink, error)
	RevokeChatInviteLink(ctx context.Context, chatID int64, link string) (tg.ChatInviteLink, error)
	ApproveChatJoinRequest(ctx context.Context, chatID, userID int64) error
	DeclineChatJoinRequest(ctx context.Context, chatID, userID int64) error
	AnswerCallbackQuery(ctx context.Context, id, text string, alert bool) error
	EditMessageReplyMarkup(ctx context.Context, chatID, messageID int64, keyboard *tg.InlineKeyboardMarkup) error
}

// Publisher sends an event; *natsx.Conn satisfies it.
type Publisher interface {
	Publish(ctx context.Context, subject string, payload any) error
}

// Durable keeps an event until ads confirms it; *outbox.Outbox satisfies it.
type Durable interface {
	Add(subject, key string, payload any, keep bool) error
}

// Timings. Variables in Options so tests need no real clock.
const (
	SampleEvery  = time.Hour
	sweepEvery   = time.Minute
	saveEvery    = 10 * time.Second
	callTimeout  = 10 * time.Second
	maxRetryWait = 30 * time.Second
	sampleGap    = 100 * time.Millisecond
	// AttrTTL is how long a joined user stays attributed to a publisher link.
	AttrTTL = 30 * 24 * time.Hour
	// attrCap bounds the attribution store; over it, old entries go first.
	attrCap = 200_000
	// postKeep is how long a post key is remembered for idempotency.
	postKeep = (publisherv1.MaxPostHours + 24) * time.Hour
)

// Options builds an Agent.
type Options struct {
	ID        string // the bot's numeric id, as text: the subject token and Bot field
	TG        Telegram
	Pub       Publisher
	Joins     Durable                                    // joins and leaves; nil publishes them like the rest
	Covers    func(ctx context.Context, chat int64) bool // this bot is admin with the invite right there
	Now       func() time.Time
	Sleep     func(ctx context.Context, d time.Duration) // nil: real
	Log       *slog.Logger
	Username  func() string // the bot's @username, without "@"; nil or "" when unknown
	Decide    Decider       // ads' join-request decision; nil leaves requests pending
	StatePath string        // "" keeps state in memory only
}

// Channel is a registered channel: one where this bot is an administrator.
type Channel struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Username  string `json:"username,omitempty"`
	Owner     int64  `json:"owner"`
	Members   int    `json:"members"`
	CanPost   bool   `json:"can_post"`
	CanDelete bool   `json:"can_delete"`
}

type postRec struct {
	Campaign  int64     `json:"campaign"`
	ChatID    int64     `json:"chat_id"`
	MessageID int       `json:"message_id"`
	At        time.Time `json:"at"`
}

type askRec struct {
	AskID    string    `json:"ask_id"`
	Campaign int64     `json:"campaign"`
	ChatID   int64     `json:"chat_id"`
	Owner    int64     `json:"owner"`
	Message  int64     `json:"message"`
	Deadline time.Time `json:"deadline"`
}

type attrRec struct {
	Link string    `json:"link"`
	At   time.Time `json:"at"`
}

// Agent is one pool bot's publisher side. Safe for concurrent use.
type Agent struct {
	id     string
	tg     Telegram
	pub    Publisher
	joins  Durable
	covers func(context.Context, int64) bool
	decide Decider
	name   func() string
	now    func() time.Time
	sleep  func(context.Context, time.Duration)
	log    *slog.Logger
	path   string

	postMu sync.Mutex // one post at a time: keeps the idempotency key honest

	mu       sync.Mutex
	channels map[int64]Channel
	posts    map[string]postRec
	asks     map[int]*askRec
	askSeq   int
	attr     map[int64]map[int64]attrRec // advertiser chat → user → link
	joinSeen map[string]struct{}         // join requests already decided (replay guard)
	links    map[string]linkRec          // link requests already answered
	dirty    bool
}

// New builds an agent and loads its snapshot when StatePath is set.
func New(o Options) *Agent {
	a := &Agent{
		id: o.ID, tg: o.TG, pub: o.Pub, joins: o.Joins, covers: o.Covers, decide: o.Decide, name: o.Username, now: o.Now, sleep: o.Sleep, log: o.Log, path: o.StatePath,
		channels: map[int64]Channel{}, posts: map[string]postRec{}, asks: map[int]*askRec{}, attr: map[int64]map[int64]attrRec{},
		links: map[string]linkRec{},
	}
	if a.now == nil {
		a.now = time.Now
	}
	if a.sleep == nil {
		a.sleep = realSleep
	}
	if a.log == nil {
		a.log = slog.New(slog.DiscardHandler)
	}
	if a.covers == nil {
		a.covers = func(context.Context, int64) bool { return false }
	}
	if a.name == nil {
		a.name = func() string { return "" }
	}
	a.load()
	return a
}

// ID is the bot id the agent reports under.
func (a *Agent) ID() string { return a.id }

// Bot is the contract's "<kind>/<id>" name.
func (a *Agent) Bot() string { return publisherv1.JoinBot(publisherv1.BotMember, a.id) }

// Channels is a copy of the registered channels.
func (a *Agent) Channels() []Channel {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]Channel, 0, len(a.channels))
	for _, c := range a.channels {
		out = append(out, c)
	}
	return out
}

func realSleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}

// Run drives the timed work (hourly sampling, ask expiry, state snapshots)
// until ctx ends.
func (a *Agent) Run(ctx context.Context) {
	sample := time.NewTicker(SampleEvery)
	sweep := time.NewTicker(sweepEvery)
	save := time.NewTicker(saveEvery)
	defer sample.Stop()
	defer sweep.Stop()
	defer save.Stop()
	for {
		select {
		case <-ctx.Done():
			a.save()
			return
		case <-sample.C:
			a.Sample(ctx)
		case <-sweep.C:
			a.Sweep(ctx)
		case <-save.C:
			a.save()
		}
	}
}

// call runs one Telegram call with a timeout. A 429 is waited out as Telegram
// asked (capped) and the call is made once more.
func (a *Agent) call(ctx context.Context, fn func(ctx context.Context) error) error {
	for attempt := 0; ; attempt++ {
		cctx, cancel := context.WithTimeout(ctx, callTimeout)
		err := fn(cctx)
		cancel()
		var api *tg.APIError
		if attempt == 0 && errors.As(err, &api) && api.Code == 429 && api.RetryAfter <= maxRetryWait {
			a.log.Warn("telegram rate limited, waiting", "bot", a.id, "retry_after", api.RetryAfter.String())
			a.sleep(ctx, max(api.RetryAfter, time.Second))
			if ctx.Err() != nil {
				return err
			}
			continue
		}
		return err
	}
}

// report sends a join or leave. Money depends on it, so it goes through the
// durable queue, in order with the chat's other events.
func (a *Agent) report(ctx context.Context, e publisherv1.Join) {
	if a.joins == nil {
		a.emit(ctx, publisherv1.SubjJoin, e)
		return
	}
	if err := e.Validate(); err != nil {
		a.log.Error("refusing to queue an invalid join", "err", err)
		return
	}
	// The queue logs its own failure; there is nothing else to do with it here.
	_ = a.joins.Add(publisherv1.SubjJoin, "chat:"+idText(e.AdvertiserChat), e, false)
}

// emit publishes best-effort: a lost event is repaired by the next sample.
func (a *Agent) emit(ctx context.Context, subject string, payload interface{ Validate() error }) bool {
	if err := payload.Validate(); err != nil {
		a.log.Error("refusing to publish an invalid event", "subject", subject, "err", err)
		return false
	}
	if a.pub == nil {
		return false
	}
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := a.pub.Publish(pctx, subject, payload); err != nil {
		a.log.Warn("publishing failed", "subject", subject, "err", err)
		return false
	}
	return true
}

func (a *Agent) mark() { a.dirty = true } // callers hold a.mu

// mapTG turns a Telegram failure into the error a requester sees.
func mapTG(err error) error {
	var api *tg.APIError
	if errors.As(err, &api) {
		d := strings.ToLower(api.Description)
		switch {
		case api.Code == 429:
			e := errorsv1.New(errorsv1.CodeResourceExhausted, "telegram is rate limiting this bot").WithRetryable(true)
			if secs := int(api.RetryAfter / time.Second); secs > 0 {
				e = e.WithDetail(memberv1.DetailRetryAfter, strconv.Itoa(secs))
			}
			return e
		case api.Code == 403 || strings.Contains(d, "not enough rights") || strings.Contains(d, "chat not found") ||
			strings.Contains(d, "administrator rights"):
			return errorsv1.New(errorsv1.CodeFailedPrecondition, "the bot has no right to do this in that chat")
		case api.Code == 400:
			return errorsv1.New(errorsv1.CodeInvalidArgument, "telegram refused the request")
		}
	}
	return errorsv1.New(errorsv1.CodeUnavailable, "telegram is unavailable").WithRetryable(true)
}

func idText(n int64) string { return strconv.FormatInt(n, 10) }
