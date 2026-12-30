package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/memberbot/internal/checker"
	"github.com/mrjvadi/memberbot/internal/pool"
	"github.com/mrjvadi/memberbot/internal/poster"
	"github.com/mrjvadi/memberbot/internal/store"
)

// The operator's changes to the pool (panel/SPEC-PLATFORM-BOTS.md step 5). A
// token enters through Add, is sealed before it is stored, and leaves this
// process only toward Telegram: no reply or log line carries one.

const (
	probeBudget    = 8 * time.Second // for asking Telegram about candidate chats
	telegramBudget = 8 * time.Second
	demandWindow   = 30 * 24 * time.Hour
	demandRows     = 500
	adsCaller      = "ads"
)

// addedIndex is what logs call a bot the operator added: it has no position in
// the configuration.
const addedIndex = 0

func openStore(ctx context.Context, cfg config, log *slog.Logger) (*store.Store, error) {
	if cfg.DatabaseURL == "" {
		return nil, nil //nolint:nilnil // no database is a supported setup
	}
	if !cfg.Box.Available() {
		log.Error("MEMBERBOT_TOKEN_KEY is not set: bots cannot be added, and added ones cannot be used")
	}
	return store.Open(ctx, cfg.DatabaseURL)
}

type manager struct {
	r      *runner
	db     *store.Store // nil: the pool is what the environment says
	cfg    config
	log    *slog.Logger
	demand *demandLog
	poster *poster.Service // nil: helpers are not served here

	mu sync.Mutex // one change at a time
}

func newManager(r *runner, db *store.Store, cfg config, log *slog.Logger) *manager {
	return &manager{r: r, db: db, cfg: cfg, log: log, demand: newDemandLog(db, log)}
}

func (m *manager) manageable() bool { return m.db != nil && m.cfg.Box.Available() }

func (m *manager) ready() error {
	if m.manageable() {
		return nil
	}
	return errorsv1.New(errorsv1.CodeFailedPrecondition, "this member-bot has no database or token key").
		WithReason(memberv1.ReasonPoolStoreOff)
}

func sealAAD(id int64) string { return "memberbot:pool:" + strconv.FormatInt(id, 10) }

// startAdded brings the added bots back after a restart. One that cannot be
// opened is listed unhealthy, so the operator sees it.
func (m *manager) startAdded(ctx context.Context) error {
	rows, err := m.db.Bots(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if m.inEnv(row.ID) {
			m.log.Warn("a bot added in the panel is also configured in the environment; the environment's is used", "bot_id", row.ID)
			continue
		}
		token, err := m.cfg.Box.Open(row.Token, sealAAD(row.ID))
		if err == nil {
			err = m.begin(token, row.ID, row.Username, row.Suggest)
		}
		if err != nil {
			m.log.Error("an added bot cannot be used", "bot_id", row.ID, "err", err)
			b := m.newBot(nil)
			b.SetIdentity(row.ID, row.Username)
			b.SetSource(memberv1.SourcePanel)
			b.SetSuggest(row.Suggest)
			m.r.applyRole(b)
			b.Reject()
			m.r.pool.Add(b)
		}
	}
	return nil
}

// inEnv reports whether the configuration holds a token of this bot. The id is
// the part of a token before the colon, known before getMe answers.
func (m *manager) inEnv(id int64) bool {
	prefix := strconv.FormatInt(id, 10) + ":"
	return slices.ContainsFunc(m.cfg.poolTokens(), func(t string) bool { return strings.HasPrefix(t, prefix) })
}

func (m *manager) client(token string) (*tg.Client, error) {
	var opts []tg.Option
	if m.cfg.APIBase != "" {
		opts = append(opts, tg.WithBase(m.cfg.APIBase))
	}
	return tg.New(token, opts...)
}

func (m *manager) newBot(client *tg.Client) *pool.Bot {
	if client == nil {
		return pool.NewBot(checker.New(nil, m.cfg.Checker, nil, m.log), nil)
	}
	return pool.NewBot(checker.New(client, m.cfg.Checker, nil, m.log), client)
}

// begin puts an added bot into the running pool.
func (m *manager) begin(token string, id int64, username string, suggest bool) error {
	client, err := m.client(token)
	if err != nil {
		return err
	}
	b := m.newBot(client)
	b.SetIdentity(id, username)
	b.SetSource(memberv1.SourcePanel)
	b.SetSuggest(suggest)
	m.r.applyRole(b)
	// The placeholder of a pool with no token at all has nothing more to say.
	for _, old := range m.r.pool.Bots() {
		if old.ID() == 0 && len(m.cfg.poolTokens()) == 0 {
			m.r.pool.Remove(context.Background(), old, nil)
		}
	}
	m.r.pool.Add(b)
	m.r.start(poolBot{bot: b, client: client, index: addedIndex}, func(error) {})
	return nil
}

// getMe asks Telegram who the token is.
func getMe(ctx context.Context, client *tg.Client) (tg.User, error) {
	ctx, cancel := context.WithTimeout(ctx, telegramBudget)
	defer cancel()
	me, err := client.GetMe(ctx)
	var api *tg.APIError
	switch {
	case err == nil:
		return me, nil
	case errors.As(err, &api) && (api.Code == 401 || api.Code == 404):
		return tg.User{}, errorsv1.New(errorsv1.CodeInvalidArgument, "telegram refused the token").WithReason(memberv1.ReasonTokenRejected)
	}
	return tg.User{}, errorsv1.New(errorsv1.CodeUnavailable, "telegram did not answer")
}

func invalid(err error) error { return errorsv1.New(errorsv1.CodeInvalidArgument, err.Error()) }

var errInPool = errorsv1.New(errorsv1.CodeAlreadyExists, "that bot is already in the pool")

// Add verifies a token, seals it, stores it and starts the bot.
func (m *manager) Add(ctx context.Context, req memberv1.PoolAddRequest) (memberv1.PoolActionReply, error) {
	var none memberv1.PoolActionReply
	if err := req.Validate(); err != nil {
		return none, invalid(err)
	}
	if err := m.ready(); err != nil {
		return none, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	client, err := m.client(req.Token)
	if err != nil {
		return none, errorsv1.New(errorsv1.CodeInvalidArgument, "that is not a bot token").WithReason(memberv1.ReasonTokenRejected)
	}
	me, err := getMe(ctx, client)
	if err != nil {
		return none, err
	}
	if m.inEnv(me.ID) || m.find(me.ID) != nil {
		return none, errInPool
	}
	sealed, err := m.cfg.Box.Seal(req.Token, sealAAD(me.ID))
	if err != nil {
		return none, fmt.Errorf("seal: %w", err)
	}
	err = m.db.Add(ctx, req.Actor, store.Bot{ID: me.ID, Username: me.Username, Token: sealed})
	if errors.Is(err, store.ErrExists) {
		return none, errInPool
	}
	if err != nil {
		return none, err
	}
	if req.Poster || req.NoMember {
		role := store.Role{Member: !req.NoMember, Poster: req.Poster}
		if err := m.db.SetRole(ctx, req.Actor, me.ID, role, me.Username); err != nil {
			return none, err
		}
		m.r.setRole(me.ID, role)
	} else {
		m.r.forgetRole(me.ID)
	}
	if err := m.begin(req.Token, me.ID, me.Username, true); err != nil {
		return none, err
	}
	m.log.Info("a bot was added to the pool", "bot_id", me.ID, "actor", req.Actor)
	return memberv1.PoolActionReply{Bot: m.r.pool.Row(m.find(me.ID))}, nil
}

func (m *manager) find(id int64) *pool.Bot {
	for _, b := range m.r.pool.Bots() {
		if b.ID() == id {
			return b
		}
	}
	return nil
}

var errNoBot = errorsv1.New(errorsv1.CodeNotFound, "no such bot in the pool")

// added is the pool's bot with the id, if the operator may change it.
func (m *manager) added(id int64) (*pool.Bot, error) {
	b := m.find(id)
	switch {
	case b == nil:
		return nil, errNoBot
	case b.Source() != memberv1.SourcePanel:
		return nil, errorsv1.New(errorsv1.CodeFailedPrecondition, "that bot is configured on the server").WithReason(memberv1.ReasonEnvBot)
	}
	return b, nil
}

// Test asks Telegram whether a bot's token still works.
func (m *manager) Test(ctx context.Context, req memberv1.PoolBotRequest) (memberv1.PoolActionReply, error) {
	var none memberv1.PoolActionReply
	if err := req.Validate(); err != nil {
		return none, invalid(err)
	}
	if err := m.ready(); err != nil {
		return none, err
	}
	b := m.find(req.BotID)
	if b == nil {
		return none, errNoBot
	}
	client, _ := m.r.entry(b)
	if client == nil {
		return none, errorsv1.New(errorsv1.CodeFailedPrecondition, "that bot's token cannot be used").WithReason(memberv1.ReasonTokenRejected)
	}
	if err := m.db.Audit(ctx, req.Actor, store.ActionTest, b.ID(), b.Username()); err != nil {
		return none, err
	}
	if _, err := getMe(ctx, client); err != nil {
		return none, err
	}
	return memberv1.PoolActionReply{Bot: m.r.pool.Row(b)}, nil
}

// Suggest turns "offered to advertisers" on or off.
func (m *manager) Suggest(ctx context.Context, req memberv1.PoolSuggestRequest) (memberv1.PoolActionReply, error) {
	var none memberv1.PoolActionReply
	if err := req.Validate(); err != nil {
		return none, invalid(err)
	}
	if err := m.ready(); err != nil {
		return none, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := m.added(req.BotID)
	if err != nil {
		return none, err
	}
	if err := m.db.SetSuggest(ctx, req.Actor, req.BotID, req.On); err != nil {
		return none, err
	}
	b.SetSuggest(req.On)
	return memberv1.PoolActionReply{Bot: m.r.pool.Row(b)}, nil
}
