package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/platform-sdk-go/redisx"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/emojilib"
	"github.com/mrjvadi/products/kit/features"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/run"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/member/internal/bot"
	"github.com/mrjvadi/products/member/internal/botcopy"
	"github.com/mrjvadi/products/member/internal/check"
	"github.com/mrjvadi/products/member/internal/events"
	"github.com/mrjvadi/products/member/internal/invite"
	"github.com/mrjvadi/products/member/internal/linkapi"
	"github.com/mrjvadi/products/member/internal/registry"
	"github.com/mrjvadi/products/member/internal/rules"
	"github.com/mrjvadi/products/member/internal/settings"
	"github.com/mrjvadi/products/member/internal/stays"
	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/web"
)

// Environment variables of this product (the app role, not the owner).
const (
	EnvPostgresDSN   = "MEMBER_POSTGRES_DSN"
	EnvEncryptionKey = "MEMBER_ENCRYPTION_KEY"
)

// parts is what serve opened, handed to the wiring that needs all of it.
type parts struct {
	st     *store.Store
	token  string // for the file downloads of the emoji library
	box    *secretbox.Box
	client *tg.Client
	me     tg.User
	rdb    *redisx.Client // nil without Redis: status then has no heartbeat
	bus    *natsx.Conn    // nil without NATS: the bot answers nothing
}

func (c parts) busUp() bool { return c.bus != nil && c.bus.IsConnected() }

// serve builds the member bot on the process the kit prepared.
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
		if c.rdb, err = run.OpenRedis(p.Ctx, p.Inst, "member:"+p.Inst.InstanceID); err != nil {
			return err
		}
		p.Cleanup(func() { _ = c.rdb.Close() })
	}
	var closeBus func()
	c.bus, closeBus = run.OptionalNATS(p.Inst, "member", p.Log)
	p.Cleanup(closeBus)
	if c.bus == nil {
		p.Log.Warn("no bus: the bot runs but answers no other bot")
	}
	return start(p, c)
}

// start creates the services, the bot and the panel, then runs the loops.
func start(p *run.Process, c parts) error {
	stat := status.New(c.rdb, version, time.Now)
	self := link.Self{Address: link.AddressOf(p.Inst.InstanceID), Product: "member", Username: func() string { return c.me.Username }}
	links := link.NewPGStore(c.st.Pool(), c.box)

	svc := check.New(c.client, c.st, c.st, time.Now, p.Log)
	switches, emojis, err := switchboard(p, c)
	if err != nil {
		return err
	}
	svc.Accepting = func(ctx context.Context) bool { return switches.On(ctx, settings.FeatureAcceptRequests) }
	ev := events.New(c.st, svc, time.Now, p.Log)
	people := stays.New(c.st.Pool(), time.Now, p.Log)
	people.On = func(ctx context.Context) bool { return switches.On(ctx, settings.FeatureLinkPeople) }
	ev.Stays = people
	users := kitlang.PGUsers{Pool: c.st.Pool()}
	refresh := func() {} // republishes the menus, once the bot is there
	speech, words, err := voice(p, c, switches, users, func() { refresh() })
	if err != nil {
		return err
	}
	reg := registry.New(c.client, c.st, words.Notifier(c.client, p.Log), c.me.ID, time.Now, p.Log)
	b, err := bot.New(c.client, c.st, reg, ev, svc, bot.Config{Username: c.me.Username, PanelURL: run.PanelURL(p.Inst),
		BusUp: c.busUp, Paired: pairedNames(links), Status: stat, Words: words, Features: switches, Lang: speech, Users: users, Emoji: emojis}, time.Now, p.Log)
	if err != nil {
		return err
	}
	refresh = func() { b.SyncCommands(p.Ctx) }
	wireStays(reg, people)
	if c.bus != nil {
		srv := link.NewServer(c.bus.Raw(), self, links, p.Log)
		inv := invite.New(c.client, c.st, switches)
		linkapi.Register(srv, svc, inv, switches)
		linkapi.RegisterStays(srv, inv, people, switches)
		p.Start("link server", srv.Start)
	}
	if p.Inst.AdminAddr != "" {
		if err := serveAdmin(p, c, stat, reg, links, self, words, switches, speech, emojis); err != nil {
			return err
		}
	}
	p.Ready(c.st.Ping)
	p.Loops.Go(func() { stat.Run(p.Ctx) })
	p.Loops.Go(func() { run.Every(p.Ctx, 6*time.Hour, func(ctx context.Context) { purge(ctx, c.st, p.Log) }) })
	p.Loops.Go(func() { run.EveryAfter(p.Ctx, 15*time.Minute, reg.Sweep) })
	p.Loops.Go(func() { run.Every(p.Ctx, 10*time.Second, recheckStays(people, svc, p.Log)) })
	p.Loops.Go(func() { b.Run(p.Ctx) })
	p.Loops.Go(func() { b.WatchCommands(p.Ctx) })
	return nil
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

func serveAdmin(p *run.Process, c parts, stat *status.Collector, reg *registry.Registry, links link.Store, self link.Self, words *botcopy.Copy, switches *features.Service, speech *kitlang.Bot, emojis *emojilib.Library) error {
	h, err := web.New(web.Options{Store: c.st, Words: words, Lang: speech, Rechecker: reg, Inviter: c.client, Features: switches, Emoji: emojis, Links: links, Self: self, Key: p.Inst.PlatformKey,
		Instance: p.Inst.InstanceID, BotUsername: c.me.Username, BusUp: c.busUp, Status: stat, Now: time.Now, Log: p.Log,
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

// pairedNames lists the @usernames of the connected bots, for the bot's screens.
func pairedNames(links link.Store) func(context.Context) ([]string, error) {
	return func(ctx context.Context) ([]string, error) {
		ps, err := links.List(ctx)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, p := range ps {
			if p.ConnectedAt != nil && p.Username != "" {
				out = append(out, p.Username)
			}
		}
		return out, nil
	}
}

// purge forgets join requests older than their 30 days. The daily counters are
// history and are never dropped.
func purge(ctx context.Context, st *store.Store, log *slog.Logger) {
	now := time.Now()
	if _, err := st.PurgeRequests(ctx, now.Add(-rules.RequestKeep)); err != nil && ctx.Err() == nil {
		log.Warn("purge join requests", "err", err)
	}
}

// switchboard builds the feature switches and the emoji library behind one of
// them, which also dresses the bot's client in the emoji pack.
func switchboard(p *run.Process, c parts) (*features.Service, *emojilib.Library, error) {
	switches, err := features.New(settings.Features(), c.st, p.Log)
	if err != nil {
		return nil, nil, err
	}
	emojis, err := run.EmojiLibrary(run.Emoji{Client: c.client, Token: c.token, Pool: c.st.Pool(), Bus: c.bus,
		Instance: p.Inst.InstanceID, Switches: switches, Log: p.Log})
	return switches, emojis, err
}
