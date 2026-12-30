// Package webapp is the HTTP side of the customer's web app (a Telegram Mini
// App) on the bot's public address: the static files and /app/api. It decides
// nothing about selling; sales, delivery, the store and the bot's own forced
// join do. See products/vpn/webapp/API.md.
package webapp

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/miniapp"
	"github.com/mrjvadi/products/kit/ratelimit"
	"github.com/mrjvadi/products/kit/wallet"
	"github.com/mrjvadi/products/vpn/internal/bot"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/delivery"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/switches"
)

//go:embed all:dist
var embedded embed.FS

// Prefix is where the app lives.
const Prefix = bot.AppPath

// Store is what the app reads and writes; *store.Store implements it.
type Store interface {
	EnsureUser(ctx context.Context, id int64, username string) (store.User, bool, error)
	Seen(ctx context.Context, id int64) error
	SetFirstName(ctx context.Context, id int64, name string) error
	Settings(ctx context.Context) (map[string]string, error)
	Services(ctx context.Context, f store.ServiceFilter) ([]store.Service, error)
	Panel(ctx context.Context, id int) (store.Panel, error)
	Order(ctx context.Context, id int64) (store.Order, error)
	Orders(ctx context.Context, f store.OrderFilter) ([]store.Order, error)
	CancelOrder(ctx context.Context, id, user int64) error
	Payment(ctx context.Context, id int64) (store.Payment, error)
	LatestPayments(ctx context.Context, user int64, orders []int64) (map[int64]store.Payment, error)
	WalletBalance(ctx context.Context, user int64, currency string) (int64, error)
	WalletBalances(ctx context.Context, user int64) (map[string]int64, error)
	WalletLedger(ctx context.Context, user int64, currency string, before int64, limit int) ([]wallet.Row, error)
}

// Bot is what the app shares with the chat; *bot.Bot implements it.
type Bot interface {
	About(ctx context.Context, user int64) context.Context
	Locked(ctx context.Context, user int64, purchase bool) ([]bot.Join, bool, error)
	ReceiptReceived(ctx context.Context, user int64, p store.Payment)
}

// Files uploads a receipt into the customer's own chat.
type Files interface {
	SendPhoto(ctx context.Context, chat int64, name string, data []byte, caption string, kb *tg.InlineKeyboardMarkup) (tg.Message, error)
	SendDocument(ctx context.Context, chat int64, name string, data []byte, caption string) (tg.Message, error)
}

// Invoices makes the Stars invoice the app opens.
type Invoices interface {
	CreateInvoiceLink(ctx context.Context, title, description, payload string, stars int64) (string, error)
}

// Options are what New needs; Now and Log may be nil.
type Options struct {
	Store    Store
	Sales    *sales.Sales
	Links    *delivery.Resolver
	Bot      Bot
	Words    *botcopy.Copy
	Files    Files
	Invoices Invoices
	// On reads an owner's switch.
	On func(ctx context.Context, key string) bool
	// Language is the bot's own language, for what is said before sign-in.
	Language func(ctx context.Context) string
	// BotToken checks Telegram's launch data and signs the sessions.
	BotToken, Username, Title string
	Now                       func() time.Time
	Log                       *slog.Logger
}

type app struct {
	Options
	sessions *miniapp.Sessions
	guard    miniapp.Guard
	// receipts and orders are limited beyond the guard: they cost more.
	uploads, newOrders, trials *ratelimit.Limiter
	reading                    chan struct{}
}

// Limits: requests per second and burst.
const (
	addressRate, addressBurst = 20, 60
	userRate, userBurst       = 5, 30
	uploadRate, uploadBurst   = 0.05, 5
	orderRate, orderBurst     = 0.2, 10
	trialRate, trialBurst     = 0.02, 3
	limiterKeys               = 20000
	// uploadsAtOnce bounds the memory receipts take.
	uploadsAtOnce = 4
)

// complete refuses a missing dependency and fills what may be left out.
func (o *Options) complete() error {
	if o.Store == nil || o.Sales == nil || o.Links == nil || o.Bot == nil || o.Words == nil || o.Files == nil ||
		o.Invoices == nil || o.On == nil || o.Language == nil {
		return errors.New("webapp: every dependency is required")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return nil
}

// New serves the app below Prefix. While the owner's switch is off every
// request is a 404.
func New(o Options) (http.Handler, error) {
	if err := o.complete(); err != nil {
		return nil, err
	}
	sessions, err := miniapp.NewSessions(o.BotToken, o.Now)
	if err != nil {
		return nil, err
	}
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		return nil, err
	}
	static, err := miniapp.Static(dist, Prefix, o.Username)
	if err != nil {
		return nil, err
	}
	limit := func(rate float64, burst int) *ratelimit.Limiter {
		return ratelimit.New(rate, burst, limiterKeys, o.Now)
	}
	a := &app{Options: o, sessions: sessions, uploads: limit(uploadRate, uploadBurst),
		newOrders: limit(orderRate, orderBurst), trials: limit(trialRate, trialBurst), reading: make(chan struct{}, uploadsAtOnce)}
	a.guard = miniapp.Guard{Sessions: sessions, Address: limit(addressRate, addressBurst), User: limit(userRate, userBurst),
		Refuse: a.refuse}
	return a.whileOn(a.routes(static)), nil
}

func (a *app) routes(static http.Handler) *http.ServeMux {
	m := http.NewServeMux()
	m.Handle(Prefix, static)
	const api = Prefix + "api/"
	m.HandleFunc("POST "+api+"session", a.guard.Anonymous(a.session))
	for pattern, h := range map[string]func(*call){
		"GET home": a.home, "GET services": a.services, "GET services/{id}": a.service,
		"GET services/{id}/connect": a.connect, "GET catalog": a.catalog,
		"GET orders": a.orders, "GET orders/{id}": a.order, "POST orders": a.createOrder,
		"POST orders/{id}/code": a.applyCode, "POST orders/{id}/pay": a.pay, "POST orders/{id}/cancel": a.cancel,
		"POST payments/{id}/receipt": a.receipt,
		"POST payments/{id}/check":   a.check, "POST payments/{id}/hash": a.hash, "GET wallet": a.wallet, "POST trial": a.trial,
	} {
		method, path := cut(pattern)
		m.HandleFunc(method+" "+api+path, a.guard.Signed(a.signedIn(h)))
	}
	return m
}

// closed answers while the switch is off: the API with the code the page words
// itself, and a browser asking for the page with something it can read.
func (a *app) closed(c *call) {
	if strings.HasPrefix(c.r.URL.Path, Prefix+"api/") {
		a.fail(c, http.StatusNotFound, "off")
		return
	}
	c.w.Header().Set("Content-Type", "text/html; charset=utf-8")
	c.w.Header().Set("Cache-Control", "no-store")
	c.w.WriteHeader(http.StatusNotFound)
	_, _ = fmt.Fprintf(c.w, offPage, html.EscapeString(a.spoken(c.ctx)), html.EscapeString(a.message(c.ctx, "off")))
}

const offPage = `<!doctype html><html lang="%s" dir="auto"><meta charset="utf-8">` +
	`<meta name="viewport" content="width=device-width, initial-scale=1"><title>404</title><p>%s</p></html>`

// whileOn serves h only while the owner's switch is on.
func (a *app) whileOn(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		miniapp.SecurityHeaders(w.Header())
		if !a.On(r.Context(), switches.WebApp) {
			a.closed(a.anonymous(w, r))
			return
		}
		h.ServeHTTP(w, r)
	})
}
