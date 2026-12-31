// Package web is the VPN bot's panel API, served on the internal admin
// address for the hub to proxy (panel/v1), plus the embedded app.
//
// Every request carries the hub's signed identity; what is decided here is
// the second question: is that Telegram user an admin of this bot, and with
// which permissions (the same admins table the bot reads). Panel secrets are
// write-only: no reply carries them (V7). Every mutation is audited (V9).
package web

import (
	"context"
	"crypto/ed25519"
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/kit/wallet"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/delivery"
	"github.com/mrjvadi/products/vpn/internal/legs"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

//go:embed dist
var dist embed.FS

// Store is what the API needs; *store.Store implements it.
type Store interface {
	Admin(ctx context.Context, id int64) (admin.Admin, error)
	Admins(ctx context.Context) ([]admin.Admin, error)
	growthStore
	opsStore
	ChangeAdmin(ctx context.Context, actorID, targetID int64, perms *admin.Perms) (admin.Admin, error)

	Panel(ctx context.Context, id int) (store.Panel, error)
	Panels(ctx context.Context) ([]store.Panel, error)
	CreatePanel(ctx context.Context, in store.PanelInput) (store.Panel, error)
	UpdatePanel(ctx context.Context, id int, in store.PanelPatch) (store.Panel, error)
	DeletePanel(ctx context.Context, id int) error
	PanelConfig(ctx context.Context, id int) (panel.Config, error)
	SetPanelCertPin(ctx context.Context, id int, fingerprint string) error
	configStore
	subStore
	ImportStock(ctx context.Context, panelID int, configs []string) (store.ImportResult, error)
	StockCounts(ctx context.Context, panelID int) (store.StockCounts, error)

	Location(ctx context.Context, id int) (store.Location, error)
	Locations(ctx context.Context) ([]store.Location, error)
	CreateLocation(ctx context.Context, in store.LocationInput) (store.Location, error)
	UpdateLocation(ctx context.Context, id int, in store.LocationInput) (store.Location, error)
	DeleteLocation(ctx context.Context, id int) error

	Categories(ctx context.Context) ([]store.Category, error)
	CreateCategory(ctx context.Context, in store.CategoryInput) (store.Category, error)
	UpdateCategory(ctx context.Context, id int, in store.CategoryInput) (store.Category, error)
	DeleteCategory(ctx context.Context, id int) error

	Products(ctx context.Context) ([]store.Product, error)
	CreateProduct(ctx context.Context, in store.ProductInput) (store.Product, error)
	UpdateProduct(ctx context.Context, id int, in store.ProductInput) (store.Product, error)
	DeleteProduct(ctx context.Context, id int) error

	Users(ctx context.Context, query string, before time.Time, limit int) ([]store.User, error)
	User(ctx context.Context, id int64) (store.User, error)
	SetBlocked(ctx context.Context, id int64, blocked bool) error
	WalletBalances(ctx context.Context, user int64) (map[string]int64, error)
	WalletLedger(ctx context.Context, user int64, currency string, before int64, limit int) ([]wallet.Row, error)
	AdjustWallet(ctx context.Context, user int64, currency string, delta, by int64, note string) (ledgerID, after int64, err error)
	Services(ctx context.Context, f store.ServiceFilter) ([]store.Service, error)
	Service(ctx context.Context, id int64) (store.Service, error)
	ServiceByRemote(ctx context.Context, panelID int, username string) (store.Service, error)
	FindServices(ctx context.Context, q store.ServiceQuery) ([]store.Service, int, error)
	ServicesMatching(ctx context.Context, q store.ServiceQuery) ([]store.Service, bool, error)
	ServicesByID(ctx context.Context, ids []int64) ([]store.Service, error)
	ServiceCounts(ctx context.Context, now time.Time) (map[string]int, error)
	ApplyServiceChange(ctx context.Context, id int64, ch store.ServiceChange) error
	SetServiceNote(ctx context.Context, id int64, note string) error
	SetServiceDeviceLimit(ctx context.Context, id int64, limit int) error
	RecordRevoked(ctx context.Context, id int64, subURL string, at time.Time) error
	ClaimAction(ctx context.Context, key string, serviceID int64, action string, actor int64) (bool, error)
	ReleaseAction(ctx context.Context, key string, serviceID int64) error
	AuditFor(ctx context.Context, service, user int64, limit int) ([]store.AuditEntry, error)
	CreateService(ctx context.Context, in store.NewService) (store.Service, bool, error)
	EnsureUser(ctx context.Context, id int64, username string) (store.User, bool, error)
	Product(ctx context.Context, id int) (store.Product, error)
	ServiceStats(ctx context.Context) (map[string]int, error)
	SalesSince(ctx context.Context, since time.Time) (map[string]int64, error)
	WalletHeld(ctx context.Context) (map[string]int64, error)
	Orders(ctx context.Context, f store.OrderFilter) ([]store.Order, error)
	Payments(ctx context.Context, f store.PaymentFilter) ([]store.Payment, error)
	Payment(ctx context.Context, id int64) (store.Payment, error)
	PendingReceipts(ctx context.Context) (int, error)

	SubToken(ctx context.Context, id int64) (string, error)
	RotateSubToken(ctx context.Context, id int64) (string, error)
	SubPage(ctx context.Context) (store.SubPage, error)
	SaveSubPage(ctx context.Context, p store.SubPage, keepLogo bool) error

	Settings(ctx context.Context) (map[string]string, error)
	SetSetting(ctx context.Context, key, value string) error
	Audit(ctx context.Context, actor int64, action, target string, detail map[string]any) error
	AuditLog(ctx context.Context, limit int) ([]store.AuditEntry, error)
}

// Dependency is something the status endpoint pings.
type Dependency = panelapi.Dependency

// Options is what New needs.
type Options struct {
	Store       Store
	Key         ed25519.PublicKey // nil: refuse every request
	Instance    string
	BotUsername string
	Status      *status.Collector
	// Sales decides payments (approve, reject); nil leaves the decision routes off.
	Sales Sales
	// Receipts fetches a receipt photo from Telegram; nil leaves that route off.
	Receipts ReceiptSource
	// Open builds the driver of a stored panel; nil leaves every action that
	// talks to a panel off (the list and notes still work).
	Open Opener
	// Words are the bot's texts, edited on the texts page; nil: built over the
	// store.
	Words *botcopy.Copy
	// Lang is the bot's language, shared with the bot; nil: one over Store.
	Lang *kitlang.Bot
	// Notify tells a customer something through the bot; nil leaves «message» off.
	Notify Notifier
	// Broadcasts sends a message to many customers; nil leaves it off.
	Broadcasts Announcer
	// Grant makes a service for a customer without a sale; nil leaves it off.
	Grant Granter
	// PublicURL is the instance's canonical public address (PRODUCT_PUBLIC_URL);
	// PageOn says the public subscription page is served. Either missing and
	// the panel offers the designer but shows no links.
	PublicURL string
	PageOn    bool
	// PageSwitch is the owner's switch of the page; nil means on.
	PageSwitch func(ctx context.Context) bool
	Deps       []Dependency
	// Backup makes the encrypted backup file; nil leaves the download off.
	Backup Archiver
	// Monitor answers the live status of the panels; nil leaves it off.
	Monitor Monitor
	// ForceJoin serves the forced-join channels; nil leaves the page off.
	ForceJoin *ForceJoin
	// Keeper keeps the accounts of services with a sub; nil: subs are only edited.
	Keeper *legs.Keeper
	// Exit is the outgoing server panels are reached through; nil or off: direct.
	Exit Exit
	// Alert tells the bot's admins something; nil tells nobody.
	Alert func(ctx context.Context, say func(context.Context) string)
	// APIOn says /api/v1 is served on the public address.
	APIOn bool
	Now   func() time.Time
	Log   *slog.Logger
}

// Handler serves the API and the app.
type Handler struct {
	Options
	http.Handler
	patterns []string
	links    *delivery.Resolver // what a customer connects with
}

// New builds the handler.
func New(o Options) (*Handler, error) {
	if o.Store == nil || o.Instance == "" {
		return nil, errors.New("web: store and instance are required")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	h := &Handler{Options: o, links: &delivery.Resolver{Tokens: o.Store, PinStore: o.Store.SetPanelCertPin, PageOn: o.PageOn, PageSwitch: o.PageSwitch, PublicURL: o.PublicURL, Open: o.Open,
		Hosts: o.Store, Now: o.Now}}
	if o.Keeper != nil {
		h.links.Subs = o.Keeper
	}
	if h.Lang == nil {
		speech, err := botcopy.NewLang(context.Background(), o.Store, kitlang.BotOptions{Log: o.Log, Now: o.Now})
		if err != nil {
			return nil, fmt.Errorf("web: language: %w", err)
		}
		h.Lang = speech
	}
	if h.Words == nil {
		words, err := botcopy.New(o.Store, botcopy.Options{Log: o.Log, Now: o.Now, Lang: h.Lang})
		if err != nil {
			return nil, fmt.Errorf("web: texts: %w", err)
		}
		h.Words = words
	}
	mux, err := panelapi.Mount(dist, "dist", func(m *http.ServeMux) { h.routes(recorder{m, &h.patterns}) })
	if err != nil {
		return nil, fmt.Errorf("web: %w", err)
	}
	h.Handler = inPanelLang(panelapi.Gate[admin.Admin]{Key: o.Key, Instance: o.Instance, Now: o.Now, Log: o.Log, Next: h.readOnlyGuard(mux),
		Resolve: o.Store.Admin})
	return h, nil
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

// me answers who is asking and what they may do.
func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	panelapi.Reply(w, http.StatusOK, struct {
		adminView
		Instance    string `json:"instance"`
		BotUsername string `json:"bot_username"`
		BotLang     string `json:"bot_lang"`
	}{viewAdmin(adminOf(r)), h.Instance, h.BotUsername, h.Lang.Code(r.Context())})
}
