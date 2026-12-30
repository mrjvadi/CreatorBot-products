// Package web is the uploader's settings panel, served on the internal admin
// address for the panel hub to proxy (panel/v1).
//
// It is two things: a JSON API under /api, and a single-page React app
// (web/, built into dist/ and embedded here) that talks to it. The app is
// served at the root of whatever prefix the hub mounts this instance under;
// it uses only relative URLs and hash routing, so it needs to know nothing
// about that prefix and the hub needs to rewrite nothing.
//
// Every request must carry the hub's signed identity token. There is no
// session, no cookie and no login here — the hub did that — and there is no
// way to reach these pages except through the hub, because the token can only
// be minted with the platform's private key. What this package decides is the
// second question: given that the hub says this is Telegram user N, is N an
// admin of this instance, and what may they do? That answer comes from the
// same admin table the bot's commands use, so the web and the bot can never
// disagree about who is allowed what.
package web

import (
	"context"
	"crypto/ed25519"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"
	sponsorv1 "github.com/mrjvadi/platform-contracts/sponsor/v1"
	"github.com/mrjvadi/platform-sdk-go/spa"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/emojilib"
	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/botcopy"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/gate"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/sponsor"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

//go:embed dist
var dist embed.FS

// maxBody bounds a request body. The largest legitimate body is a welcome
// text; anything past this is not a form, it is a mistake or an attack.
const maxBody = 64 << 10

// Store is what the API needs. The same interface shape as the bot's, so a
// setting changed here and one changed by command go through identical calls.
type Store interface {
	Codes(ctx context.Context, limit int) ([]code.Code, error)
	CodeBySlug(ctx context.Context, slug code.Slug) (code.Code, error)
	SaveCode(ctx context.Context, c code.Code) error
	DeleteCode(ctx context.Context, id code.ID) error
	Admin(ctx context.Context, telegramID int64) (admin.Admin, error)
	SaveAdmin(ctx context.Context, a admin.Admin, addedBy int64) error
	RemoveAdmin(ctx context.Context, telegramID int64) error
	Admins(ctx context.Context) ([]admin.Admin, error)
	Setting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
	LockStatsFor(ctx context.Context, chats []int64) (map[int64]store.LockStats, error)

	// Members, stats and broadcasts.
	UserStats(ctx context.Context) (store.UserStats, error)
	Users(ctx context.Context, query string, filter store.UserFilter, limit, offset int) ([]store.User, int, error)
	User(ctx context.Context, telegramID int64) (store.User, error)
	BanUser(ctx context.Context, telegramID, by int64, reason string) error
	UnbanUser(ctx context.Context, telegramID int64) error
	MarkBlocked(ctx context.Context, telegramID int64) error
	PendingCounts(ctx context.Context) (store.PendingCounts, error)
	DeliveryStats(ctx context.Context) (store.DeliveryStats, error)
	DeliveriesByDay(ctx context.Context, days int) ([]store.DayCount, error)
	TopCodes(ctx context.Context, days, limit int) ([]store.CodeCount, error)
	CodeStats(ctx context.Context) (store.CodeStats, error)
	Broadcasts(ctx context.Context, limit int) ([]store.Broadcast, error)
	CreateBroadcast(ctx context.Context, b store.Broadcast) (store.Broadcast, error)
	CancelBroadcast(ctx context.Context, id int64) error
}

// Sponsored is what the settings page shows about slots.
type Sponsored interface {
	Offered() int
	SetOffered(n int) error
	Sold() []sponsor.Slot

	// Platform is the platform's own seats on this bot (UP-11): shown as
	// locked rows in the code editor, never removable there.
	Platform() []sponsor.PlatformSlot
	Free() bool
}

// Messenger sends one message to one user, as the bot.
type Messenger interface {
	SendMessage(ctx context.Context, chatID int64, text string, keyboard *tg.InlineKeyboardMarkup) (tg.Message, error)
}

// Dependency is something the status page pings.
type Dependency struct {
	Name  string
	Check func(ctx context.Context) error
}

// Options is what New needs.
type Options struct {
	Store    Store
	Sponsor  Sponsored
	Key      ed25519.PublicKey // nil: refuse every request
	Instance string

	// TokenFingerprint marks items uploaded with the current token (UP-05).
	TokenFingerprint string

	// BotUsername is shown in the panel's header: people know their bot by
	// its @name, not by the instance id.
	BotUsername string

	// Messenger sends direct messages; nil disables that endpoint.
	Messenger Messenger

	// Status is the bot's heartbeat reader; nil means the page says so.
	Status *status.Collector

	// Deps are pinged by the status page.
	Deps []Dependency

	// Ext carries dependencies a lane needs beyond the store, by key, read
	// with ext[T](h, key). The host (cmd/uploaderd) fills it.
	Ext map[string]any

	// Texts is the bot's own copy of its words, so that a save is seen at
	// once; nil makes one over Store.
	Texts *botcopy.Copy
	// Emoji keeps the custom emoji admins send; nil: it keeps none.
	Emoji *emojilib.Library

	Now func() time.Time
	Log *slog.Logger
}

// Handler serves the API and the app.
type Handler struct {
	store    Store
	sp       Sponsored
	key      ed25519.PublicKey
	instance string
	fp       string
	username string
	msg      Messenger
	status   *status.Collector
	deps     []Dependency
	now      func() time.Time
	log      *slog.Logger
	mux      *http.ServeMux
	static   *spa.Handler
	ext      map[string]any
	texts    *botcopy.Copy
	emoji    *emojilib.Library
}

// New builds the handler. A nil key is allowed — the handler then refuses
// every request, which is the correct behaviour for a product that was not
// given the means to tell the hub from anyone else.
func New(o Options) (*Handler, error) {
	s, sp, key, instance, tokenFingerprint, now, log := o.Store, o.Sponsor, o.Key, o.Instance, o.TokenFingerprint, o.Now, o.Log
	if s == nil || sp == nil || instance == "" {
		return nil, fmt.Errorf("web: store, sponsor client and instance are required")
	}
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		return nil, fmt.Errorf("web: embedded app: %w", err)
	}
	static, err := spa.New(sub)
	if err != nil {
		return nil, fmt.Errorf("web: %w", err)
	}
	h := &Handler{store: s, sp: sp, key: key, instance: instance, fp: tokenFingerprint, now: now, log: log,
		mux: http.NewServeMux(), static: static, ext: o.Ext, texts: o.Texts, emoji: o.Emoji, msg: o.Messenger, status: o.Status, deps: o.Deps, username: strings.TrimPrefix(o.BotUsername, "@")}

	h.mux.HandleFunc("GET /api/me", h.me)
	h.mux.HandleFunc("GET /api/codes", h.listCodes)
	h.mux.HandleFunc("GET /api/codes/{slug}", h.getCode)
	h.mux.HandleFunc("PUT /api/codes/{slug}", h.putCode)
	h.mux.HandleFunc("DELETE /api/codes/{slug}", h.deleteCode)
	h.mux.HandleFunc("GET /api/settings", h.getSettings)
	h.mux.HandleFunc("PUT /api/settings", h.putSettings)
	h.mux.HandleFunc("GET /api/admins", h.listAdmins)
	h.mux.HandleFunc("PUT /api/admins/{id}", h.putAdmin)
	h.mux.HandleFunc("DELETE /api/admins/{id}", h.deleteAdmin)
	h.mux.HandleFunc("GET /api/stats", h.stats)
	h.mux.HandleFunc("GET /api/users", h.users)
	h.mux.HandleFunc("GET /api/users/{id}", h.getUser)
	h.mux.HandleFunc("POST /api/users/{id}/ban", h.banUser)
	h.mux.HandleFunc("POST /api/users/{id}/unban", h.unbanUser)
	h.mux.HandleFunc("POST /api/users/{id}/message", h.messageUser)
	h.mux.HandleFunc("GET /api/status", h.getStatus)
	h.mux.HandleFunc("GET /api/status/ws", h.streamStatus)
	h.mux.HandleFunc("POST /api/status/pause", h.pause)
	h.broadcastRoutes(h.mux)
	for _, register := range registrars {
		register(h, h.mux)
	}
	h.mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { fail(w, http.StatusNotFound, "no such endpoint") })
	h.mux.Handle("/", static)
	return h, nil
}

// ── identity ───────────────────────────────────────────────────────────────

type ctxKey int

const keyAdmin ctxKey = iota

// ServeHTTP verifies the hub's token, resolves the admin, and dispatches.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id, err := panelv1.Verify(h.key, r.Header.Get(panelv1.HeaderIdentity), h.instance, h.now())
	if err != nil {
		// Not "who are you" — there is no login here to send them to. A
		// request without a valid token did not come through the hub.
		h.log.Info("refused", "path", r.URL.Path, "err", err)
		fail(w, http.StatusForbidden, "forbidden")
		return
	}
	a, err := h.store.Admin(r.Context(), id.TelegramID)
	if err != nil {
		// A real person, vouched for by the hub, who is not an admin of this
		// bot. The hub lists only bots a person administers, so reaching here
		// means the listing and the bot disagree; say so plainly.
		fail(w, http.StatusForbidden, "you are not an admin of this bot")
		return
	}
	ctx := withLang(context.WithValue(r.Context(), keyAdmin, a), r)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		// Whatever this request changes is audited as this admin's, by the store.
		ctx = store.WithActor(ctx, id.TelegramID, "web "+r.Method+" "+r.URL.Path)
	}
	if h.routeOff(r) {
		fail(w, http.StatusConflict, featureOffMessage)
		return
	}
	h.mux.ServeHTTP(w, r.WithContext(ctx))
}

func adminOf(r *http.Request) admin.Admin {
	a, _ := r.Context().Value(keyAdmin).(admin.Admin)
	return a
}

// require answers 403 unless the admin holds the permission. Every request
// that changes something goes through it.
func (h *Handler) require(w http.ResponseWriter, r *http.Request, p admin.Permission) bool {
	if !adminOf(r).Can(p) {
		fail(w, http.StatusForbidden, "you do not have permission for this")
		return false
	}
	return true
}

// ── wire shapes ────────────────────────────────────────────────────────────
//
// These are the API's contract with web/src/api.ts. A field added here is a
// field added there; neither side reads the other's internals.

type permsView struct {
	Codes     bool `json:"codes"`
	Settings  bool `json:"settings"`
	Admins    bool `json:"admins"`
	Users     bool `json:"users"`
	Broadcast bool `json:"broadcast"`
	Stats     bool `json:"stats"`
}

func viewPerms(p admin.Perms) permsView {
	return permsView{Codes: p.ManageCodes, Settings: p.ManageSettings, Admins: p.ManageAdmins, Users: p.ManageUsers, Broadcast: p.Broadcast, Stats: p.ViewStats}
}

func (p permsView) perms() admin.Perms {
	return admin.Perms{ManageCodes: p.Codes, ManageSettings: p.Settings, ManageAdmins: p.Admins, ManageUsers: p.Users, Broadcast: p.Broadcast, ViewStats: p.Stats}
}

type adminView struct {
	TelegramID int64     `json:"telegram_id"`
	Owner      bool      `json:"owner"`
	Perms      permsView `json:"perms"`
}

func viewAdmin(a admin.Admin) adminView {
	p := a.Perms
	if a.IsOwner {
		p = admin.All()
	}
	return adminView{TelegramID: a.TelegramID, Owner: a.IsOwner, Perms: viewPerms(p)}
}

type meView struct {
	adminView
	Instance    string `json:"instance"`
	BotUsername string `json:"bot_username"`
	// BankSMS puts the bank SMS page in the menu.
	BankSMS bool `json:"bank_sms"`
}

type lockView struct {
	ChatID int64      `json:"chat_id"`
	Title  string     `json:"title"`
	URL    string     `json:"url"`
	Stats  *lockStats `json:"stats,omitempty"`
}

// lockStats is how a lock performed: people sent to the chat, people who
// joined, people still there (and so, by subtraction, who left).
type lockStats struct {
	Sent   int `json:"sent"`
	Joined int `json:"joined"`
	Inside int `json:"inside"`
	Left   int `json:"left"`
}

func lockStatsView(m map[int64]store.LockStats, chat int64) *lockStats {
	st, ok := m[chat]
	if !ok {
		return &lockStats{}
	}
	return &lockStats{Sent: st.Sent, Joined: st.Joined, Inside: st.Inside, Left: st.Left()}
}

// platformView is one of the platform's seats as the editor shows it: a
// row that is there whether or not a sponsor has been placed in it yet.
type platformView struct {
	ChatID   int64      `json:"chat_id,omitempty"`
	Title    string     `json:"title"`
	URL      string     `json:"url,omitempty"`
	Main     bool       `json:"main"`
	Reserved bool       `json:"reserved"`
	Offered  bool       `json:"offered"` // the renter's own seat, granted in settings
	Stats    *lockStats `json:"stats,omitempty"`
}

func (h *Handler) platformViews(ctx context.Context) []platformView {
	seats := h.sp.Platform()
	chats := make([]int64, 0, len(seats))
	for _, s := range seats {
		if s.ChatID != 0 {
			chats = append(chats, s.ChatID)
		}
	}
	stats, err := h.store.LockStatsFor(ctx, chats)
	if err != nil {
		h.log.Warn("lock stats", "err", err)
	}
	out := make([]platformView, 0, len(seats))
	for _, s := range seats {
		v := platformView{ChatID: s.ChatID, Title: s.Title, URL: s.JoinURL, Main: s.Main, Reserved: s.Reserved, Offered: s.Offered}
		if s.ChatID != 0 && stats != nil {
			v.Stats = lockStatsView(stats, s.ChatID)
		}
		out = append(out, v)
	}
	return out
}

type itemView struct {
	Position int    `json:"position"`
	Kind     string `json:"kind"`
	Caption  string `json:"caption"`
	// Emoji are the custom emoji inside Caption.
	Emoji []emojiSpan `json:"emoji,omitempty"`
	Stale bool        `json:"stale"`
	// URL and ButtonText are a link item's address and button.
	URL        string `json:"url,omitempty"`
	ButtonText string `json:"button_text,omitempty"`
}

type codeView struct {
	Slug              string     `json:"slug"`
	Title             string     `json:"title"`
	Enabled           bool       `json:"enabled"`
	Items             int        `json:"items"`
	HasPassword       bool       `json:"has_password"`
	Limit             int        `json:"limit"`
	AutoDeleteMinutes int        `json:"auto_delete_minutes"`
	AutoDeleteSeconds int        `json:"auto_delete_seconds"`
	ExpiresAt         *time.Time `json:"expires_at"`
	Entitlement       string     `json:"entitlement"`
	LockCount         int        `json:"lock_count"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`

	// Detail only.
	Locks    []lockView     `json:"locks,omitempty"`
	Platform []platformView `json:"platform"`
	ItemList []itemView     `json:"item_list,omitempty"`
	Stale    bool           `json:"stale"`
	// NamedOnly: the code's own link is closed; only named links work.
	NamedOnly bool `json:"named_links_only"`
}

func viewCode(c code.Code) codeView {
	v := codeView{
		Slug: string(c.Slug), Title: c.Title, Enabled: c.Enabled, Items: len(c.Items),
		HasPassword: c.Gates.HasPassword(), Limit: c.Gates.MaxDownloadsPerUser,
		AutoDeleteMinutes: legacyDelayMinutes(int(c.Gates.AutoDeleteAfter / time.Second)),
		AutoDeleteSeconds: int(c.Gates.AutoDeleteAfter / time.Second),
		Entitlement:       c.Gates.Entitlement, LockCount: len(c.Gates.RequireMembership),
		CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
		Platform: []platformView{},
	}
	if !c.Gates.ExpiresAt.IsZero() {
		t := c.Gates.ExpiresAt
		v.ExpiresAt = &t
	}
	return v
}

type codeUpdate struct {
	Title             string     `json:"title"`
	Enabled           bool       `json:"enabled"`
	Limit             int        `json:"limit"`
	AutoDeleteMinutes *int       `json:"auto_delete_minutes"`
	AutoDeleteSeconds *int       `json:"auto_delete_seconds"`
	ExpiresAt         *time.Time `json:"expires_at"`
	Locks             []lockView `json:"locks"`

	// Password is write-only: the API never returns a hash, an absent or
	// empty field means "leave it as it is", and RemovePassword clears it.
	Password       string `json:"password"`
	RemovePassword bool   `json:"remove_password"`
}

type settingsView struct {
	Welcome    string           `json:"welcome"`
	Offered    int              `json:"offered"`
	MaxOffered int              `json:"max_offered"`
	Sold       []sponsorv1.Slot `json:"sold"`
	Platform   []platformView   `json:"platform"`
	Free       bool             `json:"free"`
}

type settingsUpdate struct {
	Welcome *string `json:"welcome"`
	Offered *int    `json:"offered"`
}

// ── handlers ───────────────────────────────────────────────────────────────

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	sms := false
	if svc, ok := ext[*payment.Service](h, ExtPayments); ok {
		sms = svc.DepositsInMenu(r.Context())
	}
	reply(w, http.StatusOK, meView{adminView: viewAdmin(adminOf(r)), Instance: h.instance, BotUsername: h.username, BankSMS: sms})
}

func (h *Handler) listCodes(w http.ResponseWriter, r *http.Request) {
	if pager, ok := storeAs[codePager](h); ok {
		h.listCodesPaged(w, r, pager) // codes_edit.go: server-side search and keyset paging
		return
	}
	codes, err := h.store.Codes(r.Context(), 200)
	if err != nil {
		h.log.Error("list codes", "err", err)
		fail(w, http.StatusInternalServerError, "could not load codes")
		return
	}
	out := make([]codeView, 0, len(codes))
	for _, c := range codes {
		out = append(out, viewCode(c))
	}
	reply(w, http.StatusOK, out)
}

func (h *Handler) loadCode(w http.ResponseWriter, r *http.Request) (code.Code, bool) {
	slug, err := code.ParseSlug(r.PathValue("slug"))
	if err != nil {
		fail(w, http.StatusNotFound, "no such code")
		return code.Code{}, false
	}
	c, err := h.store.CodeBySlug(r.Context(), slug)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			h.log.Error("read code", "slug", slug, "err", err)
		}
		fail(w, http.StatusNotFound, "no such code")
		return code.Code{}, false
	}
	return c, true
}

func (h *Handler) detail(ctx context.Context, c code.Code) codeView {
	v := viewCode(c)
	v.NamedOnly = h.namedOnly(ctx, c.ID)
	v.Locks = make([]lockView, 0, len(c.Gates.RequireMembership))
	stats, err := h.store.LockStatsFor(ctx, c.Gates.RequireMembership)
	if err != nil {
		h.log.Warn("lock stats", "err", err)
	}
	for _, chat := range c.Gates.RequireMembership {
		l := lockView{ChatID: chat}
		if raw, _ := h.store.Setting(ctx, lockKey(chat)); raw != "" {
			l.Title, l.URL, _ = strings.Cut(raw, "\n")
		}
		if stats != nil {
			l.Stats = lockStatsView(stats, chat)
		}
		v.Locks = append(v.Locks, l)
	}
	v.Platform = h.platformViews(ctx)
	v.ItemList = make([]itemView, 0, len(c.Items))
	for _, it := range c.Items {
		stale := !it.HoldsNoToken() && it.TokenFingerprint != h.fp && !it.Storage.IsSet() // a storage copy delivers it (Lane G)
		v.Stale = v.Stale || stale
		v.ItemList = append(v.ItemList, itemView{Position: it.Position, Kind: string(it.Kind), Caption: it.Caption, Emoji: captionEmoji(it.CaptionEntities), Stale: stale, URL: it.Link.URL, ButtonText: it.Link.Text})
	}
	return v
}

func lockKey(chat int64) string { return fmt.Sprintf("lock.%d", chat) }

func (h *Handler) getCode(w http.ResponseWriter, r *http.Request) {
	c, ok := h.loadCode(w, r)
	if !ok {
		return
	}
	reply(w, http.StatusOK, h.detail(r.Context(), c))
}

// putCode applies one edit. The body carries the code's whole editable state,
// so a client never has to know what changed; the password is the one
// exception, because the current state is a hash the client must not see.
func (h *Handler) putCode(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageCodes) {
		return
	}
	c, ok := h.loadCode(w, r)
	if !ok {
		return
	}
	var u codeUpdate
	if !decode(w, r, &u) {
		return
	}

	before := c.Gates
	c.Title = strings.TrimSpace(u.Title)
	c.Enabled = u.Enabled
	c.Gates.MaxDownloadsPerUser = u.Limit
	seconds, valid := readDelaySeconds(u.AutoDeleteSeconds, u.AutoDeleteMinutes, int(c.Gates.AutoDeleteAfter/time.Second))
	if !valid {
		fail(w, http.StatusBadRequest, "auto-delete must be between 0 and 172800 seconds")
		return
	}
	c.Gates.AutoDeleteAfter = time.Duration(seconds) * time.Second
	c.Gates.ExpiresAt = time.Time{}
	if u.ExpiresAt != nil {
		c.Gates.ExpiresAt = u.ExpiresAt.UTC()
	}

	capped := u.Limit != before.MaxDownloadsPerUser && u.Limit != 0
	expiring := !c.Gates.ExpiresAt.IsZero() && !c.Gates.ExpiresAt.Equal(before.ExpiresAt)
	if h.refuseOff(w, r, switches.CodeLimits, capped || expiring) ||
		h.refuseOff(w, r, switches.Password, !u.RemovePassword && strings.TrimSpace(u.Password) != "") {
		return
	}

	chats := make([]int64, 0, len(u.Locks))
	for _, l := range u.Locks {
		if l.ChatID == 0 {
			fail(w, http.StatusBadRequest, "a lock needs a chat id")
			return
		}
		chats = append(chats, l.ChatID)
		if l.URL != "" && !strings.HasPrefix(l.URL, "https://t.me/") && !strings.HasPrefix(l.URL, "tg://") {
			fail(w, http.StatusBadRequest, "a join link must start with https://t.me/ or tg://")
			return
		}
		if l.URL != "" || l.Title != "" {
			if err := h.store.SetSetting(r.Context(), lockKey(l.ChatID), strings.TrimSpace(l.Title)+"\n"+l.URL); err != nil {
				h.log.Error("save lock", "chat", l.ChatID, "err", err)
				fail(w, http.StatusInternalServerError, "could not save")
				return
			}
		}
	}
	if !h.verifyNewLocks(w, r, c.Gates.RequireMembership, chats) {
		return
	}
	c.Gates.RequireMembership = chats

	switch {
	case u.RemovePassword:
		c.Gates.PasswordHash = nil
	case strings.TrimSpace(u.Password) != "":
		hash, err := gate.HashPassword(u.Password)
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		c.Gates.PasswordHash = hash
	}

	if err := c.Validate(); err != nil {
		fail(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "code: "))
		return
	}
	c.UpdatedAt = h.now()
	if err := h.store.SaveCode(r.Context(), c); err != nil {
		h.log.Error("save code", "slug", c.Slug, "err", err)
		fail(w, http.StatusInternalServerError, "could not save")
		return
	}
	reply(w, http.StatusOK, h.detail(r.Context(), c))
}

func (h *Handler) deleteCode(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageCodes) {
		return
	}
	c, ok := h.loadCode(w, r)
	if !ok {
		return
	}
	if err := h.store.DeleteCode(r.Context(), c.ID); err != nil {
		h.log.Error("delete code", "slug", c.Slug, "err", err)
		fail(w, http.StatusInternalServerError, "could not delete")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) getSettings(w http.ResponseWriter, r *http.Request) {
	welcome, _ := h.store.Setting(r.Context(), "welcome")
	sold := h.sp.Sold()
	if sold == nil {
		sold = []sponsorv1.Slot{}
	}
	reply(w, http.StatusOK, settingsView{Welcome: welcome, Offered: h.sp.Offered(), MaxOffered: sponsorv1.MaxOfferedSlots, Sold: sold, Platform: h.platformViews(r.Context()), Free: h.sp.Free()})
}

func (h *Handler) putSettings(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageSettings) {
		return
	}
	var u settingsUpdate
	if !decode(w, r, &u) {
		return
	}
	if u.Welcome != nil {
		if err := h.store.SetSetting(r.Context(), "welcome", strings.TrimSpace(*u.Welcome)); err != nil {
			h.log.Error("save welcome", "err", err)
			fail(w, http.StatusInternalServerError, "could not save")
			return
		}
	}
	if u.Offered != nil {
		if err := h.sp.SetOffered(*u.Offered); err != nil {
			fail(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "sponsor: "))
			return
		}
		if err := h.store.SetSetting(r.Context(), sponsor.SettingOffered, strconv.Itoa(*u.Offered)); err != nil {
			h.log.Error("save offered", "err", err)
			fail(w, http.StatusInternalServerError, "could not save")
			return
		}
	}
	h.getSettings(w, r)
}

func (h *Handler) listAdmins(w http.ResponseWriter, r *http.Request) {
	all, err := h.store.Admins(r.Context())
	if err != nil {
		h.log.Error("list admins", "err", err)
		fail(w, http.StatusInternalServerError, "could not load admins")
		return
	}
	out := make([]adminView, 0, len(all))
	for _, a := range all {
		out = append(out, viewAdmin(a))
	}
	reply(w, http.StatusOK, out)
}

func adminID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		fail(w, http.StatusBadRequest, "telegram id must be a number")
		return 0, false
	}
	return id, true
}

func (h *Handler) putAdmin(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageAdmins) {
		return
	}
	id, ok := adminID(w, r)
	if !ok {
		return
	}
	var body struct {
		Perms permsView `json:"perms"`
	}
	if !decode(w, r, &body) {
		return
	}
	perms := body.Perms.perms()
	perms.ViewStats = true
	granter := adminOf(r)
	if !admin.MayGrant(granter, perms) {
		fail(w, http.StatusForbidden, "you cannot grant permissions you do not hold")
		return
	}
	if err := h.store.SaveAdmin(r.Context(), admin.Admin{TelegramID: id, Perms: perms}, granter.TelegramID); err != nil {
		h.log.Error("save admin", "id", id, "err", err)
		fail(w, http.StatusInternalServerError, "could not save")
		return
	}
	h.listAdmins(w, r)
}

func (h *Handler) deleteAdmin(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageAdmins) {
		return
	}
	id, ok := adminID(w, r)
	if !ok {
		return
	}
	if err := h.store.RemoveAdmin(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fail(w, http.StatusBadRequest, "no such admin (the owner cannot be removed)")
			return
		}
		h.log.Error("remove admin", "id", id, "err", err)
		fail(w, http.StatusInternalServerError, "could not remove")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── json ───────────────────────────────────────────────────────────────────

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]string{"error": msg})
}

// decode reads a JSON body strictly: unknown fields are an error, because a
// client sending a field this server does not know is a client that believes
// it changed something it did not.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "bad request body: "+err.Error())
		return false
	}
	return true
}
