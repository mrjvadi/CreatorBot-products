// Package web is the promo bot's panel API, served on the internal admin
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
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/mrjvadi/products/kit/admins"
	"github.com/mrjvadi/products/kit/channels"
	"github.com/mrjvadi/products/kit/emojilib"
	"github.com/mrjvadi/products/kit/features"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/botcopy"
	"github.com/mrjvadi/products/promo/internal/fleet"
	"github.com/mrjvadi/products/promo/internal/helper"
	"github.com/mrjvadi/products/promo/internal/jobs"
	"github.com/mrjvadi/products/promo/internal/members"
	"github.com/mrjvadi/products/promo/internal/reports"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/texts"
)

//go:embed dist
var dist embed.FS

// Store is what the API needs; *store.Store implements it.
type Store interface {
	Admin(ctx context.Context, id int64) (admin.Admin, error)
	Admins(ctx context.Context) ([]admin.Admin, error)
	ChangeAdmin(ctx context.Context, actorID, targetID int64, perms *admin.Perms) (admin.Admin, error)

	Ad(ctx context.Context, id int32) (ads.Ad, error)
	Ads(ctx context.Context, states ...ads.State) ([]ads.Ad, error)
	CreateAd(ctx context.Context, spec ads.Spec, by int64) (ads.Ad, error)
	UpdateAd(ctx context.Context, id int32, version int64, spec ads.Spec) (ads.Ad, error)
	ChangeState(ctx context.Context, id int32, version int64, act ads.Action, nowMs int64) (ads.Ad, error)
	DeleteAd(ctx context.Context, id int32) error

	Tags(ctx context.Context) ([]store.Tag, error)
	CreateTag(ctx context.Context, name string) (store.Tag, error)
	RenameTag(ctx context.Context, id int32, name string) (store.Tag, error)
	DeleteTag(ctx context.Context, id int32) error
	BotTags(ctx context.Context) (map[string][]int32, error)
	SetBotTags(ctx context.Context, bot string, tagIDs []int32) error

	Channels(ctx context.Context) ([]store.Channel, error)
	Channel(ctx context.Context, chat int64) (store.Channel, error)
	SetChannelTags(ctx context.Context, chat int64, tagIDs []int32) error
	PostButtons(ctx context.Context, chat int64) (store.PostButtons, error)
	SetPostButtons(ctx context.Context, chat int64, p store.PostButtons) error
	ChannelTags(ctx context.Context) ([]store.ChannelTag, error)
	CreateChannelTag(ctx context.Context, name string, parent int32) (store.ChannelTag, error)
	UpdateChannelTag(ctx context.Context, id int32, name string, parent int32) (store.ChannelTag, error)
	DeleteChannelTag(ctx context.Context, id int32) error

	Banners(ctx context.Context) ([]store.Banner, error)
	Banner(ctx context.Context, id int32) (store.Banner, error)
	PremiumState(ctx context.Context) (store.Premium, error)
	CreateBanner(ctx context.Context, source, main int64, spec banner.Spec, by int64) (store.Banner, error)
	UpdateBanner(ctx context.Context, id int32, version int64, spec banner.Spec) (store.Banner, error)
	DeleteBanner(ctx context.Context, id int32) error
	SetBannerContent(ctx context.Context, id int32, version, source, main int64, spec banner.Spec) (store.Banner, error)
	SaveHelperPost(ctx context.Context, p store.HelperPost) error
	HelperPosts(ctx context.Context) ([]store.HelperPost, error)
	DeleteHelperPost(ctx context.Context, chat, message int64) error
	Campaigns(ctx context.Context, states ...banner.State) ([]store.Campaign, error)
	Campaign(ctx context.Context, id int32) (store.Campaign, error)
	CreateCampaign(ctx context.Context, spec banner.CampaignSpec, by int64) (store.Campaign, error)
	UpdateCampaign(ctx context.Context, id int32, version int64, spec banner.CampaignSpec) (store.Campaign, error)
	ChangeCampaignState(ctx context.Context, id int32, version int64, act banner.Action) (store.Campaign, error)
	DeleteCampaign(ctx context.Context, id int32) error
	Templates(ctx context.Context) ([]store.Template, error)
	Template(ctx context.Context, id int32) (store.Template, error)
	CreateTemplate(ctx context.Context, kind, name string, data json.RawMessage, by int64) (store.Template, error)
	DeleteTemplate(ctx context.Context, id int32) error

	JoinSeries(ctx context.Context, days int, now time.Time) ([]store.DayJoins, error)
	AdJoinTotals(ctx context.Context) (map[int32]int, error)

	Settings(ctx context.Context) (map[string]string, error)
	SetSetting(ctx context.Context, key, value string) error

	Archive(ctx context.Context) ([]store.Archived, error)
}

// Members lists the channels of the paired ممبرها.
type Members interface {
	Channels(ctx context.Context) (members.Listing, error)
}

// Rechecker asks Telegram about the bot's own standing in a channel;
// *channels.Registry implements it.
type Rechecker interface {
	Recheck(ctx context.Context, chatID int64) (channels.Channel, error)
}

// Days lists the sends of a day; *jobs.Timeline implements it.
type Days interface {
	Day(ctx context.Context, from, to time.Time, f jobs.Filter) ([]jobs.Entry, error)
}

// Dependency is something the status endpoint pings.
type Dependency = panelapi.Dependency

// Options is what New needs.
type Options struct {
	// Composer sends the preview of a banner written in the panel; nil turns
	// writing banners there off. Helper is nil when there are no helper bots.
	Composer Composer
	Helper   *helper.Engine
	// Words is the bot's texts, served to the texts page. Required.
	Words *botcopy.Copy
	// Lang is the bot's language, shared with the bot. Nil: one over Store.
	Lang        *kitlang.Bot
	Store       Store
	Members     Members
	Fleet       *fleet.Fleet
	Links       link.Store
	Self        link.Self
	Key         ed25519.PublicKey // nil: refuse every request
	Instance    string
	BotUsername string
	// BusUp reports whether the bot can serve other bots right now.
	BusUp  func() bool
	Status *status.Collector
	Deps   []Dependency
	// Recheck and Days serve the banner endpoints that need Telegram or the
	// planner; without them those answer 503.
	Recheck Rechecker
	Days    Days
	// Premium runs the premium test; Refused says why the planner turned a
	// campaign away. Both may be nil.
	Premium PremiumChecker
	Refused Refusals
	// OnChange is called after an ad is saved or changes state, so the
	// background work looks at it now; may be nil.
	OnChange func()
	// Features is the switches the bot reads; share its Service. Nil: one of
	// its own over Store.
	Features *features.Service
	// Reports serves the reports with an ID; nil: there are none.
	Reports *reports.Reports
	// Emoji is the custom emoji library; nil: there is none.
	Emoji *emojilib.Library
	Now   func() time.Time
	Log   *slog.Logger
}

// Handler serves the API and the app.
type Handler struct {
	Options
	http.Handler
}

// fill gives the options that were left out their defaults.
func (o *Options) fill() error {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.BusUp == nil {
		o.BusUp = func() bool { return false }
	}
	if o.OnChange == nil {
		o.OnChange = func() {}
	}
	if o.Features == nil {
		sw, err := features.New(texts.Features(), o.Store, o.Log)
		if err != nil {
			return fmt.Errorf("web: %w", err)
		}
		o.Features = sw
	}
	if o.Lang == nil {
		bot, err := botcopy.NewLang(context.Background(), o.Store, kitlang.BotOptions{Log: o.Log})
		if err != nil {
			return fmt.Errorf("web: %w", err)
		}
		o.Lang = bot
	}
	o.BotUsername = strings.TrimPrefix(o.BotUsername, "@")
	return nil
}

// New builds the handler.
func New(o Options) (*Handler, error) {
	if o.Store == nil || o.Members == nil || o.Fleet == nil || o.Links == nil || o.Words == nil || o.Instance == "" {
		return nil, errors.New("web: store, members, fleet, links, words and instance are required")
	}
	if err := o.fill(); err != nil {
		return nil, err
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
	h.Handler = panelapi.Gate[admin.Admin]{Key: o.Key, Instance: o.Instance, Now: o.Now, Log: o.Log, Next: h.switched(mux),
		Resolve: o.Store.Admin}
	return h, nil
}

func (h *Handler) routes(m *http.ServeMux) {
	m.HandleFunc("GET /api/me", h.me)
	m.Handle("GET /api/status", h.gated(admin.Stats, panelapi.StatusHandler(h.Status, h.Deps)))
	m.HandleFunc("GET /api/dashboard", h.dashboard)
	m.HandleFunc("GET /api/stats", h.stats)

	m.HandleFunc("GET /api/ads", h.listAds)
	m.HandleFunc("POST /api/ads", h.createAd)
	m.HandleFunc("GET /api/ads/{id}", h.getAd)
	m.HandleFunc("PUT /api/ads/{id}", h.updateAd)
	m.HandleFunc("DELETE /api/ads/{id}", h.deleteAd)
	m.HandleFunc("POST /api/ads/{id}/pause", h.stateChange(ads.Pause))
	m.HandleFunc("POST /api/ads/{id}/resume", h.stateChange(ads.Resume))
	m.HandleFunc("POST /api/ads/{id}/end", h.stateChange(ads.End))
	m.HandleFunc("GET /api/channels", h.channels)
	h.bannerRoutes(m)
	h.premiumRoutes(m)
	h.composeRoutes(m)
	h.helperRoutes(m)
	h.reportRoutes(m)

	m.HandleFunc("GET /api/bots", h.listBots)
	m.HandleFunc("PUT /api/bots/{address}/tags", h.setBotTags)
	m.HandleFunc("GET /api/tags", h.listTags)
	m.HandleFunc("POST /api/tags", h.createTag)
	m.HandleFunc("PATCH /api/tags/{id}", h.renameTag)
	m.HandleFunc("DELETE /api/tags/{id}", h.deleteTag)

	a := admins.Handlers(h.adminRoutes())
	m.HandleFunc("GET /api/admins", a.List)
	m.HandleFunc("POST /api/admins", a.Add)
	m.HandleFunc("PATCH /api/admins/{id}", a.Patch)
	m.HandleFunc("DELETE /api/admins/{id}", a.Remove)

	m.HandleFunc("GET /api/settings", h.getSettings)
	m.HandleFunc("PUT /api/settings", h.putSettings)

	link.Routes(m, h.Links, h.Self, func(r *http.Request) bool { return adminOf(r).Can(admin.Bots) })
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

// storeErr answers a store failure with a short code the panel translates; the
// error text stays in the log.
func (h *Handler) storeErr(w http.ResponseWriter, err error) {
	var field *ads.FieldError
	var bfield *banner.FieldError
	switch {
	case errors.As(err, &bfield):
		panelapi.Reply(w, http.StatusBadRequest, map[string]string{"error": "invalid", "field": bfield.Field})
	case errors.Is(err, banner.ErrBadTransition):
		panelapi.Fail(w, http.StatusConflict, "bad_state")
	case errors.As(err, &field):
		panelapi.Reply(w, http.StatusBadRequest, map[string]string{"error": "invalid", "field": field.Field})
	case errors.Is(err, store.ErrStale):
		panelapi.Fail(w, http.StatusConflict, "stale")
	case errors.Is(err, store.ErrEnded):
		panelapi.Fail(w, http.StatusConflict, "ended")
	case errors.Is(err, ads.ErrBadTransition):
		panelapi.Fail(w, http.StatusConflict, "bad_state")
	case errors.Is(err, ads.ErrExpired):
		panelapi.Fail(w, http.StatusBadRequest, "expired")
	default:
		panelapi.StoreFail(w, h.Log, err)
	}
}

// ── me ─────────────────────────────────────────────────────────────────────

// adminRoutes are kit/admins' handlers over this product's permissions.
func (h *Handler) adminRoutes() admins.HTTP[admin.Perms] {
	return admins.HTTP[admin.Perms]{Repo: h.Store, Rules: admin.Rules(), Full: admin.Full(), Flags: admin.Flags,
		Actor: adminOf, StoreErr: h.storeErr}
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	me := h.adminRoutes().Identity(adminOf(r), h.Instance, h.BotUsername, h.BusUp())
	me.BotLang = h.Lang.Code(r.Context())
	panelapi.Reply(w, http.StatusOK, struct {
		admins.Identity
		Timezone string `json:"timezone"`
	}{me, "Asia/Tehran"})
}
