package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/platform-sdk-go/redisx"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/emojilib"
	"github.com/mrjvadi/products/kit/features"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/run"
	"github.com/mrjvadi/products/kit/schedule"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/promo/internal/attribution"
	"github.com/mrjvadi/products/promo/internal/bot"
	"github.com/mrjvadi/products/promo/internal/botcopy"
	"github.com/mrjvadi/products/promo/internal/fleet"
	"github.com/mrjvadi/products/promo/internal/linkapi"
	"github.com/mrjvadi/products/promo/internal/members"
	"github.com/mrjvadi/products/promo/internal/reports"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/texts"
	"github.com/mrjvadi/products/promo/internal/web"
)

// Environment variables of this product (the app role, not the owner).
const (
	EnvPostgresDSN   = "PROMO_POSTGRES_DSN"
	EnvEncryptionKey = "PROMO_ENCRYPTION_KEY"
)

// parts is what serve opened, handed to the wiring that needs all of it.
type parts struct {
	st     *store.Store
	token  string // for the file downloads of the emoji library
	box    *secretbox.Box
	client *tg.Client
	me     tg.User
	rdb    *redisx.Client // nil without Redis: status then has no heartbeat
	bus    *natsx.Conn    // nil without NATS: the bot serves nothing
}

func (c parts) busUp() bool { return c.bus != nil && c.bus.IsConnected() }

// serve builds the promo bot on the process the kit prepared.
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
	box, err := run.OpenBox(p.Log, EnvEncryptionKey)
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
	c := parts{st: st, token: token, box: box, client: client, me: me}
	if p.Inst.RedisURL != "" {
		if c.rdb, err = run.OpenRedis(p.Ctx, p.Inst, "promo:"+p.Inst.InstanceID); err != nil {
			return err
		}
		p.Cleanup(func() { _ = c.rdb.Close() })
	}
	var closeBus func()
	c.bus, closeBus = run.OptionalNATS(p.Inst, "promo", p.Log)
	p.Cleanup(closeBus)
	if c.bus == nil {
		p.Log.Warn("no bus: the bot runs but serves no other bot")
	}
	return start(p, c)
}

// start creates the services, the bot and the panel, then runs the loops.
func start(p *run.Process, c parts) error {
	stat := status.New(c.rdb, version, time.Now)
	self := link.Self{Address: link.AddressOf(p.Inst.InstanceID), Product: "promo", Username: func() string { return c.me.Username }}
	links := link.NewPGStore(c.st.Pool(), c.box)
	fl := fleet.New(links, c.st)

	var caller members.Caller
	if c.bus != nil {
		caller = link.NewClient(c.bus.Raw(), self, links, p.Log)
	}
	peers := members.New(caller, links, time.Now, p.Log)
	switches, err := features.New(texts.Features(), c.st, p.Log)
	if err != nil {
		return err
	}
	emojis, err := emojiLibrary(p, c, switches)
	if err != nil {
		return err
	}
	users := kitlang.PGUsers{Pool: c.st.Pool()}
	refresh := func() {} // republishes the menus, once the bot is there
	speech, words, err := voice(p, c, switches, users, func() { refresh() })
	if err != nil {
		return err
	}
	tell := words.Notifier(c.client, p.Log)
	rep := wireSwitches(c.st, peers, fl, switches, p.Log)
	attr := attribution.New(c.st, peers, fl, tell, time.Now, p.Log)
	attr.On = switches.On
	wake := make(chan struct{}, 1)

	lost := &outages{rep: rep, st: c.st, tell: tell, switches: switches, log: p.Log}
	bn := startBanners(p, c, tell, switches, lost)
	b, err := bot.New(c.client, c.st, peers, fl, bot.Config{Username: c.me.Username, PanelURL: run.PanelURL(p.Inst),
		BusUp: c.busUp, Status: stat, Drafts: draftStore(c.rdb, p.Log), Banners: bn.bot, Words: words,
		Lang: speech, Users: users, Features: switches, Emoji: emojis,
		Reports: reports.Reader{Reports: rep, Settings: c.st, Zone: schedule.Tehran(), Lang: speech}}, time.Now, p.Log)
	if err != nil {
		return err
	}
	refresh = func() { b.SyncCommands(p.Ctx) }
	if c.bus != nil {
		srv := link.NewServer(c.bus.Raw(), self, links, p.Log)
		linkapi.Register(srv, c.st, switches, time.Now)
		linkapi.RegisterSeen(srv, c.st, rep, switches, time.Now)
		p.Start("link server", srv.Start)
	}
	if p.Inst.AdminAddr != "" {
		if err := serveAdmin(p, c, stat, peers, fl, links, self, wake, bn, words, speech, switches, rep, emojis); err != nil {
			return err
		}
	}
	p.Ready(c.st.Ping)
	p.Loops.Go(func() { stat.Run(p.Ctx) })
	p.Loops.Go(func() { attr.Run(p.Ctx, wake) })
	p.Loops.Go(func() { run.Every(p.Ctx, time.Minute, keepReports(rep, peers, lost, switches, p.Log)) })
	runBot(p, b)
	return nil
}

func runBot(p *run.Process, b *bot.Bot) {
	p.Loops.Go(func() { b.Run(p.Ctx) })
	p.Loops.Go(func() { b.WatchCommands(p.Ctx) })
}

// emojiLibrary also dresses the client in the emoji pack.
func emojiLibrary(p *run.Process, c parts, switches *features.Service) (*emojilib.Library, error) {
	return run.EmojiLibrary(run.Emoji{Client: c.client, Token: c.token, Pool: c.st.Pool(), Bus: c.bus,
		Instance: p.Inst.InstanceID, Switches: switches, Log: p.Log})
}

// voice is the bot's languages and its wording. A language changed from the
// panel calls refresh.
func voice(p *run.Process, c parts, switches *features.Service, users kitlang.Users, refresh func()) (*kitlang.Bot, *botcopy.Copy, error) {
	speech, err := botcopy.NewLang(p.Ctx, c.st, kitlang.BotOptions{Log: p.Log, Env: os.Getenv("BOT_LANG"),
		Changed: func(context.Context) { go refresh() }})
	if err != nil {
		return nil, nil, err
	}
	words, err := botcopy.New(c.st.Pool(), botcopy.Options{Log: p.Log, BotName: c.me.FirstName, Lang: speech, LangOf: speech.LangOf(users, switches.On),
		Emoji:      func(ctx context.Context) bool { return switches.On(ctx, features.EmojiLibraryKey) },
		OwnButtons: func(ctx context.Context) bool { return switches.On(ctx, features.OwnButtonsKey) }})
	return speech, words, err
}

func serveAdmin(p *run.Process, c parts, stat *status.Collector, peers *members.Members, fl *fleet.Fleet, links link.Store, self link.Self, wake chan<- struct{}, bn bannerParts, words *botcopy.Copy, speech *kitlang.Bot, switches *features.Service, rep *reports.Reports, emojis *emojilib.Library) error {
	h, err := web.New(web.Options{Store: c.st, Words: words, Lang: speech, Members: peers, Fleet: fl, Links: links, Self: self, Key: p.Inst.PlatformKey,
		Instance: p.Inst.InstanceID, BotUsername: c.me.Username, BusUp: c.busUp, Status: stat, Recheck: bn.reg, Days: bn.timeline, Premium: bn.premium, Refused: bn.refused, Composer: c.client, Helper: bn.helper, Now: time.Now, Log: p.Log, Features: switches, Reports: rep, Emoji: emojis,
		OnChange: func() {
			select {
			case wake <- struct{}{}:
			default:
			}
		},
		Deps: []web.Dependency{
			{Name: "postgres", Check: c.st.Ping},
			{Name: "telegram", Check: func(ctx context.Context) error { _, err := c.client.GetMe(ctx); return err }},
			{Name: "bus", Check: func(context.Context) error {
				if !c.busUp() {
					return errors.New("not connected")
				}
				return nil
			}},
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

// draftStore is where the wizard's unfinished ads live: Redis, so they survive
// a restart. Without Redis the bot still works and keeps them in memory.
func draftStore(rdb *redisx.Client, log *slog.Logger) botkit.Store {
	if rdb == nil {
		log.Warn("no redis: unfinished ads of the wizard are lost when the bot restarts")
		return nil
	}
	return botkit.NewRedisStore(rdb)
}
