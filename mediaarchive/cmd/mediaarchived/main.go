// mediaarchived is the platform's shared media archive: it reads a source
// channel through a tgagent account, forwards each file once into the central
// group and serves the catalog products build their codes from.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	archivev1 "github.com/mrjvadi/platform-contracts/archive/v1"
	productv1 "github.com/mrjvadi/platform-contracts/product/v1"
	servicev1 "github.com/mrjvadi/platform-contracts/service/v1"
	tgagentv1 "github.com/mrjvadi/platform-contracts/tgagent/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/products/kit/migrate"

	"github.com/mrjvadi/mediaarchive/internal/api"
	"github.com/mrjvadi/mediaarchive/internal/pipeline"
	"github.com/mrjvadi/mediaarchive/internal/store"
	"github.com/mrjvadi/mediaarchive/internal/tg"
	"github.com/mrjvadi/mediaarchive/migrations"
)

var version = "dev"

func main() { os.Exit(mainCode()) }

func mainCode() int {
	cfg, err := loadConfig()
	level := slog.LevelInfo
	if err == nil {
		level = cfg.LogLevel
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	if err != nil {
		log.Error("mediaarchived stopped", "err", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, cfg, log); err != nil {
		log.Error("mediaarchived stopped", "err", err)
		return 1
	}
	return 0
}

func migrateUp(ctx context.Context, dsn string, log *slog.Logger) error {
	r := &migrate.Runner{DSN: dsn, LockKey: productv1.MigrateLockKey("mediaarchive"), LockTimeout: time.Minute,
		FS: migrations.FS, Log: log, Product: "mediaarchive", ProbeTable: "sources"}
	if _, err := r.Up(ctx); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}

func run(parent context.Context, cfg config, log *slog.Logger) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	if err := migrateUp(ctx, cfg.DSN, log); err != nil {
		return err
	}
	st, err := store.Open(ctx, cfg.DSN)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.BackfillGroups(ctx); err != nil {
		return fmt.Errorf("group rows from before groups existed: %w", err)
	}
	if err := seed(ctx, st, cfg, log); err != nil {
		return err
	}
	conn, err := natsx.Connect(cfg.NATSURL, "mediaarchived/"+version, log, natsx.WithEnvAuth())
	if err != nil {
		return err
	}
	defer conn.Close()

	caller := tg.NATSCaller{Conn: conn, Caller: tgagentv1.Caller{ServiceID: cfg.CallerID, ServiceKey: cfg.CallerKey}}
	tgFor := func(account string) pipeline.Telegram { return tg.Account{C: caller, Name: account} }
	worker := pipeline.NewWorker(st, tgFor, cfg.Pipeline, time.Now, log)
	if err := api.New(st, cfg.Key, time.Now, log).Register(conn); err != nil { //nolint:contextcheck // a handler gets its context from the bus
		return err
	}
	id := servicev1.Identity{Name: "mediaarchive", Version: version, Instance: cfg.Instance}
	if err := id.Validate(); err != nil {
		return err
	}
	srv := &http.Server{Addr: cfg.HealthAddr, Handler: newHealth(id, conn, st), ReadHeaderTimeout: 5 * time.Second}
	var bg sync.WaitGroup
	bg.Add(2)
	go func() {
		defer bg.Done()
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("health server", "err", err)
		}
	}()
	go func() {
		defer bg.Done()
		pipeline.NewRunner(worker, st, log).Run(ctx)
	}()
	log.Info("mediaarchived serving", "version", version, "subjects", len(archivev1.AllSubjects()), "group", cfg.GroupChat)
	<-ctx.Done()
	shutdown, stopShutdown := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer stopShutdown()
	_ = srv.Shutdown(shutdown)
	bg.Wait()
	return nil
}

// seed creates the first source from the environment when there is none.
func seed(ctx context.Context, st *store.Store, cfg config, log *slog.Logger) error {
	if cfg.SeedHandle == "" {
		return nil
	}
	have, err := st.Sources(ctx)
	if err != nil || len(have) > 0 {
		return err
	}
	if _, err := st.SaveSource(ctx, 0, cfg.SeedHandle, cfg.SeedAccount, 6); err != nil {
		return err
	}
	log.Info("first source created from the environment", "handle", cfg.SeedHandle)
	return nil
}
