package main

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"time"

	productv1 "github.com/mrjvadi/platform-contracts/product/v1"
	"github.com/mrjvadi/platform-sdk-go/redisx"
	"github.com/mrjvadi/platform-sdk-go/textkeys"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/guardian/internal/bot"
	"github.com/mrjvadi/products/guardian/internal/botcopy"
	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/guardian/internal/web"
	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/kit/emojilib"
	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/forcejoin"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/run"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/kit/status"
)

// EnvPostgresDSN is this product's own variable (the app role, not the owner).
const EnvPostgresDSN = "GUARDIAN_POSTGRES_DSN"

// EnvEncryptionKey holds the key the pairing keys are sealed with.
const EnvEncryptionKey = "GUARDIAN_ENCRYPTION_KEY"

// serve builds the guardian on the process the kit prepared.
func serve(p *run.Process, cfg run.BotSettings) error {
	token, err := cfg.Token()
	if err != nil {
		return err
	}
	dsn, err := run.RequireEnv(EnvPostgresDSN)
	if err != nil {
		return err
	}
	ownerID, err := run.OwnerID(p.Inst)
	if err != nil {
		return err
	}
	box, err := openBox(p.Log)
	if err != nil {
		return err
	}
	st, err := store.Open(p.Ctx, dsn, p.Inst.InstanceID)
	if err != nil {
		return err
	}
	p.Cleanup(st.Close)
	if err := st.EnsureOwner(p.Ctx, ownerID); err != nil {
		return err
	}
	client, me, err := run.DialTelegram(p.Ctx, p.Log, token)
	if err != nil {
		return err
	}
	rdb, err := run.OpenRedis(p.Ctx, p.Inst, "guardian:"+p.Inst.InstanceID)
	if err != nil {
		return err
	}
	p.Cleanup(func() { _ = rdb.Close() })
	return start(p, parts{st: st, token: token, box: box, client: client, me: me, rdb: rdb})
}

// parts is what serve opened, handed to the wiring that needs all of it.
type parts struct {
	st     *store.Store
	token  string // for the file downloads of the emoji library
	box    *secretbox.Box
	client *tg.Client
	me     tg.User
	rdb    *redisx.Client
}

// start creates the bot and the panel, then runs the loops.
func start(p *run.Process, c parts) error {
	stat := status.New(c.rdb, version, time.Now)
	keys, closeBus := run.OptionalNATS(p.Inst, "guardian", p.Log)
	p.Cleanup(closeBus)
	var service bottext.Keys // nil without the bus: {{service.key}} goes out as written
	if keys != nil {
		service = textkeys.New(textkeys.NATS(keys))
	}
	// A change of language in the panel republishes the command menus at once.
	var refresh func(context.Context)
	speech, err := botcopy.NewLang(p.Ctx, c.st, kitlang.BotOptions{Env: os.Getenv("BOT_LANG"), Log: p.Log,
		Changed: func(context.Context) {
			if refresh != nil {
				go refresh(p.Ctx)
			}
		}})
	if err != nil {
		return err
	}
	mb := wireMemberBot(p, c, keys)
	switches, err := features.New(texts.Features(), c.st, p.Log)
	if err != nil {
		return err
	}
	words, err := botcopy.New(c.st.Pool(), c.st, botcopy.Options{Keys: service, Log: p.Log, BotName: c.me.FirstName, Lang: speech,
		Emoji:      func(ctx context.Context) bool { return switches.On(ctx, features.EmojiLibraryKey) },
		OwnButtons: func(ctx context.Context) bool { return switches.On(ctx, features.OwnButtonsKey) }})
	if err != nil {
		return err
	}
	emojis, err := run.EmojiLibrary(run.Emoji{Client: c.client, Token: c.token, Pool: c.st.Pool(), Bus: keys,
		Instance: p.Inst.InstanceID, Switches: switches, Log: p.Log})
	if err != nil {
		return err
	}
	on := func(key string) func(context.Context) bool {
		return func(ctx context.Context) bool { return switches.On(ctx, key) }
	}
	pw := wirePromo(p, c, mb, keys, on(texts.FeatureAds), on(texts.FeatureAdSightings))
	members := bot.Switched{Paired: mb.Hub, On: on(texts.FeatureMemberBot),
		Own: memberlink.New(memberlink.Config{Own: c.client, SelfID: c.me.ID, Log: p.Log})}
	reports := forcejoin.NewReports(c.st.Pool(), c.st.LockRepo(),
		forcejoin.Verifier{API: c.client, Member: members, BotID: c.me.ID}, members, p.Log)
	reports.Recorder.On = on(texts.FeatureReports)
	reports.Runs.Enforce = on(texts.FeatureLockLimits)
	b, err := bot.New(c.client, c.st, bot.Config{Username: c.me.Username, PanelURL: panelURL(p.Inst), Box: c.box,
		Limiter: bot.RedisLimiter{R: c.rdb}, Status: stat, Words: words, Lang: speech, Users: kitlang.PGUsers{Pool: c.st.Pool()}, Members: members, BotID: c.me.ID, Ads: pw.Ads, Sightings: pw.Sightings, Features: switches, Reports: reports, Emoji: emojis}, time.Now, p.Log)
	if err != nil {
		return err
	}
	refresh = b.SyncCommands
	if p.Inst.AdminAddr != "" {
		if err := serveAdmin(p, c, stat, mb, members, pw, words, speech, switches, reports, emojis); err != nil {
			return err
		}
	}
	p.Ready(c.st.Ping)
	p.Health.Users(c.st.CountUsers)
	p.Loops.Go(func() { stat.Run(p.Ctx) })
	p.Loops.Go(func() { mb.Hub.Run(p.Ctx) })
	p.Loops.Go(func() { pw.Run(p.Ctx) })
	p.Loops.Go(func() { b.Run(p.Ctx) })
	p.Loops.Go(func() { reports.Run(p.Ctx) })
	return nil
}

func serveAdmin(p *run.Process, c parts, stat *status.Collector, mb *memberlink.Wiring, members bot.Switched, pw promoWiring, words *botcopy.Copy, speech *kitlang.Bot, switches *features.Service, reports *forcejoin.Reports, emojis *emojilib.Library) error {
	h, err := web.New(web.Options{Store: c.st, Words: words, Lang: speech, Key: p.Inst.PlatformKey, Instance: p.Inst.InstanceID, BotUsername: c.me.Username,
		BotID: c.me.ID, Box: c.box, Messenger: c.client, MemberBot: members, Links: pw.Links, Self: mb.Self, Ads: pw.Ads, Features: switches, Reports: reports, Emoji: emojis, Status: stat, Now: time.Now, Log: p.Log,
		Deps: []web.Dependency{
			{Name: "postgres", Check: c.st.Ping},
			{Name: "redis", Check: c.rdb.Ping},
			{Name: "telegram", Check: func(ctx context.Context) error { _, err := c.client.GetMe(ctx); return err }},
		}})
	if err != nil {
		return err
	}
	if p.Inst.PlatformKey == nil {
		p.Log.Warn("no platform key: the web panel will refuse every request")
	}
	p.Admin(h)
	return nil
}

// openBox reads the sealing key. A malformed key is final; a missing one only
// means pairing keys cannot be stored.
func openBox(log *slog.Logger) (*secretbox.Box, error) {
	box, err := secretbox.FromEnv(EnvEncryptionKey)
	if err != nil {
		return nil, run.Failf(productv1.ExitConfigInvalid, "configuration: %s is set but is not a 64-character hex key", EnvEncryptionKey)
	}
	if !box.Available() {
		log.Warn(EnvEncryptionKey + " is not set: uploaders cannot be connected (pairing keys cannot be stored)")
	}
	return box, nil
}

func panelURL(inst productv1.Instance) string {
	if inst.PanelURL == "" || inst.AdminAddr == "" {
		return ""
	}
	return strings.TrimRight(inst.PanelURL, "/") + "/go/" + inst.InstanceID
}
