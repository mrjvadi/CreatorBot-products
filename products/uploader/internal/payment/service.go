// Package payment is the uploader's selling: what is for sale, who is told what
// and what a paid payment grants. The payments themselves (methods, cards,
// gateways, receipts, review) are the shared engine's (kit/payments); this
// package is its product side. The bot, the panel API and the public callback
// all call this one Service.
//
// Money here is the RENTER'S: their gateway keys, their card, their wallet.
// This package never talks to the platform wallet or to creator.
package payment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/botcopy"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Store is what the Service needs; *store.Store implements it. A store that is
// also an engineStore gets the payment engine.
type Store interface {
	Plans(ctx context.Context, onlyActive bool) ([]pay.Plan, error)
	Plan(ctx context.Context, id int64) (pay.Plan, error)
	AwaitingProof(ctx context.Context, user int64, methods []string, since time.Time) (store.Payment, error)
	DeclineProof(ctx context.Context, user int64) error
	AskProofAgain(ctx context.Context, user int64) error
	RecordPaymentMessage(ctx context.Context, paymentID int64, m store.PaymentMessage) error
	PaymentMessages(ctx context.Context, paymentID int64) ([]store.PaymentMessage, error)
	Payment(ctx context.Context, id int64) (store.Payment, error)
	RefundPayment(ctx context.Context, id, by int64, now time.Time) (store.Payment, bool, error)
	RefundPaymentToWallet(ctx context.Context, id, by int64, now time.Time) (store.Payment, bool, error)
	WalletBalance(ctx context.Context, user int64, c pay.Currency) (int64, error)
	PayWithWallet(ctx context.Context, w store.WalletPurchase, now time.Time) (store.WalletReceipt, error)
	Series(ctx context.Context, id int64) (store.Series, error)
	SeriesEpisodes(ctx context.Context, seriesID int64) ([]store.Episode, error)
	GrantPlan(ctx context.Context, user, planID, by int64, now time.Time) (store.Payment, error)
	UserSubscriptions(ctx context.Context, user int64, now time.Time) ([]store.Subscription, error)
	Setting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
	Admins(ctx context.Context) ([]admin.Admin, error)
	growthStore
}

// Notifier sends a Telegram message (HTML) to one chat.
type Notifier interface {
	Notify(ctx context.Context, chat int64, text string, kb *tg.InlineKeyboardMarkup) error
}

// Messenger is what a Notifier may also be: one that returns the id of what it
// sent and can edit it. With it the service tracks the messages that show a
// payment (the payer's "waiting" message and every admin notice) and edits them
// all when the payment is decided, and sends the receipt photo to the admins.
// A Notifier without it still gets every notice, just not edited afterwards.
type Messenger interface {
	SendText(ctx context.Context, chat int64, text string, kb *tg.InlineKeyboardMarkup) (int64, error)
	// SendMedia sends a stored file (kind "photo" or "document") with a caption.
	SendMedia(ctx context.Context, chat int64, kind, fileID, caption string, kb *tg.InlineKeyboardMarkup) (int64, error)
	EditText(ctx context.Context, chat, message int64, text string, kb *tg.InlineKeyboardMarkup) error
	EditCaption(ctx context.Context, chat, message int64, caption string, kb *tg.InlineKeyboardMarkup) error
}

// StarsAPI is the Stars subset (stars.API implements it).
type StarsAPI interface {
	SendInvoice(ctx context.Context, chatID int64, title, description, payload string, stars int64) error
	AnswerPreCheckout(ctx context.Context, id string, ok bool, errMsg string) error
	RefundStarPayment(ctx context.Context, userID int64, chargeID string) error
}

// Config is what the host provides.
type Config struct {
	Store     Store
	Box       *secretbox.Box
	Notifier  Notifier
	Stars     StarsAPI     // nil: Stars unavailable
	HTTP      *http.Client // reaches the gateways; nil is the platform's exit
	PublicURL string       // PRODUCT_PUBLIC_URL; "" means no gateway callback, the verify button is used
	BotUser   string       // @username without the @, for the return link
	Now       func() time.Time
	Log       *slog.Logger
	// Texts are the bot's words for the payer; nil reads the owner's from Store.
	Texts *botcopy.Copy
}

// Service is safe for concurrent use.
type Service struct {
	c    Config
	eng  *payments.Engine // nil when the store cannot carry it
	es   engineStore
	mu   sync.Mutex
	last map[int64]time.Time // public callback cooldown per payment
}

// New builds the Service. It panics on a configuration the engine refuses:
// that is a programming error.
func New(c Config) *Service {
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Log == nil {
		c.Log = slog.Default()
	}
	if c.Box == nil {
		c.Box = &secretbox.Box{}
	}
	if c.Texts == nil {
		c.Texts = botcopy.Must(c.Store, botcopy.Options{Log: c.Log, Now: c.Now})
	}
	s := &Service{c: c, last: map[int64]time.Time{}}
	if es, ok := c.Store.(engineStore); ok {
		s.attach(es)
	}
	return s
}

// ErrNotFound / ErrInvalid are what callers branch on.
var (
	ErrNotFound = store.ErrNotFound
	ErrInvalid  = pay.ErrInvalid
)

var errNoEngine = errors.New("payments are not available")

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}
