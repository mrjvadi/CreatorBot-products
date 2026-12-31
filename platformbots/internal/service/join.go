package service

// Forced join of the platform's bots, on kit/forcejoin. No bot token is here:
// the member-bot pool, admin in the channel, says who is in it, so a channel is
// named by its number and its join link is the operator's own. When the pool
// cannot say, the person goes on.

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/membership"
	"github.com/mrjvadi/products/kit/panelapi"

	"github.com/mrjvadi/platformbots/internal/store"
)

// Pool is what the member-bot pool answers.
type Pool interface {
	Check(ctx context.Context, chat, user int64) (memberv1.CheckReply, error)
	Standing(ctx context.Context, chat int64) (memberv1.StandingReply, error)
	Suggest(ctx context.Context) (memberv1.SuggestReply, error)
}

const (
	poolTimeout = 2 * time.Second
	memberFor   = time.Minute // how long a definite "in" is believed
)

// NATSPool asks the pool over conn.
type NATSPool struct{ Conn *natsx.Conn }

// Check implements Pool.
func (p NATSPool) Check(ctx context.Context, chat, user int64) (memberv1.CheckReply, error) {
	return ask[memberv1.CheckRequest, memberv1.CheckReply](ctx, p.Conn, memberv1.SubjCheck, memberv1.CheckRequest{Caller: Queue, ChatID: chat, TelegramID: user})
}

// Standing implements Pool.
func (p NATSPool) Standing(ctx context.Context, chat int64) (memberv1.StandingReply, error) {
	return ask[memberv1.StandingRequest, memberv1.StandingReply](ctx, p.Conn, memberv1.SubjStanding, memberv1.StandingRequest{Caller: Queue, ChatID: chat})
}

// Suggest implements Pool.
func (p NATSPool) Suggest(ctx context.Context) (memberv1.SuggestReply, error) {
	return ask[memberv1.SuggestRequest, memberv1.SuggestReply](ctx, p.Conn, memberv1.SubjSuggest, memberv1.SuggestRequest{Caller: Queue})
}

// Bots lists the pool, so that none of its bots becomes a platform bot.
func (p NATSPool) Bots(ctx context.Context) ([]memberv1.PoolBot, error) {
	reply, err := ask[memberv1.PoolRequest, memberv1.PoolReply](ctx, p.Conn, memberv1.SubjAdminPool, memberv1.PoolRequest{Caller: Queue})
	return reply.Bots, err
}

func ask[Req, Res any](ctx context.Context, conn *natsx.Conn, subject string, req Req) (Res, error) {
	ctx, cancel := context.WithTimeout(ctx, poolTimeout)
	defer cancel()
	return natsx.Request[Req, Res](ctx, conn, subject, req)
}

// viaPool is kit/forcejoin's view of the pool: who is in a chat, and whether it
// can be asked at all. It is also the Verifier's API, which here has no bot of
// its own.
type viaPool struct{ pool Pool }

func (v viaPool) Check(ctx context.Context, chat, user int64) membership.Result {
	r, err := v.pool.Check(ctx, chat, user)
	switch {
	case err != nil || r.Unverifiable:
		return membership.Result{Verdict: membership.Unknown}
	case r.Member:
		return membership.Result{Verdict: membership.In}
	}
	return membership.Result{Verdict: membership.Out}
}

func (v viaPool) Verifiable(ctx context.Context, chat int64) (bool, string) {
	r, err := v.pool.Standing(ctx, chat)
	if err != nil || !r.Covered {
		return false, ""
	}
	return true, "member"
}

func (v viaPool) Channel(ctx context.Context, chat int64) (linkv1.Channel, bool) {
	ok, _ := v.Verifiable(ctx, chat)
	return linkv1.Channel{ChatID: chat}, ok
}

var errNoBot = errors.New("platformbots: no bot token here")

func (viaPool) GetChat(context.Context, string) (tg.Chat, error) { return tg.Chat{}, errNoBot }
func (viaPool) GetChatMember(context.Context, int64, int64) (tg.ChatMember, error) {
	return tg.ChatMember{}, errNoBot
}
func (viaPool) CreateChatInviteLink(context.Context, int64, tg.InviteLinkOpts) (tg.ChatInviteLink, error) {
	return tg.ChatInviteLink{}, errNoBot
}

// join is one bot's forced join.
type join struct {
	engine  *forcejoin.Engine
	reports *forcejoin.Reports
	locks   forcejoin.Service
}

func (s *Service) newJoin(bot string, st *store.Store) (join, error) {
	log := s.c.Log.With("bot", bot)
	pool := viaPool{s.c.Pool}
	verifier := forcejoin.Verifier{API: pool, Member: pool}
	repo := audited{Repo: st.Locks(), s: s, t: tenant{store: st}}
	reports := forcejoin.NewReports(st.Pool(), st.Locks(), verifier, pool, log)
	engine, err := forcejoin.New(forcejoin.Config{Members: pool, OpenOnUnknown: true, CacheFor: memberFor,
		Observe: reports.Observe, Log: log, Now: s.c.Now})
	return join{engine: engine, reports: reports,
		locks: forcejoin.Service{Repo: reports.Track(repo), Verifier: verifier}}, err
}

// Start keeps the join records until ctx ends; the returned func waits for what
// is still being written.
func (s *Service) Start(ctx context.Context) (wait func()) {
	var waits []chan struct{}
	for bot, t := range s.tenants {
		if err := t.join.reports.Sync(ctx); err != nil {
			s.c.Log.Warn("matching the join records to the channels", "bot", bot, "err", err)
		}
		done := make(chan struct{})
		waits = append(waits, done)
		go func() { defer close(done); t.join.reports.Recorder.Run(ctx) }()
	}
	return func() {
		for _, done := range waits {
			<-done
		}
	}
}

// gate says what the person has still to join. Not ok: the bot lets them
// through.
func (s *Service) gate(ctx context.Context, bot string, req pbotv1.GateRequest) (pbotv1.GateReply, bool) {
	t, ok := s.tenants[bot]
	if !ok || req.User <= 0 || !s.authentic(ctx, bot, req.Caller) {
		return pbotv1.GateReply{}, false
	}
	open := pbotv1.GateReply{Open: true, Items: []pbotv1.GateItem{}}
	if !t.features.Snapshot(ctx).On(pbotv1.KeyForceJoin) {
		return open, true
	}
	locks, err := t.store.Locks().Locks(ctx)
	if err != nil {
		s.c.Log.Warn("reading channels", "bot", bot, "err", err)
		return pbotv1.GateReply{}, false
	}
	r := t.join.engine.Check(ctx, req.User, forcejoin.Items(locks), forcejoin.CheckOptions{})
	if r.Open() {
		return open, true
	}
	out := pbotv1.GateReply{Items: []pbotv1.GateItem{}}
	for _, it := range append(r.Missing, r.Offered...) {
		out.Items = append(out.Items, pbotv1.GateItem{Title: it.Title, URL: it.URL})
	}
	return out, true
}

// audited records every change an operator makes to the channels.
type audited struct {
	forcejoin.Repo
	s *Service
	t tenant
}

func describe(l forcejoin.Lock) string {
	state := "on"
	if !l.Active {
		state = "off"
	}
	return strings.Join([]string{strconv.FormatInt(l.ChatID, 10), state, l.URL, l.Title}, " ")
}

func (a audited) Add(ctx context.Context, l forcejoin.Lock) (forcejoin.Lock, error) {
	l.CreatedBy = actorOf(ctx)
	out, err := a.Repo.Add(ctx, l)
	if err == nil {
		a.s.audit(ctx, a.t, "join.add", describe(out))
	}
	return out, err
}

func (a audited) Patch(ctx context.Context, id int64, p forcejoin.Patch) (forcejoin.Lock, error) {
	out, err := a.Repo.Patch(ctx, id, p)
	if err == nil {
		a.s.audit(ctx, a.t, "join.change", describe(out))
	}
	return out, err
}

func (a audited) Delete(ctx context.Context, id int64) error {
	err := a.Repo.Delete(ctx, id)
	if err == nil {
		a.s.audit(ctx, a.t, "join.remove", strconv.FormatInt(id, 10))
	}
	return err
}

type joinCounts struct {
	LockID  int64 `json:"lock_id"`
	Viewers int   `json:"viewers"`
	Members int   `json:"members"`
}

type poolBot struct {
	Username string `json:"username"`
	AddURL   string `json:"add_url"`
}

// joinRoutes serves kit/forcejoin's lock routes and, beside them, what each
// channel's join button did and which pool bots to make admin.
func (s *Service) joinRoutes(m *http.ServeMux, bot string, t tenant) {
	allow := func(r *http.Request) bool { return operator(r) != 0 }
	forcejoin.Routes(m, forcejoin.HTTP{Service: t.join.locks, Allow: allow,
		Off: func(ctx context.Context) bool { return !t.features.Snapshot(ctx).On(pbotv1.KeyForceJoin) }})
	m.HandleFunc("GET /api/join", func(w http.ResponseWriter, r *http.Request) {
		runs, err := t.join.reports.Runs.LiveRuns(r.Context())
		if err != nil {
			s.fail(w, bot, "join records", err)
			return
		}
		counts := []joinCounts{}
		for _, run := range runs {
			if id, err := strconv.ParseInt(strings.TrimPrefix(run.Subject, "lock:"), 10, 64); err == nil {
				counts = append(counts, joinCounts{id, run.Viewers, run.Members})
			}
		}
		bots := []poolBot{}
		// The page still works when the pool does not answer.
		if got, err := s.c.Pool.Suggest(r.Context()); err == nil {
			for _, b := range got.Bots {
				bots = append(bots, poolBot{b.Username, b.AddURL})
			}
		}
		panelapi.Reply(w, http.StatusOK, map[string]any{"counts": counts, "pool": bots})
	})
}
