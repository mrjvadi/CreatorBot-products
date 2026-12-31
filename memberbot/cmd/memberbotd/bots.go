package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/memberbot/internal/checker"
	"github.com/mrjvadi/memberbot/internal/pool"
	"github.com/mrjvadi/memberbot/internal/poster"
	"github.com/mrjvadi/memberbot/internal/publish"
	"github.com/mrjvadi/memberbot/internal/store"
	"github.com/mrjvadi/memberbot/internal/updates"
)

// poolBot is one token's Telegram client next to its pool entry.
type poolBot struct {
	bot    *pool.Bot
	client *tg.Client // nil when the token was malformed
	index  int        // 1-based position in the configuration; the only name a log may use
}

// buildBots makes one checker, client and pool entry per token. A token the
// client library refuses to parse costs that bot, not the pool: it is listed
// unhealthy. With no token at all the pool is one bot that answers everything
// unverifiable, as the single-token service always did. If every token is
// malformed there is nothing to run, and that is a configuration error.
func buildBots(cfg config, log *slog.Logger) ([]poolBot, error) {
	tokens := cfg.poolTokens()
	if len(tokens) == 0 {
		log.Error("no bot token is set (MEMBERBOT_TOKENS, MEMBERBOT_TOKENS_FILE or BOT_TOKEN): every membership check will be answered unverifiable")
		return []poolBot{{bot: pool.NewBot(checker.New(nil, cfg.Checker, nil, log), nil)}}, nil
	}
	var opts []tg.Option
	if cfg.APIBase != "" {
		opts = append(opts, tg.WithBase(cfg.APIBase))
	}
	out := make([]poolBot, 0, len(tokens))
	usable := 0
	for i, token := range tokens {
		client, err := tg.New(token, opts...)
		if err != nil {
			// tg's message never carries the token.
			log.Error("a pool token is malformed; that bot is unhealthy", "bot", i+1, "err", err)
			b := pool.NewBot(checker.New(nil, cfg.Checker, nil, log), nil)
			b.Reject()
			out = append(out, poolBot{bot: b, index: i + 1})
			continue
		}
		usable++
		// A nil interface, not a nil *tg.Client, is how the checker tells "no token".
		b := pool.NewBot(checker.New(client, cfg.Checker, nil, log), client)
		out = append(out, poolBot{bot: b, client: client, index: i + 1})
	}
	if usable == 0 {
		return nil, errors.New("config: every token in the pool is malformed")
	}
	return out, nil
}

// meRecorder remembers what getMe answered, so the pool entry gets the bot's
// id and @name from the call that verified its token.
type meRecorder struct {
	c  *tg.Client
	me tg.User
}

func (m *meRecorder) GetMe(ctx context.Context) (tg.User, error) {
	u, err := m.c.GetMe(ctx)
	if err == nil {
		m.me = u
	}
	return u, err
}

// runner owns the goroutines of the pool's bots, so one can be started and
// stopped while the others run.
type runner struct {
	ctx  context.Context
	wg   *sync.WaitGroup
	pool *pool.Pool
	pw   publisherWiring
	cfg  config
	log  *slog.Logger

	helper *poster.Service // nil: helpers are not served here

	mu      sync.Mutex
	running map[*pool.Bot]*running
	roles   map[int64]store.Role // set by the operator; no entry = member only
}

// running is one started bot.
type running struct {
	client *tg.Client
	cancel context.CancelFunc
	done   chan struct{}
	agent  *publish.Agent // nil until getMe passed
}

func newRunner(ctx context.Context, wg *sync.WaitGroup, p *pool.Pool, pw publisherWiring, cfg config, log *slog.Logger) *runner {
	return &runner{ctx: ctx, wg: wg, pool: p, pw: pw, cfg: cfg, log: log, running: map[*pool.Bot]*running{}, roles: map[int64]store.Role{}}
}

// runBots starts the configured bots. A token Telegram rejects marks only its
// bot unhealthy; when every one is rejected, and no bot can be added at run
// time (fatal is not nil), there is nothing left to serve and the first reason
// goes to fatal.
func (r *runner) runBots(bots []poolBot, fatal chan<- error) {
	var rejected atomic.Int64
	usable := 0
	for _, pb := range bots {
		if pb.client != nil {
			usable++
		}
	}
	for _, pb := range bots {
		if pb.client == nil {
			continue
		}
		r.start(pb, func(err error) {
			if int(rejected.Add(1)) == usable && fatal != nil {
				select {
				case fatal <- fmt.Errorf("pool bot %d: %w", pb.index, err):
				default:
				}
			}
		})
	}
}

// start verifies one bot's token and then polls for it until it is stopped.
func (r *runner) start(pb poolBot, onRejected func(error)) {
	ctx, cancel := context.WithCancel(r.ctx)
	entry := &running{client: pb.client, cancel: cancel, done: make(chan struct{})}
	r.mu.Lock()
	r.running[pb.bot] = entry
	r.mu.Unlock()
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer close(entry.done)
		rec := &meRecorder{c: pb.client}
		if err := verifyToken(ctx, rec, time.Second, 30*time.Second, r.log); err != nil {
			pb.bot.Reject()
			r.log.Error("a pool bot is unhealthy", "bot", pb.index, "err", err)
			onRejected(err)
			return
		}
		if ctx.Err() != nil {
			return
		}
		pb.bot.SetIdentity(rec.me.ID, rec.me.Username)
		r.applyRole(pb.bot)
		r.poll(ctx, pb, entry, rec.me.ID)
	}()
}

func (r *runner) poll(ctx context.Context, pb poolBot, entry *running, id int64) {
	agent := r.pw.agentFor(pb, id, r.log)
	r.mu.Lock()
	entry.agent = agent
	r.mu.Unlock()
	if !r.cfg.PollUpdates {
		r.log.Info("update polling is off (POLL_UPDATES=false): the admin map fills only from Telegram's answers; publisher posts and asks are not served here", "bot", pb.index)
		return
	}
	if err := r.pw.hub.ServeAgent(r.pw.conn, agent, r.log); err != nil {
		r.log.Error("serving publisher requests failed", "bot", pb.index, "err", err)
	}
	var agentDone sync.WaitGroup
	agentDone.Add(1)
	go func() { defer agentDone.Done(); agent.Run(ctx) }()
	sink := fanSink{Sink: r.pool.Sink(pb.bot), agent: agent, bot: pb.bot}
	if r.helper != nil {
		sink.helper = &helperUpdates{ctx: ctx, s: r.helper, id: id, tg: pb.client, name: pb.bot.Username,
			slots: make(chan struct{}, startsAtOnce)}
	}
	(&updates.Poller{Source: pb.client, Sink: sink, Log: r.log}).Run(ctx)
	agentDone.Wait()
}

// entry is a started bot's client and publisher agent.
func (r *runner) entry(b *pool.Bot) (*tg.Client, *publish.Agent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.running[b]
	if e == nil {
		return nil, nil
	}
	return e.client, e.agent
}

// stop ends one bot's goroutines and waits for them, so that the same token is
// never polled twice.
func (r *runner) stop(ctx context.Context, b *pool.Bot) {
	r.mu.Lock()
	e := r.running[b]
	delete(r.running, b)
	r.mu.Unlock()
	if e == nil {
		return
	}
	e.cancel()
	select {
	case <-e.done:
	case <-ctx.Done():
		r.log.Warn("a removed bot is slow to stop")
	}
	r.mu.Lock()
	agent := e.agent
	r.mu.Unlock()
	if agent != nil {
		r.pw.hub.Remove(agent)
	}
}

// publisherWiring is what a bot's publisher agent needs from the process.
type publisherWiring struct {
	conn     *natsx.Conn
	hub      *publish.Hub
	joins    publish.Durable
	stateDir string
}

// agentFor builds the publisher agent of one verified bot and adds it to the hub.
func (w publisherWiring) agentFor(pb poolBot, id int64, log *slog.Logger) *publish.Agent {
	idText := strconv.FormatInt(id, 10)
	o := publish.Options{ID: idText, TG: pb.client, Pub: w.conn, Joins: w.joins, Log: log,
		Covers: pb.bot.Covers, Username: pb.bot.Username,
		// Ads decides shared-link join requests (LAW-ADS-LINK-01); until it
		// serves the subject every request stays pending, never approved.
		Decide: func(ctx context.Context, req memberv1.JoinDecideRequest) (memberv1.JoinDecision, error) {
			return natsx.Request[memberv1.JoinDecideRequest, memberv1.JoinDecision](ctx, w.conn, memberv1.SubjJoinDecide, req)
		}}
	if w.stateDir != "" {
		o.StatePath = filepath.Join(w.stateDir, "publisher-"+idText+".json")
	}
	a := publish.New(o)
	w.hub.Add(a)
	return a
}

func entries(bots []poolBot) []*pool.Bot {
	out := make([]*pool.Bot, len(bots))
	for i, pb := range bots {
		out[i] = pb.bot
	}
	return out
}
