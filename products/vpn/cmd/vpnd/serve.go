package main

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/mrjvadi/products/kit/broadcast"
	"github.com/mrjvadi/products/kit/features"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/outgoing"
	"github.com/mrjvadi/products/kit/run"
	"github.com/mrjvadi/products/vpn/internal/announce"
	"github.com/mrjvadi/products/vpn/internal/backup"
	"github.com/mrjvadi/products/vpn/internal/bot"
	"github.com/mrjvadi/products/vpn/internal/connect"
	"github.com/mrjvadi/products/vpn/internal/delivery"
	"github.com/mrjvadi/products/vpn/internal/health"
	"github.com/mrjvadi/products/vpn/internal/jobs"
	"github.com/mrjvadi/products/vpn/internal/monitor"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/plainwarn"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/sharing"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/subpage"
	"github.com/mrjvadi/products/vpn/internal/switches"
	"github.com/mrjvadi/products/vpn/internal/web"
)

// Environment variables of this product (the app role, not the owner).
const (
	EnvPostgresDSN   = "VPN_POSTGRES_DSN"
	EnvEncryptionKey = "VPN_ENCRYPTION_KEY"
	// EnvPublicAPI switches /api/v1 (API tokens) on the public address on
	// ("1"). It needs the same public address and URL as the page.
	EnvPublicAPI = "VPN_PUBLIC_API"
	// EnvSubPage switches the public subscription page on ("1"). It also needs
	// the platform's public address and URL (PRODUCT_PUBLIC_ADDR, _URL); with
	// any of the three missing nothing is served on the internet.
	EnvSubPage = "VPN_SUBPAGE"
)

// healthEvery is how often the checker looks for panels that are due; each
// panel's own schedule (a minute when healthy, backing off when not) decides
// whether it is checked.
const healthEvery = 15 * time.Second

// backupCheckEvery is how often a due automatic backup is looked for;
// shareEvery how often addresses per service are counted.
const (
	backupCheckEvery = time.Minute
	shareEvery       = 15 * time.Minute
)

// jobEvery is how often usage is synced and reminders, expiries and removals
// are looked at; recoverEvery is how often paid-but-unfinished orders are
// finished.
const (
	jobEvery     = 5 * time.Minute
	recoverEvery = time.Minute
	// a paid order younger than this is still being served by the request that paid it
	recoverAge = 2 * time.Minute
)

// serve wires the bot onto the process the kit prepared: the store, the
// panel health checker, the sales flows, the Telegram bot, the housekeeping
// jobs and the admin API.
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
	st, err := store.Open(p.Ctx, dsn, p.Inst.InstanceID, box)
	if err != nil {
		return err
	}
	p.Cleanup(st.Close)
	if err := st.EnsureOwner(p.Ctx, ownerID); err != nil {
		return err
	}
	if err := st.AdoptConfigs(p.Ctx); err != nil {
		return err
	}
	// Existing http panels get their permanent badge (LAW-BOT-VPN-08).
	if _, err := st.BackfillPlainHTTP(p.Ctx); err != nil {
		return err
	}
	// No subscription token stays in plaintext (LAW-BOT-VPN-08).
	if n, err := st.MigrateSubTokens(p.Ctx); err != nil {
		return err
	} else if n > 0 {
		p.Log.Info("subscription tokens sealed", "count", n)
	}
	sw, err := switches.New(st, p.Log)
	if err != nil {
		return err
	}
	pageOn, apiOn := publicFlags(p)
	links := newResolver(p, st, sw, pageOn)
	live, err := startBot(p, st, sw, links, token)
	if err != nil {
		return err
	}

	news, err := startNews(p, st, live.client, live.switches)
	if err != nil {
		return err
	}

	backups, open := startOps(p, st, live.client, live.voice, ownerID)

	h, err := web.New(web.Options{PublicURL: p.Inst.PublicURL, PageOn: pageOn, PageSwitch: links.PageSwitch, APIOn: apiOn, Store: st, Key: p.Inst.PlatformKey,
		Instance: p.Inst.InstanceID, BotUsername: live.me.Username, Sales: live.sell, Broadcasts: news, Receipts: live.client.files, Grant: live.sell,
		Notify: live.voice, Keeper: live.keeper, Exit: outgoing.FromEnv(), Alert: live.voice.NotifyAdmins, Words: live.words, Lang: live.speech, Open: open, Backup: backups,
		Monitor:   monitor.New(monitor.Options{Panels: st.Panels, Open: open, Class: health.Class, Now: time.Now}),
		ForceJoin: &web.ForceJoin{Repo: live.locks, API: live.client.Client, BotID: live.me.ID},
		Deps:      []web.Dependency{{Name: "postgres", Check: st.Ping}}, Now: time.Now, Log: p.Log})
	if err != nil {
		return err
	}
	if err := openPublic(p, st, h, links, live, token, pageOn, apiOn); err != nil {
		return err
	}
	serveAdmin(p, h)
	ready(p, st)
	return nil
}

// newResolver decides what a customer receives, the page included only while
// the owner's switch is on.
func newResolver(p *run.Process, st *store.Store, sw *features.Service, pageOn bool) *delivery.Resolver {
	return &delivery.Resolver{Tokens: st, Hosts: st, PinStore: st.SetPanelCertPin, PageOn: pageOn, PublicURL: p.Inst.PublicURL, Open: connector(st),
		PageSwitch: func(ctx context.Context) bool { return sw.On(ctx, switches.SubPage) }}
}

// startNews starts sending the shop's broadcasts, under the owner's switch.
func startNews(p *run.Process, st *store.Store, client telegram, sw *features.Service) (*announce.Service, error) {
	news, err := announce.New(announce.Options{Store: st, Log: p.Log, Delete: client.DeleteMessage,
		Telegram: broadcast.Telegram{Client: client, Options: client, Copier: client, Pinner: client},
		Enabled:  func(ctx context.Context) bool { return sw.On(ctx, switches.Broadcast) }})
	if err != nil {
		return nil, err
	}
	p.Loops.Go(func() { news.Run(p.Ctx) })
	return news, nil
}

// startOps starts the panel health checks, the automatic backup and the
// link-sharing check, and returns what the admin API needs of them.
func startOps(p *run.Process, st *store.Store, client telegram, voice *bot.Notifier, ownerID int64) (backup.Service, opener) {
	checker := health.New(st, connector(st), time.Now, p.Log)
	p.Loops.Go(func() { run.Every(p.Ctx, healthEvery, func(ctx context.Context) { checker.Sweep(ctx) }) })
	backups := backup.Service{Store: st, Sender: client, Speak: voice.Speaking, Owner: ownerID, Instance: p.Inst.InstanceID, Now: time.Now, Log: p.Log}
	p.Loops.Go(func() { run.Every(p.Ctx, backupCheckEvery, backups.SendDue) })
	open := connector(st)
	shares := sharing.Checker{Store: st, Open: open, Alert: voice, Now: time.Now, Log: p.Log}
	p.Loops.Go(func() { run.Every(p.Ctx, shareEvery, shares.Run) })
	return backups, open
}

// opener connects to one panel.
type opener = func(ctx context.Context, pn store.Panel) (panel.Panel, error)

// connector opens panels with the credentials of st.
func connector(st *store.Store) opener {
	return func(ctx context.Context, pn store.Panel) (panel.Panel, error) { return connect.Open(ctx, st, pn) }
}

// serveAdmin serves the panel behind the platform's sign-in, when it has an address.
func serveAdmin(p *run.Process, h *web.Handler) {
	if p.Inst.AdminAddr == "" {
		return
	}
	if p.Inst.PlatformKey == nil {
		p.Log.Warn("no platform key: the web panel will refuse every request")
	}
	p.Admin(h)
}

// publicFlags says what may be shown to the internet: each needs its own flag
// and the platform's public address and URL.
func publicFlags(p *run.Process) (page, api bool) {
	reachable := p.Inst.PublicAddr != "" && p.Inst.PublicURL != ""
	return reachable && os.Getenv(EnvSubPage) == "1", reachable && os.Getenv(EnvPublicAPI) == "1"
}

// servePublic serves what this product shows the internet: the token-gated
// subscription page (read-only), /api/v1 (API tokens) and the customer web app,
// all rate-limited. app is nil without a public address of its own.
func servePublic(p *run.Process, st *store.Store, h *web.Handler, app http.Handler, links *delivery.Resolver, live talk,
	pageOn, apiOn bool,
) error {
	payBack := returnBase(p.Inst.PublicAddr, p.Inst.PublicURL) != ""
	if !pageOn && !apiOn && app == nil && !payBack {
		p.Log.Info("nothing is served publicly")
		return nil
	}
	m := http.NewServeMux()
	if app != nil {
		m.Handle(bot.AppPath, app)
	}
	if payBack {
		servePayments(m, live, p.Log)
	}
	if apiOn {
		m.Handle("/api/v1/", h.PublicAPI())
	}
	if pageOn {
		page, err := subpage.New(subpage.Options{Store: st, BaseURL: p.Inst.PublicURL, Configs: links.Configs, Lines: links.Lines, Sub: links.SubFeed, Language: live.speech.Code, Now: time.Now, Log: p.Log,
			ShowConfigs: func(ctx context.Context) bool { return live.switches.On(ctx, switches.SubPageConfigs) }})
		if err != nil {
			return err
		}
		// The page's own handler answers every other path (its 404s are rate limited).
		m.Handle("/", whileOn(links.PageSwitch, page))
	}
	p.Public(m)
	return nil
}

// startBot connects to Telegram and starts what talks to customers: the bot,
// the Stars sink, the housekeeping and the recovery of paid-but-unfinished
// orders. It returns what the admin API also needs.
func startBot(p *run.Process, st *store.Store, sw *features.Service, links *delivery.Resolver, token string) (talk, error) {
	client, sniffer, me, err := dialTelegram(p.Ctx, token)
	if err != nil {
		return talk{}, err
	}
	p.Log.Info("telegram", "bot", me.Username, "id", me.ID)
	run.CustomEmoji(client.Client, sw, p.Log) // the owner's emoji pack, while its switch is on
	open := connector(st)
	voice := bot.NewNotifier()
	sell, err := sales.New(sales.Options{Store: st, Open: open, Notifier: voice, Now: time.Now, Log: p.Log,
		PublicURL: returnBase(p.Inst.PublicAddr, p.Inst.PublicURL), Switch: sw.On})
	if err != nil {
		return talk{}, err
	}
	// what an earlier version kept is taken over before anything is served
	if err := sell.TakeOver(p.Ctx); err != nil {
		return talk{}, err
	}
	keeper, err := newKeeper(p, st, links)
	if err != nil {
		return talk{}, err
	}
	sell.UseKeeper(keeper)
	refresh := func() {} // republishes the menus, once the bot is there
	speech, words, err := speak(p, st, sw, me, func() { refresh() })
	if err != nil {
		return talk{}, err
	}
	locks, err := st.Locks()
	if err != nil {
		return talk{}, err
	}
	wall := &bot.ForceJoin{Locks: locks.Locks, Chats: client.Client, On: sw.On,
		Members: memberlink.New(memberlink.Config{Own: client.Client, SelfID: me.ID, Log: p.Log})}
	b, err := bot.New(client, st, sell, bot.Config{Username: me.Username, Links: links, Words: words, ForceJoin: wall,
		Lang: speech, Users: kitlang.PGUsers{Pool: st.Pool()}, Features: sw, WebApp: webAppAddress(p, sw), Menu: client.Client}, time.Now, p.Log)
	if err != nil {
		return talk{}, err
	}
	voice.Bind(b)
	refresh = func() { b.SyncCommands(p.Ctx) }
	sniffer.SetSink(bot.StarsSink{Sales: sell, API: client.stars, Log: p.Log, Words: words, Speak: voice.Speaking})
	housekeeping := jobs.New(st, open, voice, time.Now, p.Log)
	housekeeping.UseKeeper(keeper)
	p.Loops.Go(func() { b.Run(p.Ctx) })
	p.Loops.Go(func() { b.WatchCommands(p.Ctx) })
	p.Loops.Go(func() { b.WatchMenuButton(p.Ctx) })
	p.Loops.Go(func() { run.Every(p.Ctx, jobEvery, housekeeping.Tick) })
	p.Loops.Go(func() { run.Every(p.Ctx, recoverEvery, func(ctx context.Context) { sell.Recover(ctx, recoverAge) }) })
	// Panels on http:// or with an accepted self-signed certificate are
	// told about, direct or through the outgoing server (LAW-BOT-VPN-08).
	plain := plainwarn.Warner{Store: st, Alert: voice.NotifyAdmins, Log: p.Log}
	p.Loops.Go(func() { run.Every(p.Ctx, recoverEvery, plain.Sweep) })

	return talk{chat: b, sell: sell, voice: voice, client: client, me: me, words: words, switches: sw, locks: locks, speech: speech, keeper: keeper}, nil
}

// ready opens /healthz and has it carry the instance's user count.
func ready(p *run.Process, st *store.Store) {
	p.Ready(st.Ping)
	p.Health.Users(st.CountUsers)
}
