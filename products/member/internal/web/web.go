// Package web is the member bot's panel API, served on the internal admin
// address for the hub to proxy (panel/v1), plus the embedded app.
//
// Every request carries the hub's signed identity; what is decided here is
// the second question: is that Telegram user an admin of this bot, and with
// which permissions (the same admins table the bot reads).
package web

import (
	"context"
	"crypto/ed25519"
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/mrjvadi/products/kit/admins"
	"github.com/mrjvadi/products/kit/emojilib"
	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/joinlink"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/member/internal/admin"
	"github.com/mrjvadi/products/member/internal/botcopy"
	"github.com/mrjvadi/products/member/internal/settings"
	"github.com/mrjvadi/products/member/internal/store"
)

//go:embed dist
var dist embed.FS

// Store is what the API needs; *store.Store implements it.
type Store interface {
	Admin(ctx context.Context, id int64) (admin.Admin, error)
	Admins(ctx context.Context) ([]admin.Admin, error)
	ChangeAdmin(ctx context.Context, actorID, targetID int64, perms *admin.Perms) (admin.Admin, error)

	Channel(ctx context.Context, chatID int64) (store.Channel, error)
	Channels(ctx context.Context) ([]store.Channel, error)
	SetAcceptRequests(ctx context.Context, chatID int64, on bool) (store.Channel, error)
	SetLink(ctx context.Context, chatID int64, link joinlink.State) error

	Today(ctx context.Context, now time.Time) (map[int64]store.DayCount, error)
	Series(ctx context.Context, chatID int64, days int, now time.Time) ([]store.DayCount, error)
	LinkTotals(ctx context.Context, days int, now time.Time) ([]store.LinkCount, error)

	Settings(ctx context.Context) (map[string]string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Rechecker asks Telegram about the bot's own standing in a channel.
type Rechecker interface {
	Recheck(ctx context.Context, chatID int64) (store.Channel, error)
}

// Inviter makes invite links; *tg.Client implements it.
type Inviter = joinlink.Maker

// Dependency is something the status endpoint pings.
type Dependency = panelapi.Dependency

// Options is what New needs.
type Options struct {
	// Words is the bot's texts, served to the texts page. Required.
	Words     *botcopy.Copy
	Store     Store
	Rechecker Rechecker
	// Inviter makes the links of channels whose source is the bot (nil: none
	// can be made).
	Inviter Inviter
	// Lang is the bot's language, shared with the bot. Nil: one over Store.
	Lang *kitlang.Bot
	// Emoji is the custom emoji library; nil: there is none.
	Emoji *emojilib.Library
	// Features is the switches the bot reads; share its Service. Nil: one
	// over Store.
	Features    *features.Service
	Links       link.Store
	Self        link.Self
	Key         ed25519.PublicKey // nil: refuse every request
	Instance    string
	BotUsername string
	// BusUp reports whether the bot can answer other bots right now.
	BusUp  func() bool
	Status *status.Collector
	Deps   []Dependency
	Now    func() time.Time
	Log    *slog.Logger
}

// Handler serves the API and the app.
type Handler struct {
	Options
	http.Handler
}

// New builds the handler.
func New(o Options) (*Handler, error) {
	if o.Store == nil || o.Rechecker == nil || o.Links == nil || o.Words == nil || o.Instance == "" {
		return nil, errors.New("web: store, rechecker, links, words and instance are required")
	}
	o.defaults()
	o.BotUsername = strings.TrimPrefix(o.BotUsername, "@")
	if o.Features == nil {
		sw, err := features.New(settings.Features(), o.Store, o.Log)
		if err != nil {
			return nil, fmt.Errorf("web: %w", err)
		}
		o.Features = sw
	}
	if o.Lang == nil {
		bot, err := botcopy.NewLang(context.Background(), o.Store, kitlang.BotOptions{Log: o.Log})
		if err != nil {
			return nil, fmt.Errorf("web: %w", err)
		}
		o.Lang = bot
	}
	h := &Handler{Options: o}
	var textsErr error
	mux, err := panelapi.Mount(dist, "dist", func(m *http.ServeMux) {
		h.routes(m)
		textsErr = errors.Join(h.textRoutes(m), h.langRoutes(m), h.emojiRoutes(m))
	})
	if err = errors.Join(err, textsErr); err != nil {
		return nil, fmt.Errorf("web: %w", err)
	}
	h.Handler = panelapi.Gate[admin.Admin]{Key: o.Key, Instance: o.Instance, Now: o.Now, Log: o.Log, Next: mux,
		Resolve: o.Store.Admin}
	return h, nil
}

func (o *Options) defaults() {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.BusUp == nil {
		o.BusUp = func() bool { return false }
	}
}

func (h *Handler) routes(m *http.ServeMux) {
	m.HandleFunc("GET /api/me", h.me)
	m.Handle("GET /api/status", h.gated(admin.Stats, panelapi.StatusHandler(h.Status, h.Deps)))
	m.HandleFunc("GET /api/dashboard", h.dashboard)
	m.HandleFunc("GET /api/stats", h.stats)

	m.HandleFunc("GET /api/channels", h.listChannels)
	m.HandleFunc("PATCH /api/channels/{id}", h.patchChannel)
	m.HandleFunc("POST /api/channels/{id}/recheck", h.recheck)

	a := admins.Handlers(h.adminRoutes())
	m.HandleFunc("GET /api/admins", a.List)
	m.HandleFunc("POST /api/admins", a.Add)
	m.HandleFunc("PATCH /api/admins/{id}", a.Patch)
	m.HandleFunc("DELETE /api/admins/{id}", a.Remove)

	m.HandleFunc("GET /api/settings", h.getSettings)
	m.HandleFunc("PUT /api/settings", h.putSettings)

	features.Routes(m, features.HTTP{Service: h.Features, Words: h.Lang.Bundle, Allow: func(r *http.Request) bool { return adminOf(r).Can(admin.Settings) }})

	// With new connections switched off, what is there can still be seen and
	// removed.
	link.Routes(m, h.Links, h.Self, func(r *http.Request) bool {
		return adminOf(r).Can(admin.Bots) &&
			(r.Method == http.MethodGet || r.Method == http.MethodDelete || h.Features.On(r.Context(), settings.FeatureConnected))
	})
}

// gated runs next only for an admin holding permission p.
func (h *Handler) gated(p admin.Permission, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.require(w, r, p) {
			next.ServeHTTP(w, r)
		}
	})
}

func adminOf(r *http.Request) admin.Admin { return panelapi.From[admin.Admin](r) }

func (h *Handler) require(w http.ResponseWriter, r *http.Request, p admin.Permission) bool {
	return panelapi.Require(w, adminOf(r).Can(p))
}

// storeErr answers a store failure.
func (h *Handler) storeErr(w http.ResponseWriter, err error) { panelapi.StoreFail(w, h.Log, err) }

// ── me ─────────────────────────────────────────────────────────────────────

// adminRoutes are kit/admins' handlers over this product's permissions.
func (h *Handler) adminRoutes() admins.HTTP[admin.Perms] {
	return admins.HTTP[admin.Perms]{Repo: h.Store, Rules: admin.Rules(), Full: admin.Full(), Flags: admin.Flags,
		Actor: adminOf, StoreErr: h.storeErr}
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	me := h.adminRoutes().Identity(adminOf(r), h.Instance, h.BotUsername, h.BusUp())
	me.BotLang = h.Lang.Code(r.Context())
	panelapi.Reply(w, http.StatusOK, me)
}
