// Command platformbotsd keeps the switches and users of the platform's own
// bots and serves their operator pages.
//
//	platformbotsd            serve
//	platformbotsd migrate    apply the schema (PRODUCT_MIGRATE_DSN)
package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"
	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/products/kit/bottoken"
	"github.com/mrjvadi/products/kit/run"
	"github.com/mrjvadi/products/kit/secretbox"

	"github.com/mrjvadi/platformbots/internal/lang"
	"github.com/mrjvadi/platformbots/internal/service"
	"github.com/mrjvadi/platformbots/internal/store"
	"github.com/mrjvadi/platformbots/internal/tokens"
	"github.com/mrjvadi/platformbots/internal/web"
	"github.com/mrjvadi/platformbots/migrations"
)

var version = "dev"

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		os.Exit(run.Migrate(log, run.MigrateSpec{Product: "platformbots", Binary: "platformbotsd", FS: migrations.FS, ProbeTable: "settings"}, os.Args[2:]))
	}
	if err := serve(log); err != nil {
		log.Error("platformbotsd stopped", "err", err)
		os.Exit(1)
	}
}

type config struct {
	dsn, natsURL, secret, adminAddr, healthAddr string
	key                                         []byte
	admins                                      []int64
	box                                         *secretbox.Box
	telegramAPI                                 string
}

func loadConfig(get func(string) string) (config, error) {
	c := config{
		dsn: get("DATABASE_URL"), natsURL: get("NATS_URL"), secret: get("SERVICE_HMAC_SECRET"),
		adminAddr: get("ADMIN_ADDR"), healthAddr: get("HEALTH_ADDR"),
	}
	c.telegramAPI = get("TELEGRAM_API_URL")
	if c.adminAddr == "" {
		c.adminAddr = ":8099"
	}
	if c.healthAddr == "" {
		c.healthAddr = ":8098"
	}
	for name, v := range map[string]string{"DATABASE_URL": c.dsn, "NATS_URL": c.natsURL, "SERVICE_HMAC_SECRET": c.secret} {
		if strings.TrimSpace(v) == "" {
			return c, fmt.Errorf("config: %s is required", name)
		}
	}
	key, err := hex.DecodeString(strings.TrimSpace(get("PLATFORM_PUBLIC_KEY")))
	if err != nil || len(key) != 32 {
		return c, errors.New("config: PLATFORM_PUBLIC_KEY must be the platform's hex Ed25519 public key, as PRODUCT_PLATFORM_KEY")
	}
	c.key = key
	if c.admins, err = parseAdmins(get("PLATFORM_ADMINS")); err != nil {
		return c, err
	}
	c.box, err = tokenBox(get(bottoken.KeyEnv))
	return c, err
}

// tokenBox seals saved bot tokens. Without the key nothing can be saved and
// everything else works.
func tokenBox(key string) (*secretbox.Box, error) {
	if key = strings.TrimSpace(key); key == "" {
		return nil, nil
	}
	box, err := secretbox.New(key)
	if err != nil {
		return nil, fmt.Errorf("config: %s must be 64 hex characters", bottoken.KeyEnv)
	}
	return box, nil
}

func parseAdmins(list string) ([]int64, error) {
	var out []int64
	for _, part := range strings.Split(list, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id <= 0 {
			return nil, errors.New("config: PLATFORM_ADMINS must be Telegram ids separated by commas")
		}
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil, errors.New("config: PLATFORM_ADMINS is required")
	}
	return out, nil
}

func serve(log *slog.Logger) error {
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	stores, closeStores, err := openStores(ctx, cfg.dsn)
	if err != nil {
		return err
	}
	defer closeStores()
	words, err := lang.New(log)
	if err != nil {
		return err
	}
	conn, err := natsx.Connect(cfg.natsURL, "platformbots/"+version, log, natsx.WithEnvAuth())
	if err != nil {
		return err
	}
	defer conn.Close()
	pool := service.NATSPool{Conn: conn}
	botTokens, closeTokens, err := openTokens(ctx, cfg, pool, log)
	if err != nil {
		return err
	}
	defer closeTokens()
	svc, err := service.New(service.Config{Secret: cfg.secret, PlatformKey: cfg.key, Admins: cfg.admins, Words: words, Log: log,
		Pool: pool, Tokens: botTokens}, stores)
	if err != nil {
		return err
	}
	wait := svc.Start(ctx)
	defer func() { stop(); wait() }() // before the stores close
	if err := svc.Serve(conn); err != nil {
		return err
	}
	if err := botTokens.Serve(conn, service.Queue); err != nil {
		return err
	}
	return listen(ctx, log, cfg, svc.Handler(web.Files()), stores[pbotv1.Wallet], conn)
}

// listen serves the operator pages and the health check until ctx ends.
func listen(ctx context.Context, log *slog.Logger, cfg config, pages http.Handler, db *store.Store, conn *natsx.Conn) error {
	admin := &http.Server{Addr: cfg.adminAddr, Handler: pages, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute}
	failed := make(chan error, 2)
	go func() {
		if err := admin.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			failed <- err
		}
	}()
	go func() {
		if err := botkit.ServeHealth(ctx, cfg.healthAddr, db.Ping, func(context.Context) error {
			if !conn.IsConnected() {
				return errors.New("nats disconnected")
			}
			return nil
		}); err != nil {
			failed <- err
		}
	}()
	log.Info("platformbotsd serving", "version", version)
	var err error
	select {
	case <-ctx.Done():
	case err = <-failed:
	}
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_ = admin.Shutdown(sctx)
	return err
}

// openTokens builds the service of the platform bots' own tokens.
func openTokens(ctx context.Context, cfg config, pool service.NATSPool, log *slog.Logger) (*tokens.Service, func(), error) {
	st, err := store.OpenTokens(ctx, cfg.dsn)
	if err != nil {
		return nil, nil, err
	}
	return tokens.New(tokens.Config{Store: st, Box: cfg.box, Telegram: tokens.API{Base: cfg.telegramAPI}, Pool: pool.Bots, Log: log}), st.Close, nil
}

// openStores opens one tenant per platform bot.
func openStores(ctx context.Context, dsn string) (map[string]*store.Store, func(), error) {
	stores := map[string]*store.Store{}
	closeAll := func() {
		for _, st := range stores {
			st.Close()
		}
	}
	for _, bot := range pbotv1.Bots() {
		st, err := store.Open(ctx, dsn, bot)
		if err != nil {
			closeAll()
			return nil, nil, err
		}
		stores[bot] = st
	}
	return stores, closeAll, nil
}
