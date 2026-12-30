// Package bot is the customer side of the VPN bot: /start, buying, «سرویس‌های
// من», the wallet, and the admin's approve/reject buttons for receipts. It
// renders and routes; sales decides. Updates of one chat are handled in
// order, different chats in parallel.
package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/forcejoin"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/paymsg"
	"github.com/mrjvadi/products/kit/wallet"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/delivery"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// AllowedUpdates is what the bot asks Telegram for; pre_checkout_query is
// needed for Stars (seen by the sniffer in kit/stars, not decoded by tg).
func AllowedUpdates() []string {
	return []string{"message", "callback_query", "pre_checkout_query"}
}

// Telegram is the part of the Bot API the bot uses.
type Telegram interface {
	GetUpdatesFor(ctx context.Context, offset int64, timeout time.Duration, allowed []string) ([]tg.Update, error)
	SendMessage(ctx context.Context, chatID int64, text string, kb *tg.InlineKeyboardMarkup) (tg.Message, error)
	EditMessageText(ctx context.Context, chatID, messageID int64, text string, kb *tg.InlineKeyboardMarkup) error
	EditMessageCaption(ctx context.Context, chatID, messageID int64, caption string, kb *tg.InlineKeyboardMarkup) error
	AnswerCallbackQuery(ctx context.Context, id, text string, alert bool) error
	SendFileOpts(ctx context.Context, chatID int64, kind, fileID, caption string, o tg.SendOpts) (tg.Message, error)
	SendPhoto(ctx context.Context, chat int64, name string, data []byte, caption string, kb *tg.InlineKeyboardMarkup) (tg.Message, error)
	SendInvoice(ctx context.Context, chatID int64, title, description, payload string, stars int64) error
}

// Store is what the screens read; *store.Store implements it.
type Store interface {
	EnsureUser(ctx context.Context, id int64, username string) (store.User, bool, error)
	Seen(ctx context.Context, id int64) error
	TakeBroadcastSource(ctx context.Context, admin, chat, message int64, preview string) (bool, error)
	EnsureInvitedUser(ctx context.Context, id int64, username string, inviter int64) (store.User, bool, error)
	ReferralCount(ctx context.Context, inviter int64) (int, error)
	ReferralEarned(ctx context.Context, inviter int64) (map[string]int64, error)
	Settings(ctx context.Context) (map[string]string, error)
	Admin(ctx context.Context, id int64) (admin.Admin, error)
	Admins(ctx context.Context) ([]admin.Admin, error)
	Service(ctx context.Context, id int64) (store.Service, error)
	Services(ctx context.Context, f store.ServiceFilter) ([]store.Service, error)
	Panel(ctx context.Context, id int) (store.Panel, error)
	Order(ctx context.Context, id int64) (store.Order, error)
	CancelOrder(ctx context.Context, id, user int64) error
	AwaitingProof(ctx context.Context, user int64, since time.Time) (store.Payment, error)
	PaymentCode(id int64) string
	DeclineProof(ctx context.Context, user int64) error
	AskProofAgain(ctx context.Context, user int64) error
	Payments(ctx context.Context, f store.PaymentFilter) ([]store.Payment, error)
	Payment(ctx context.Context, id int64) (store.Payment, error)
	WalletBalances(ctx context.Context, user int64) (map[string]int64, error)
	WalletBalance(ctx context.Context, user int64, currency string) (int64, error)
	WalletLedger(ctx context.Context, user int64, currency string, before int64, limit int) ([]wallet.Row, error)
	RecordPaymentMessage(ctx context.Context, paymentID int64, m paymsg.Message) error
	PaymentMessages(ctx context.Context, paymentID int64) ([]paymsg.Message, error)
	SetFirstName(ctx context.Context, id int64, name string) error
	Greeting(ctx context.Context, id int64) (firstName, username string, err error)
}

// Config is what the bot needs besides its dependencies.
type Config struct {
	Username string // the bot's @name without @
	// Flows keeps the half-finished «how much?» questions; nil = in memory.
	Flows botkit.Store
	// Links decides what a customer connects with; nil: no page of our own
	// and no panel is asked beyond what a sale already said.
	Links *delivery.Resolver
	// Words are the bot's texts; nil: built over the store.
	Words *botcopy.Copy
	// ForceJoin is the channels to join first; nil: no lock.
	ForceJoin *ForceJoin
	// Lang is the bot's language, shared with the panel; nil: one over Store's
	// settings.
	Lang *kitlang.Bot
	// Users keeps what each customer chose; nil: nobody chooses.
	Users kitlang.Users
	// Features are the owner's switches; nil: those of languages are off.
	Features *features.Service
	// WebApp is the address of the customer web app, "" while it is not
	// offered; nil: there is none.
	WebApp func(ctx context.Context) string
	// Menu sets the chat menu button to the web app; nil: it is left alone.
	Menu MenuSetter
}

// Bot is one running VPN bot.
type Bot struct {
	tg      Telegram
	st      Store
	sales   *sales.Sales
	flows   *botkit.States
	proofs  *botkit.States // pictures asked about; a button press keeps them
	albums  paymsg.Albums
	wall    *forcejoin.Engine
	pending forcejoin.Pending
	cfg     Config
	links   *delivery.Resolver
	words   *botcopy.Copy
	now     func() time.Time
	log     *slog.Logger
	shards  [64]sync.Mutex
	sem     chan struct{}
	noLink  sync.Map // panel id → when its admins were last told
	// noConfigs holds the services whose last delivery had nothing to connect
	// with, so their card promises no configs.
	noConfigs sync.Map
}

// New wires a bot; now and log may be nil.
func New(t Telegram, st Store, s *sales.Sales, cfg Config, now func() time.Time, log *slog.Logger) (*Bot, error) {
	if t == nil || st == nil || s == nil {
		return nil, errors.New("bot: telegram, store and sales are required")
	}
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	if cfg.Flows == nil {
		cfg.Flows = botkit.NewMemStore(now)
	}
	if cfg.Links == nil {
		cfg.Links = &delivery.Resolver{}
	}
	cfg.Username = strings.TrimPrefix(cfg.Username, "@")
	if cfg.Lang == nil {
		speech, err := botcopy.NewLang(context.Background(), botcopy.ReadOnly(st), kitlang.BotOptions{Log: log, Now: now})
		if err != nil {
			return nil, fmt.Errorf("bot: language: %w", err)
		}
		cfg.Lang = speech
	}
	if cfg.Words == nil {
		words, err := botcopy.New(st, botcopy.Options{Log: log, Now: now, Lang: cfg.Lang})
		if err != nil {
			return nil, fmt.Errorf("bot: texts: %w", err)
		}
		cfg.Words = words
	}
	b := &Bot{tg: t, st: st, sales: s, flows: botkit.NewStates(cfg.Flows, "vpn", 15*time.Minute), cfg: cfg,
		proofs: botkit.NewStates(cfg.Flows, "vpn_proof", paymsg.ProofTTL), links: cfg.Links, words: cfg.Words, now: now, log: log,
		sem: make(chan struct{}, 32)}
	wall, err := b.newWall(cfg.ForceJoin)
	if err != nil {
		return nil, fmt.Errorf("bot: forced join: %w", err)
	}
	b.wall = wall
	return b, nil
}

// Run polls until ctx ends.
func (b *Bot) Run(ctx context.Context) {
	var offset int64
	var wg sync.WaitGroup
	defer wg.Wait()
	for ctx.Err() == nil {
		updates, err := b.tg.GetUpdatesFor(ctx, offset, 30*time.Second, AllowedUpdates())
		if err != nil {
			b.pollFailed(ctx, err)
			continue
		}
		for _, u := range updates {
			offset = u.UpdateID + 1
			b.sem <- struct{}{}
			wg.Add(1)
			go func() {
				defer func() { <-b.sem; wg.Done() }()
				b.Handle(ctx, u)
			}()
		}
	}
}

func (b *Bot) pollFailed(ctx context.Context, err error) {
	if ctx.Err() != nil {
		return
	}
	wait := 3 * time.Second
	var api *tg.APIError
	if errors.As(err, &api) && api.RetryAfter > 0 {
		wait = api.RetryAfter
	}
	b.log.Warn("telegram poll failed", "err", err)
	select {
	case <-ctx.Done():
	case <-time.After(wait):
	}
}

// Handle processes one update. Updates of one chat never run side by side.
func (b *Bot) Handle(ctx context.Context, u tg.Update) {
	var chat int64
	switch {
	case u.Message != nil:
		chat = u.Message.Chat.ID
	case u.CallbackQuery != nil:
		chat = u.CallbackQuery.From.ID
	default:
		return
	}
	mu := &b.shards[int(chat%int64(len(b.shards))+int64(len(b.shards)))%len(b.shards)]
	mu.Lock()
	defer mu.Unlock()
	defer func() {
		if r := recover(); r != nil {
			b.log.Error("update panicked", "update", u.UpdateID, "panic", fmt.Sprint(r))
		}
	}()
	switch {
	case u.CallbackQuery != nil:
		b.onCallback(ctx, u.CallbackQuery)
	case u.Message != nil:
		b.onMessage(ctx, u.Message)
	}
}

// req is one user action.
type req struct {
	ctx      context.Context
	user     int64
	chat     int64
	msg      int64 // the message a button sits on, 0 for a typed message
	cbID     string
	username string
	first    string
}

func (b *Bot) cfgValues(ctx context.Context) settings.Values {
	m, err := b.st.Settings(ctx)
	if err != nil {
		b.log.Warn("settings unreadable, using defaults", "err", err)
	}
	return settings.Parse(m)
}

func isNotModified(err error) bool {
	var api *tg.APIError
	return errors.As(err, &api) && strings.Contains(api.Description, "not modified")
}

// callback data helpers: "a:b:12:34".
func parts(data string) []string { return strings.Split(data, ":") }

func num(p []string, i int) int64 {
	if i >= len(p) {
		return 0
	}
	n, _ := strconv.ParseInt(p[i], 10, 64)
	return n
}

func (b *Bot) mayWrite(ctx context.Context, user int64, p admin.Permission) bool {
	a, err := b.st.Admin(ctx, user)
	return err == nil && admin.MayWrite(a, p)
}
