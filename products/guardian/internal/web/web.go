// Package web is the guardian's panel API, served on the internal admin
// address for the hub to proxy (panel/v1), plus the embedded React app.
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

	guardv1 "github.com/mrjvadi/platform-contracts/guard/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/guardian/internal/admin"
	"github.com/mrjvadi/products/guardian/internal/botcopy"
	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/kit/admins"
	"github.com/mrjvadi/products/kit/emojilib"
	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/forcejoin"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/kit/promoplan"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/kit/status"
)

//go:embed dist
var dist embed.FS

// Store is what the API needs; *store.Store implements it.
type Store interface {
	Admin(ctx context.Context, id int64) (admin.Admin, error)
	Admins(ctx context.Context) ([]admin.Admin, error)
	ChangeAdmin(ctx context.Context, actorID, targetID int64, perms *admin.Perms) (admin.Admin, error)

	Targets(ctx context.Context) ([]store.Target, error)
	Target(ctx context.Context, id int64) (store.Target, error)
	AddUploaderTarget(ctx context.Context, box *secretbox.Box, label, username, uploaderInstance string) (store.Target, error)
	AddExternalTarget(ctx context.Context, label, username string) (store.Target, error)
	RenameTarget(ctx context.Context, id int64, label string) error
	SetTargetEnabled(ctx context.Context, id int64, on bool) error
	SetTargetMembership(ctx context.Context, id int64, where string) error
	DeleteTarget(ctx context.Context, id int64) error
	RotateTarget(ctx context.Context, box *secretbox.Box, id int64) (store.Target, error)
	TargetKey(ctx context.Context, box *secretbox.Box, id int64) (store.Target, guardv1.Key, error)
	MarkConnected(ctx context.Context, id int64) error

	ListCodes(ctx context.Context, f store.CodeFilter) ([]store.Code, int, error)
	AddCode(ctx context.Context, targetID int64, slug, title, custom string) (store.Code, error)
	AddCodes(ctx context.Context, targetID int64, items []store.BulkItem) ([]store.Code, []bool, error)
	PatchCode(ctx context.Context, id int64, p store.CodePatch) (store.Code, error)
	DeleteCode(ctx context.Context, id int64) error

	LockRepo() forcejoin.Repo

	Settings(ctx context.Context) (map[string]string, error)
	SetSetting(ctx context.Context, key, value string) error

	ListUsers(ctx context.Context, f store.UserFilter) ([]store.User, int, error)
	Ban(ctx context.Context, id, by int64, reason string) error
	Unban(ctx context.Context, id int64) error

	Stats(ctx context.Context, days int, now time.Time) ([]store.DayStat, error)
	UserCounts(ctx context.Context, now time.Time) (int, int, int, error)
}

// Messenger is the part of the Bot API the lock checks use; *tg.Client implements it.
type Messenger interface {
	GetChat(ctx context.Context, ref string) (tg.Chat, error)
	GetChatMember(ctx context.Context, chatID, userID int64) (tg.ChatMember, error)
	CreateChatInviteLink(ctx context.Context, chatID int64, o tg.InviteLinkOpts) (tg.ChatInviteLink, error)
}

// Dependency is something the status endpoint pings.
type Dependency = panelapi.Dependency

// Options is what New needs.
type Options struct {
	Store Store
	// Words is the bot's texts and buttons, served to the texts page. Required.
	Words *botcopy.Copy
	// Lang is the bot's language, shared with the bot. Nil: read from Store.
	Lang        *kitlang.Bot
	Key         ed25519.PublicKey // nil: refuse every request
	Instance    string
	BotUsername string // the guardian's own @name, for links and pairing
	BotID       int64  // the guardian's own Telegram id, for the "is it admin" check
	Box         *secretbox.Box
	Messenger   Messenger
	// MemberBot, Links and Self are the owner's paired ممبر bot (nil: none,
	// and the guardian alone checks its locks).
	MemberBot MemberBot
	Links     link.Store
	Self      link.Self
	// Ads is the ad buttons of the owner's paired promo bot (nil: none).
	Ads promoplan.Source
	// Reports is the locks' limits and reports, shared with the bot. Nil: none.
	Reports *forcejoin.Reports
	// Emoji is the custom emoji library; nil: there is none.
	Emoji *emojilib.Library
	// Features is the switches the bot reads; share its Service. Nil: one
	// over Store.
	Features *features.Service
	Status   *status.Collector
	Deps     []Dependency
	Now      func() time.Time
	Log      *slog.Logger
}

// Handler serves the API and the app.
type Handler struct {
	Options
	http.Handler
}

// New builds the handler.
func New(o Options) (*Handler, error) {
	if o.Store == nil || o.Words == nil || o.Instance == "" {
		return nil, fmt.Errorf("web: store, words and instance are required")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	o.BotUsername = strings.TrimPrefix(o.BotUsername, "@")
	if o.Features == nil {
		sw, err := features.New(texts.Features(), o.Store, o.Log)
		if err != nil {
			return nil, fmt.Errorf("web: %w", err)
		}
		o.Features = sw
	}
	if o.Lang == nil {
		l, err := botcopy.NewLang(context.Background(), o.Store, kitlang.BotOptions{Log: o.Log})
		if err != nil {
			return nil, fmt.Errorf("web: %w", err)
		}
		o.Lang = l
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
	// Every request carries the hub's signed identity; what is decided here is
	// the second question: is that Telegram user an admin of this bot.
	h.Handler = panelapi.Gate[admin.Admin]{Key: o.Key, Instance: o.Instance, Now: o.Now, Log: o.Log, Next: mux,
		Resolve: o.Store.Admin}
	return h, nil
}

func (h *Handler) routes(m *http.ServeMux) {
	m.HandleFunc("GET /api/me", h.me)
	m.HandleFunc("GET /api/stats", h.stats)
	m.Handle("GET /api/status", h.gated(admin.ViewStats, panelapi.StatusHandler(h.Status, h.Deps)))

	m.HandleFunc("GET /api/targets", h.listTargets)
	m.HandleFunc("POST /api/targets", h.addTarget)
	m.HandleFunc("PATCH /api/targets/{id}", h.patchTarget)
	m.HandleFunc("DELETE /api/targets/{id}", h.deleteTarget)
	m.HandleFunc("POST /api/targets/{id}/pairing", h.pairing)
	m.HandleFunc("POST /api/targets/{id}/rotate", h.rotate)
	m.HandleFunc("POST /api/targets/{id}/connected", h.connected)

	m.HandleFunc("GET /api/codes", h.listCodes)
	m.HandleFunc("POST /api/codes", h.addCodes)
	m.HandleFunc("PATCH /api/codes/{id}", h.patchCode)
	m.HandleFunc("DELETE /api/codes/{id}", h.deleteCode)

	h.lockRoutes(m)
	h.memberRoutes(m)
	h.promoRoutes(m)
	features.Routes(m, features.HTTP{Service: h.Features, Words: h.Lang.Bundle, Allow: func(r *http.Request) bool { return adminOf(r).Can(admin.ManageTexts) }})

	m.HandleFunc("GET /api/settings", h.getSettings)
	m.HandleFunc("PUT /api/settings", h.putSettings)

	m.HandleFunc("GET /api/users", h.listUsers)
	m.HandleFunc("POST /api/users/{id}/ban", h.banUser)
	m.HandleFunc("POST /api/users/{id}/unban", h.unbanUser)

	a := admins.Handlers(h.adminRoutes())
	m.HandleFunc("GET /api/admins", a.List)
	m.HandleFunc("PUT /api/admins/{id}", a.Put)
	m.HandleFunc("DELETE /api/admins/{id}", a.Remove)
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

// ── wire shapes ────────────────────────────────────────────────────────────

// adminRoutes are kit/admins' handlers over this product's permissions.
func (h *Handler) adminRoutes() admins.HTTP[admin.Perms] {
	return admins.HTTP[admin.Perms]{Repo: h.Store, Rules: admin.Rules(), Full: admin.Full(), Flags: admin.Flags,
		Actor: adminOf, StoreErr: storeErr,
		Fail: func(w http.ResponseWriter, status int, reason string) {
			if reason == admins.ReasonNotAllowed {
				reason = "cannot_grant"
			}
			fail(w, status, reason)
		}}
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, struct {
		admins.View
		Instance    string `json:"instance"`
		BotUsername string `json:"bot_username"`
		BotLang     string `json:"bot_lang"`
	}{h.adminRoutes().View(adminOf(r)), h.Instance, h.BotUsername, h.Lang.Code(r.Context())})
}

// ── json ───────────────────────────────────────────────────────────────────

func reply(w http.ResponseWriter, code int, v any) { panelapi.Reply(w, code, v) }

func fail(w http.ResponseWriter, code int, msg string) { panelapi.Fail(w, code, msg) }

func decode(w http.ResponseWriter, r *http.Request, v any) bool { return panelapi.Decode(w, r, v) }

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) { return panelapi.PathID(w, r) }

func parseInt(s string) (int64, bool) { return panelapi.PositiveInt(s) }
