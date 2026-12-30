package service

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/platform-sdk-go/servicekey"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/lang"

	"github.com/mrjvadi/platformbots/internal/store"
)

// Queue is the NATS queue group of the service.
const Queue = "platformbots"

// Config is what the service needs besides its tenants.
type Config struct {
	Secret      string            // SERVICE_HMAC_SECRET: what the bots sign with
	PlatformKey ed25519.PublicKey // verifies the hub's identity header
	Admins      []int64           // PLATFORM_ADMINS
	Words       *lang.Bundle
	Log         *slog.Logger
	Now         func() time.Time
	Pool        Pool // the member-bot pool that says who is in a channel
	// Tokens is the page of the bots' tokens; nil: there is none.
	Tokens interface {
		Handler(actor func(*http.Request) int64) http.Handler
	}
}

type tenant struct {
	store    *store.Store
	features *features.Service
	join     join
	messages *messages
	buttons  *buttons
}

// Service serves every platform bot, each from its own tenant.
type Service struct {
	c       Config
	tenants map[string]tenant
}

// New builds the service over one opened store per bot.
func New(c Config, stores map[string]*store.Store) (*Service, error) {
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Log == nil {
		c.Log = slog.Default()
	}
	s := &Service{c: c, tenants: map[string]tenant{}}
	for bot, st := range stores {
		f, err := features.New(Catalogue(c.Words, bot), st, c.Log.With("bot", bot))
		if err != nil {
			return nil, err
		}
		j, err := s.newJoin(bot, st)
		if err != nil {
			return nil, err
		}
		s.tenants[bot] = tenant{st, f, j, s.newMessages(st), &buttons{texts: bottext.NewPGStore(st.Pool())}}
	}
	return s, nil
}

// authentic reports whether the caller is that bot.
func (s *Service) authentic(bot string, c pbotv1.Caller) bool {
	return c.ServiceID == pbotv1.Service(bot) &&
		subtle.ConstantTimeCompare([]byte(c.ServiceKey), []byte(servicekey.Derive(s.c.Secret, c.ServiceID))) == 1
}

// config is the state of every switch of one bot.
func (s *Service) config(ctx context.Context, bot string, c pbotv1.Caller) (pbotv1.ConfigReply, bool) {
	t, ok := s.tenants[bot]
	if !ok || !s.authentic(bot, c) {
		return pbotv1.ConfigReply{}, false
	}
	// Read the rows here: a failure must not answer with defaults and reopen
	// what was switched off; the bot keeps what it has.
	rows, err := t.store.Settings(ctx)
	if err != nil {
		s.c.Log.Warn("reading switches", "bot", bot, "err", err)
		return pbotv1.ConfigReply{}, false
	}
	set := t.features.Catalogue().Read(rows)
	out := pbotv1.ConfigReply{Features: map[string]bool{}}
	for _, key := range pbotv1.Keys(bot) {
		out.Features[key] = set.On(key)
	}
	if set.On(pbotv1.KeyForceJoin) {
		locks, err := t.store.Locks().Locks(ctx)
		if err != nil {
			s.c.Log.Warn("reading channels", "bot", bot, "err", err)
			return pbotv1.ConfigReply{}, false
		}
		out.Join = len(forcejoin.Items(locks)) > 0
	}
	// Like the switches: a failure must not undo what the operator arranged.
	if out.Buttons, err = t.buttons.arrangement(ctx); err != nil {
		s.c.Log.Warn("reading the buttons", "bot", bot, "err", err)
		return pbotv1.ConfigReply{}, false
	}
	return out, true
}

func (s *Service) seen(ctx context.Context, bot string, m pbotv1.Seen) {
	t, ok := s.tenants[bot]
	if !ok || m.User <= 0 || !s.authentic(bot, m.Caller) {
		return
	}
	if err := t.store.Seen(ctx, m.User, s.c.Now()); err != nil {
		s.c.Log.Warn("recording a user", "bot", bot, "err", err)
	}
}

// gateWorkers is how many gate questions of one bot are answered at once: each
// waits for the member-bot.
const gateWorkers = 8

// Serve answers the bots over NATS.
func (s *Service) Serve(conn *natsx.Conn) error {
	for bot := range s.tenants {
		if err := s.serve(conn, bot); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) serve(conn *natsx.Conn, bot string) error {
	config := answer(func(ctx context.Context, req pbotv1.ConfigRequest) (pbotv1.ConfigReply, bool) {
		reply, ok := s.config(ctx, bot, req.Caller)
		if t, known := s.tenants[bot]; ok && known {
			s.declare(ctx, bot, t, req.Declaration)
		}
		return reply, ok
	})
	if err := conn.QueueRespond(pbotv1.SubjConfig(bot), Queue, config); err != nil {
		return err
	}
	// An event: nobody waits for an answer, so respond sends none.
	err := conn.QueueRespond(pbotv1.SubjSeen(bot), Queue, func(ctx context.Context, body []byte) (any, error) {
		m, err := natsx.Decode[pbotv1.Seen](body)
		if err != nil {
			return nil, err
		}
		s.seen(ctx, bot, m)
		return nil, nil
	})
	if err != nil {
		return err
	}
	gate := answer(func(ctx context.Context, req pbotv1.GateRequest) (pbotv1.GateReply, bool) {
		return s.gate(ctx, bot, req)
	})
	claim := answer(func(ctx context.Context, req pbotv1.BroadcastClaim) (pbotv1.BroadcastClaimReply, bool) {
		return s.claim(ctx, bot, req)
	})
	if err := conn.QueueRespond(pbotv1.SubjBroadcastClaim(bot), Queue, claim); err != nil {
		return err
	}
	settle := answer(func(ctx context.Context, req pbotv1.BroadcastSettle) (pbotv1.BroadcastSettleReply, bool) {
		return s.settle(ctx, bot, req)
	})
	if err := conn.QueueRespond(pbotv1.SubjBroadcastSettle(bot), Queue, settle); err != nil {
		return err
	}
	// One subscription handles one message at a time.
	for range gateWorkers {
		if err := conn.QueueRespond(pbotv1.SubjGate(bot), Queue, gate); err != nil {
			return err
		}
	}
	return nil
}

// answer turns a question into a transport handler; the reply is the errors/v1
// envelope natsx.Request reads.
func answer[Req, Res any](fn func(context.Context, Req) (Res, bool)) natsx.Handler {
	return func(ctx context.Context, body []byte) (any, error) {
		req, err := natsx.Decode[Req](body)
		if err != nil {
			return nil, err
		}
		reply, ok := fn(ctx, req)
		if !ok {
			return nil, errRefused
		}
		return errorsv1.Ok(reply), nil
	}
}
