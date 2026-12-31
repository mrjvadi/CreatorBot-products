// memberbotd is the platform's member-bot: it answers svc.v1.member.check —
// "is this user in this chat?" — for the services that cannot look into a
// customer's channel themselves, using one Telegram bot the advertisers have
// made an admin (DESIGN.md). Its cache is memory; the one database, optional,
// holds the bots the operator adds from the panel (manage.go).
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	servicev1 "github.com/mrjvadi/platform-contracts/service/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/run"

	"github.com/mrjvadi/memberbot/internal/pool"
	"github.com/mrjvadi/memberbot/internal/publish"
	"github.com/mrjvadi/memberbot/migrations"
)

var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
		os.Exit(run.Migrate(log, run.MigrateSpec{Product: "memberbot", Binary: "memberbotd", FS: migrations.FS, ProbeTable: "pool_bots"}, os.Args[2:]))
	}
	cfg, err := loadConfig()
	level := slog.LevelInfo
	if err == nil {
		level = cfg.LogLevel
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	if err != nil {
		log.Error("memberbotd stopped", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := serveAll(ctx, cfg, log); err != nil {
		log.Error("memberbotd stopped", "err", err)
		os.Exit(1)
	}
}

// serveAll is everything main does after the environment is read, so a test can
// start the real wiring against a fake Bot API and a real broker.
func serveAll(parent context.Context, cfg config, log *slog.Logger) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	bots, err := buildBots(cfg, log)
	if err != nil {
		return err
	}
	db, err := openStore(ctx, cfg, log)
	if err != nil {
		return err
	}
	if db != nil {
		defer db.Close()
	}

	conn, err := natsx.Connect(cfg.NATSURL, "memberbotd/"+version, log, natsx.WithEnvAuth(), natsx.WithEnvIdentity())
	if err != nil {
		return err
	}
	closeConn := func() { conn.Close() }
	defer func() {
		if closeConn != nil {
			closeConn()
		}
	}()
	// Joins and coverage changes wait here until ads says it has them.
	queue := openQueue(cfg, conn, log)
	defer func() { _ = queue.Close() }()
	p := pool.New(entries(bots), confirmed{conn: conn, queue: queue}, nil, log)
	hub := &publish.Hub{}
	var bg sync.WaitGroup
	rn := newRunner(ctx, &bg, p, publisherWiring{conn: conn, hub: hub, joins: queue, stateDir: cfg.PublisherStateDir}, cfg, log)
	manage := newManager(rn, db, cfg, log)
	manage.poster = newPoster(rn, db, conn, cfg, log)
	rn.helper = manage.poster
	if err := manage.loadRoles(ctx); err != nil {
		return err
	}
	if db != nil {
		p.OnDemand = manage.demand.heard
	}
	if err := serve(conn, p, manage, log); err != nil {
		return err
	}
	if err := hub.Serve(conn, log); err != nil {
		return err
	}

	identity := servicev1.Identity{Name: "memberbot", Version: version, Instance: cfg.Instance}
	if err := identity.Validate(); err != nil {
		return err
	}
	srv := &http.Server{Addr: cfg.HealthAddr, Handler: newHealth(identity, conn, len(cfg.poolTokens()) > 0 || db != nil), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("health server", "err", err)
		}
	}()

	bg.Add(1)
	go func() { defer bg.Done(); queue.Run(ctx) }()
	if db != nil {
		bg.Add(1)
		go func() { defer bg.Done(); manage.demand.run(ctx) }()
	}
	fatal := make(chan error, 1)
	// Checks are already being answered while the verifiers run; until getMe
	// passes, they simply fail at Telegram and come back unverifiable.
	// With a database the operator can add a bot, so bad env tokens end nothing.
	if db == nil {
		rn.runBots(bots, fatal)
	} else {
		rn.runBots(bots, nil)
		if err := manage.startAdded(ctx); err != nil {
			return err
		}
	}

	log.Info("memberbotd listening", "version", version, "instance", cfg.Instance, "bots", len(p.Bots()),
		"poll_updates", cfg.PollUpdates, "api_base_custom", cfg.APIBase != "", "health", cfg.HealthAddr)

	var runErr error
	select {
	case <-ctx.Done():
		log.Info("shutting down")
	case runErr = <-fatal:
	}
	cancel()
	bg.Wait()
	closeConn() // drain: answer what is in flight, then stop
	closeConn = nil
	shutdown, stopShutdown := context.WithTimeout(context.Background(), 15*time.Second)
	defer stopShutdown()
	_ = srv.Shutdown(shutdown)
	return runErr
}

// verifyToken calls getMe until it gets an answer. A 401 means the token is
// wrong — a restart will not fix it — so it ends the process with a clear
// message (no token in it). Anything else (network, 5xx, 429) is retried with
// growing waits: Telegram being away is not the operator's mistake.
func verifyToken(ctx context.Context, c interface {
	GetMe(context.Context) (tg.User, error)
}, minWait, maxWait time.Duration, log *slog.Logger) error {
	wait := minWait
	for {
		me, err := c.GetMe(ctx)
		if err == nil {
			log.Info("telegram accepted the bot token", "bot_id", me.ID, "bot_username", me.Username)
			return nil
		}
		if ctx.Err() != nil {
			return nil
		}
		var api *tg.APIError
		if errors.As(err, &api) && api.Code == 401 {
			return errors.New("telegram rejected BOT_TOKEN (getMe returned 401); fix the token and restart")
		}
		log.Warn("getMe failed, retrying", "err", err, "retry_in", wait.String())
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil
		case <-t.C:
		}
		wait = min(wait*2, maxWait)
	}
}
