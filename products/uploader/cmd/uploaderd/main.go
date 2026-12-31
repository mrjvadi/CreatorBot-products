// Command uploaderd is one rented uploader bot.
//
// It is started by agentmanager with the PRODUCT_* variables set (product/v1),
// reads them first, and exits with a final code — not a retryable one — when
// they cannot work. Everything about how it behaves once running is in
// internal/; this file only wires it together and keeps the lifecycle promise:
// health served before startup finishes, SIGTERM honoured within the grace
// period, and no secret in any log line.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	productv1 "github.com/mrjvadi/platform-contracts/product/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/platform-sdk-go/redisx"
	"github.com/mrjvadi/platform-sdk-go/textkeys"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/promoplan"
	kitrun "github.com/mrjvadi/products/kit/run"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/botcopy"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/member"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/sponsor"
	"github.com/mrjvadi/products/uploader/internal/stars"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/switches"
	"github.com/mrjvadi/products/uploader/internal/tgfiles"
	"github.com/mrjvadi/products/uploader/internal/web"
)

var version = "dev"

// settings is what the renter configured, carried in PRODUCT_SETTINGS.
type settings struct {
	// BotToken is the renter's bot. The one secret this process holds.
	BotToken string `json:"bot_token"`
}

// EnvPostgresDSN is this product's own variable: not every product has a
// database, so it is not in product/v1.
const EnvPostgresDSN = "UPLOADER_POSTGRES_DSN"

// envEncryptionKey holds the key gateway merchant keys are sealed with.
const envEncryptionKey = "UPLOADER_ENCRYPTION_KEY"

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	// `uploaderd migrate ...` is a job, not an instance: it must not reach
	// FromEnv (migrate.go).
	if len(os.Args) > 1 && os.Args[1] == productv1.MigrateArg {
		os.Exit(runMigrate(log, os.Args[2:]))
	}
	os.Exit(run(log))
}

// run returns the process exit code. Each early return names why with the code
// agentmanager needs to decide whether to try again.
func run(log *slog.Logger) int {
	inst, err := productv1.FromEnv()
	if err != nil {
		log.Error("configuration", "err", err)
		return productv1.ExitConfigInvalid
	}
	log.Info("starting", "instance", inst.Describe(), "version", version)

	var cfg settings
	if err := inst.UnmarshalSettings(&cfg); err != nil {
		log.Error("settings", "err", err)
		return productv1.ExitConfigInvalid
	}
	if strings.TrimSpace(cfg.BotToken) == "" {
		log.Error("settings: bot_token is required")
		return productv1.ExitConfigInvalid
	}
	dsn := os.Getenv(EnvPostgresDSN)
	if dsn == "" {
		log.Error("configuration", "err", EnvPostgresDSN+" is required")
		return productv1.ExitConfigInvalid
	}
	if inst.NATSURL == "" {
		log.Error("configuration", "err", productv1.EnvNATSURL+" is required")
		return productv1.ExitConfigInvalid
	}
	if inst.RedisURL == "" {
		// Conversation state and the live status live in Redis (G-21). A
		// bot without it would work alone and break the moment there were
		// two of it, so it is required, not optional.
		log.Error("configuration", "err", productv1.EnvRedisURL+" is required")
		return productv1.ExitConfigInvalid
	}

	// This product needs to know its renter on Telegram, to make them the
	// first admin. That is the one place the owner string is interpreted, and
	// an owner of any other kind is something this build cannot serve — a
	// final answer, not a retryable one.
	ownerID, err := telegramOwner(inst.Owner)
	if err != nil {
		log.Error("owner", "err", err)
		return productv1.ExitUnsupported
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	// ── health first, before anything that can take time ──────────────────
	//
	// A port that is not listening is indistinguishable from a hung process,
	// so the endpoint is up before the database is, reporting down until
	// everything else is.
	health := &healthState{}
	srv := &http.Server{Addr: inst.HealthAddr, Handler: health, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("health server", "err", err)
		}
	}()
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()

	// ── dependencies ──────────────────────────────────────────────────────

	st, err := store.Open(ctx, dsn, inst.InstanceID)
	if err != nil {
		log.Error("store", "err", err)
		return productv1.ExitFailure // the database may come back
	}
	defer st.Close()
	if err := st.EnsureOwner(ctx, ownerID); err != nil {
		log.Error("owner", "err", err)
		return productv1.ExitFailure
	}

	// Optional infrastructure override (self-hosted Bot API server or a test
	// fake); see EnvTelegramAPIBase. Never from renter settings.
	var tgOpts []tg.Option
	apiBase, err := parseAPIBase(os.Getenv(EnvTelegramAPIBase))
	if err != nil {
		log.Error("configuration", "err", err)
		return productv1.ExitConfigInvalid
	}
	if apiBase != "" {
		tgOpts = append(tgOpts, tg.WithBase(apiBase))
		log.Info("telegram: using a non-default Bot API base", "base", apiBase)
	}
	// Lane P: Stars updates are not decoded by the SDK yet; the sniffer sees
	// them in getUpdates (internal/stars).
	sniffer := &stars.Sniffer{}
	tgOpts = append(tgOpts, tg.WithHTTPClient(&http.Client{Timeout: 70 * time.Second, Transport: sniffer}))
	client, err := tg.New(cfg.BotToken, tgOpts...)
	if err != nil {
		log.Error("telegram", "err", err)
		return productv1.ExitConfigInvalid
	}
	sw, err := switches.New(st, log)
	if err != nil {
		log.Error("switches", "err", err)
		return productv1.ExitFailure
	}
	me, err := client.GetMe(ctx)
	if err != nil {
		var apiErr *tg.APIError
		if errors.As(err, &apiErr) && apiErr.Code == 401 {
			// The token is wrong. Restarting will not make it right.
			log.Error("telegram: the bot token is not accepted")
			return productv1.ExitConfigInvalid
		}
		log.Error("telegram", "err", err)
		return productv1.ExitFailure
	}
	log.Info("telegram", "bot", me.Username, "id", me.ID)

	conn, err := natsx.Connect(inst.NATSURL, "uploader/"+inst.InstanceID, log, natsx.WithEnvAuth(), natsx.WithEnvIdentity())
	if err != nil {
		log.Error("nats", "err", err)
		if errors.Is(err, natsx.ErrAuthConfig) {
			// A broken seed or inbox prefix in the host's env file stays
			// broken across restarts; say so instead of crash-looping.
			return productv1.ExitConfigInvalid
		}
		return productv1.ExitFailure // the server may come back
	}
	defer conn.Close()

	// the owner's emoji pack, and the library of the emoji admins send
	emojis, err := kitrun.EmojiLibrary(kitrun.Emoji{Client: client, Token: cfg.BotToken, Pool: st.Pool(), Bus: conn,
		Instance: inst.InstanceID, Switches: sw, Log: log})
	if err != nil {
		log.Error("emoji library", "err", err)
		return productv1.ExitFailure
	}

	// Every key this instance writes is under its own namespace; the server
	// is shared with the whole platform, the keyspace is not (G-23).
	rdb, err := redisx.Open(ctx, inst.RedisURL, "uploader:"+inst.InstanceID)
	if err != nil {
		log.Error("redis", "err", err)
		return productv1.ExitFailure
	}
	defer rdb.Close()
	stat := status.New(rdb, version, time.Now)

	sp, err := sponsor.New(sponsor.NATSSource{Conn: conn}, inst.PlatformKey, inst.InstanceID, inst.Product, time.Now, log)
	if err != nil {
		log.Error("sponsor", "err", err)
		return productv1.ExitFailure
	}
	// The platform's seats on this bot (UP-11): the number creator set at
	// start, until the ads service's signed answer says otherwise.
	sp.SetPlatform(inst.PlatformSlots, inst.Free)
	if raw, _ := st.Setting(ctx, sponsor.SettingOffered); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			_ = sp.SetOffered(n)
		}
	}
	if inst.PlatformKey == nil {
		log.Warn("no platform key: sponsored slots will not be shown")
	}

	mem, err := member.New(conn, inst.InstanceID)
	if err != nil {
		log.Error("member", "err", err)
		return productv1.ExitFailure
	}

	fingerprint := code.Fingerprint(cfg.BotToken)
	var panelURL string
	if inst.PanelURL != "" && inst.AdminAddr != "" {
		panelURL = strings.TrimRight(inst.PanelURL, "/") + "/go/" + inst.InstanceID
	}
	// Lane P: the renter sells access with their own gateways. The merchant
	// keys are encrypted with a key from this host's env; without it they
	// cannot be saved (secretbox, fail-closed), but the rest still works.
	box, err := secretbox.FromEnv(envEncryptionKey)
	if err != nil {
		log.Error("configuration", "err", envEncryptionKey+" is set but is not a 64-character hex key")
		return productv1.ExitConfigInvalid
	}
	if !box.Available() {
		log.Warn(envEncryptionKey + " is not set: gateway merchant keys cannot be saved; a guardian pairing key is stored unsealed in its own row")
	}
	st.SetSecretBox(box) // seals the guardian pairing key when there is a key
	mb := newMemberBot(inst, conn, st, box, rdb, client, me, log)
	pp := newPromoPlans(inst, conn, st, mb, log)
	seen := promoplan.NewReporter(pp, func(ctx context.Context) bool { return switches.On(ctx, st, log, switches.AdSightings) })
	// While the owner has the ممبر switched off, only this bot's own view is asked.
	members := memberlink.Switched{Paired: mb.Hub, Own: memberlink.New(memberlink.Config{Own: client, SelfID: me.ID, Log: log}),
		On: func(ctx context.Context) bool { return sw.On(ctx, switches.MemberBot) }}
	reports := st.NewLockReports(forcejoin.Verifier{API: client, Member: members, BotID: me.ID}, members, log)
	reports.Recorder.On = func(ctx context.Context) bool { return sw.On(ctx, switches.Reports) }
	reports.Runs.Enforce = func(ctx context.Context) bool { return sw.On(ctx, switches.LockLimits) }
	starsAPI := stars.NewAPI(cfg.BotToken, apiBase, nil)
	tgw := &stars.Telegram{Client: client, API: starsAPI}
	// Lane G: the three Bot API calls neither tg.Client nor stars.API has
	// (internal/tgfiles). Without them /backup, /restore and switching the
	// storage channel on all answer "unavailable" (fail closed) rather than
	// failing open; with them the bot's commands and the panel's routes use
	// the exact same client, so they can never disagree about the bot's
	// standing in a chat.
	files := tgfiles.New(cfg.BotToken, apiBase, nil)
	// One copy of the bot's words for the bot, the panel and the payments, so
	// that a text saved in the panel is sent at once.
	keys := textkeys.New(textkeys.NATS(conn))
	words, err := botcopy.New(st, botcopy.Options{Keys: keys, Log: log, BotName: me.FirstName, OwnButtons: switches.OwnButtons(st, log),
		Emoji: func(ctx context.Context) bool { return sw.On(ctx, features.EmojiLibraryKey) }})
	if err != nil {
		log.Error("bot texts", "err", err)
		return productv1.ExitFailure
	}
	paySvc := payment.New(payment.Config{
		Texts: words,
		Store: st, Box: box, Notifier: notifier{c: client}, Stars: starsAPI,
		PublicURL: inst.PublicURL, BotUser: me.Username, Log: log,
	})
	// what an earlier version kept (card, keys, history) is taken over before
	// anything is served
	if err := paySvc.TakeOver(ctx); err != nil {
		log.Error("take over the payment settings", "err", err)
		return productv1.ExitFailure
	}
	sniffer.SetSink(paySvc)
	bot.SetPayments(paySvc)

	// One conversation state for the bot and for the panel's "add files"
	// bridge: they must see the same admin as "attaching to code X".
	convState := bot.NewRedisState(rdb)
	// One Telegram value carries the Stars methods (Lane P) and the reply
	// keyboard sender (Lane D); the bot discovers both by interface.
	menu, _ := bot.WithMenu(client, cfg.BotToken, apiBase).(bot.MenuSender)
	archiveGroup, _ := strconv.ParseInt(os.Getenv("UPLOADER_SHARED_ARCHIVE_GROUP"), 10, 64)
	sharedArchive := bot.SharedArchive{Group: archiveGroup, Owner: ownerID}
	archiveSync := newArchiveSync(sharedArchive, st, conn, client, me.ID, inst, log)
	b, err := bot.New(botClient{Telegram: tgw, menu: menu, files: files}, st, sp, mem, bot.Config{
		TokenFingerprint: fingerprint, PanelURL: panelURL, State: convState, Replay: bot.NewRedisReplay(rdb), Views: sp, Status: stat, BotUsername: me.Username,
		Reporter: conn, Instance: inst.InstanceID, SharedArchive: sharedArchive,
		TextKeys: keys, Words: words, Emoji: emojis,
		Members: members, BotID: me.ID, Ads: pp, Sightings: seen, Reports: reports,
	}, time.Now, log)
	if err != nil {
		log.Error("bot", "err", err)
		return productv1.ExitFailure
	}

	// ── web panel ─────────────────────────────────────────────────────────
	//
	// Served on the internal admin address for the hub to proxy. Without an
	// admin address there is no panel and /panel says so; without a platform
	// key the handler refuses everything, since it cannot tell the hub from
	// anyone else — a listening port that answers nothing is safer than one
	// that trusts headers.
	var adminSrv *http.Server
	if inst.AdminAddr != "" {
		wh, err := web.New(web.Options{
			Store: st, Sponsor: sp, Key: inst.PlatformKey, Instance: inst.InstanceID, TokenFingerprint: fingerprint,
			BotUsername: me.Username, Messenger: client, Status: stat, Now: time.Now, Log: log, Texts: words, Emoji: emojis,
			Ext: map[string]any{
				web.ExtLockReports:   reports,
				web.ExtSharedArchive: sharedArchive.Configured(),
				web.ExtArchiveSync:   web.ArchiveSync(archiveSync),
				web.ExtAttach:        bot.NewAttachBridge(convState),
				web.ExtPayments:      paySvc,
				web.ExtPublicURL:     inst.PublicURL,
				web.ExtReceipts:      web.ReceiptSource(files),
				// Lane B: the panel starts the /cover conversation in the bot.
				web.ExtCoverRequest: web.CoverRequester(func(ctx context.Context, admin int64, id code.ID, slug code.Slug, pos string) error {
					return bot.RequestCover(ctx, convState, admin, id, slug, pos)
				}),
				// The panel starts «send me the series cover photo» in the bot.
				web.ExtSeriesCover: web.SeriesCoverRequester(func(ctx context.Context, admin, seriesID int64) error {
					return bot.RequestSeriesCover(ctx, convState, admin, seriesID)
				}),
				// Lane G: the same client the bot's /storage uses, so the
				// panel never switches the channel on with a weaker check.
				web.ExtBotRights: files,
				// «تعویض ربات»: the owner's preflight looks at a candidate token.
				web.ExtBotProbe: web.CandidateBot(candidateBot{base: apiBase}),
				// «ربات ممبر»: the pairings the owner's browser manages, and the
				// channels the lock picker offers from them.
				web.ExtMemberBot:   mb.Hub,
				web.ExtMemberLinks: web.MemberLinks{Store: pp.Watch(mb.Links), Self: mb.Self},
				web.ExtPromo:       pp,
			},
			Deps: []web.Dependency{
				{Name: "postgres", Check: st.Ping},
				{Name: "redis", Check: rdb.Ping},
				{Name: "nats", Check: func(context.Context) error {
					if !conn.IsConnected() {
						return errors.New("not connected")
					}
					return nil
				}},
				{Name: "telegram", Check: func(ctx context.Context) error { _, err := client.GetMe(ctx); return err }},
			},
		})
		if err != nil {
			log.Error("web", "err", err)
			return productv1.ExitFailure
		}
		if inst.PlatformKey == nil {
			log.Warn("no platform key: the web panel will refuse every request")
		}
		adminSrv = &http.Server{Addr: inst.AdminAddr, Handler: wh, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second}
		go func() {
			if err := adminSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Error("admin server", "err", err)
				stop()
			}
		}()
		defer func() {
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = adminSrv.Shutdown(shutdown)
		}()
	}

	// The gateway's return URL lives on the PUBLIC listener when the platform
	// gave this instance one; otherwise the payer presses "I paid" in the bot.
	if inst.PublicAddr != "" {
		pubSrv := &http.Server{Addr: inst.PublicAddr, Handler: paySvc.PublicHandler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second}
		go func() {
			if err := pubSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Error("public server", "err", err)
				stop()
			}
		}()
		defer func() {
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = pubSrv.Shutdown(shutdown)
		}()
	}

	// ── run ───────────────────────────────────────────────────────────────

	health.ready(st, sp)
	log.Info("serving", "health", inst.HealthAddr, "admin", inst.AdminAddr)

	var wg sync.WaitGroup
	wg.Add(12)
	go func() {
		defer wg.Done()
		if sharedArchive.Configured() {
			archiveSync.Run(ctx)
		}
	}()
	go func() { defer wg.Done(); stat.Run(ctx) }()
	go func() { defer wg.Done(); sp.Run(ctx, 5*time.Minute) }()
	go func() { defer wg.Done(); b.RunAutoDelete(ctx, 10*time.Second) }()
	go func() { defer wg.Done(); b.RunBroadcasts(ctx, 5*time.Second) }()
	go func() { defer wg.Done(); b.RunIntake(ctx) }()
	go func() { defer wg.Done(); b.Run(ctx) }()
	go func() { defer wg.Done(); paySvc.Run(ctx, 10*time.Minute) }()
	go func() { defer wg.Done(); mb.Hub.Run(ctx) }()
	go func() { defer wg.Done(); pp.Run(ctx) }()
	go func() { defer wg.Done(); seen.Run(ctx) }()
	go func() { defer wg.Done(); reports.Run(ctx) }()

	<-ctx.Done()
	log.Info("stopping")
	health.stopping()

	// Finish what is in hand, within the grace the contract gives.
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Duration(productv1.StopGraceSeconds-2) * time.Second):
		log.Warn("stopping before every loop finished")
	}
	return productv1.ExitOK
}

// notifier sends the payment service's messages as the bot. It is also the
// service's Messenger: it returns what it sent and edits it afterwards.
type notifier struct {
	c *tg.Client
}

func (n notifier) Notify(ctx context.Context, chat int64, text string, kb *tg.InlineKeyboardMarkup) error {
	_, err := n.c.SendMessage(ctx, chat, text, kb)
	return err
}

func (n notifier) SendText(ctx context.Context, chat int64, text string, kb *tg.InlineKeyboardMarkup) (int64, error) {
	m, err := n.c.SendMessage(ctx, chat, text, kb)
	return m.MessageID, err
}

func (n notifier) SendMedia(ctx context.Context, chat int64, kind, fileID, caption string, kb *tg.InlineKeyboardMarkup) (int64, error) {
	m, err := n.c.SendFileOpts(ctx, chat, kind, fileID, caption, tg.SendOpts{ParseMode: "HTML", ReplyMarkup: kb})
	return m.MessageID, err
}

func (n notifier) EditText(ctx context.Context, chat, message int64, text string, kb *tg.InlineKeyboardMarkup) error {
	return n.c.EditMessageText(ctx, chat, message, text, kb)
}

func (n notifier) EditCaption(ctx context.Context, chat, message int64, caption string, kb *tg.InlineKeyboardMarkup) error {
	return n.c.EditMessageCaption(ctx, chat, message, caption, kb)
}

// telegramOwner reads the renter's Telegram id from the platform's owner
// string. "user:<id>" is the only kind this product can serve.
func telegramOwner(o productv1.Owner) (int64, error) {
	kind, id, ok := strings.Cut(string(o), ":")
	if !ok || kind != "user" {
		return 0, fmt.Errorf("owner %q is not a telegram user; this product can only be rented by one", o)
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n == 0 {
		return 0, fmt.Errorf("owner %q does not carry a telegram id", o)
	}
	return n, nil
}

// ── health ─────────────────────────────────────────────────────────────────

// healthState answers /healthz. Down until ready; degraded when the sponsor
// client cannot keep its slots current; ok otherwise.
type healthState struct {
	isReady  atomic.Bool
	stopped  atomic.Bool
	users    kitrun.UserCount
	mu       sync.Mutex
	st       *store.Store
	sponsors *sponsor.Client
}

func (h *healthState) ready(st *store.Store, sp *sponsor.Client) {
	h.mu.Lock()
	h.st, h.sponsors = st, sp
	h.mu.Unlock()
	h.users.Set(st.CountUsers)
	h.isReady.Store(true)
}

func (h *healthState) stopping() { h.stopped.Store(true) }

func (h *healthState) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != productv1.HealthPath {
		http.NotFound(w, r)
		return
	}
	type reply struct {
		Status  string `json:"status"`
		Sponsor string `json:"sponsor,omitempty"`
		Users   *int   `json:"users,omitempty"`
	}
	out := reply{Status: "down"}
	status := http.StatusServiceUnavailable

	switch {
	case h.stopped.Load():
		out.Status = "stopping"
	case !h.isReady.Load():
		out.Status = "starting"
	default:
		h.mu.Lock()
		st, sp := h.st, h.sponsors
		h.mu.Unlock()
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := st.Ping(ctx); err != nil {
			out.Status = "down"
			out.Sponsor = "database: " + err.Error()
			break
		}
		out.Status = "ok"
		status = http.StatusOK
		out.Users = h.users.Value(r.Context())
		if sh := sp.Health(); !sh.OK {
			// Degraded, not down: users are served; the platform is not
			// earning from this instance, and an operator should see that.
			out.Status = "degraded"
			out.Sponsor = sh.Message
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(out)
}

// botClient is the Stars-capable client plus the reply-keyboard sender and
// the Lane G document/rights calls (tgfiles.Client). files is forwarded
// through explicit methods, not embedded: embedding it alongside
// *stars.Telegram risks a silent method-name clash between the two, where
// embedding fails loudly only if the names collide AND are both promoted to
// the same depth — a mistake easy to miss and expensive to debug later.
type botClient struct {
	*stars.Telegram
	menu  bot.MenuSender
	files *tgfiles.Client
}

func (c botClient) SendMenu(ctx context.Context, chatID int64, text string, rows [][]string) (tg.Message, error) {
	return c.menu.SendMenu(ctx, chatID, text, rows)
}

// SendDocument, Download and BotRights make botClient satisfy the bot
// package's DocIO and RightsChecker (cmd_storage.go), so /backup, /restore
// and /storage all work.
func (c botClient) SendDocument(ctx context.Context, chat int64, name string, data []byte, caption string) (tg.Message, error) {
	return c.files.SendDocument(ctx, chat, name, data, caption)
}

func (c botClient) Download(ctx context.Context, fileID string, max int64) ([]byte, error) {
	return c.files.Download(ctx, fileID, max)
}

func (c botClient) BotRights(ctx context.Context, chat int64) (tgfiles.Rights, error) {
	return c.files.BotRights(ctx, chat)
}
