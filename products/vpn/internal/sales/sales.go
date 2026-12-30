// Package sales is what happens between «the customer wants it» and «the
// account exists»: orders, payments, the fulfilment on a panel, and the
// refund when the panel fails after the money was taken. It knows nothing of
// Telegram: whatever must be said to somebody goes through Notifier.
//
// The rules it keeps (spec §3):
//
//	V1 only panels whose last health check passed are sold from (store.SellablePanels)
//	V2 one payment → at most one account: the order's username and panel are
//	   chosen once and stored; a retry adopts the account it already made, and
//	   the database allows one service per order
//	V3 a panel failure after payment refunds the full price to the wallet, once
//	V5 renew / extra days / extra volume re-enable a disabled or expired account
package sales

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/legs"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Errors the callers (the bot, the web panel) turn into words.
var (
	ErrNoStock      = errors.New("sales: nothing is for sale here right now")
	ErrNotSold      = errors.New("sales: this is not sold")
	ErrCardOff      = errors.New("sales: card payment is not set up")
	ErrStarsOff     = errors.New("sales: payment with Stars is not set up")
	ErrMethodOff    = errors.New("sales: this way of paying is not offered")
	ErrGatewayDown  = errors.New("sales: the payment provider did not answer")
	ErrPayBusy      = errors.New("sales: the payment is being looked at")
	ErrBadHash      = errors.New("sales: the transaction hash looks wrong")
	ErrDuplicate    = errors.New("sales: this receipt was already used")
	ErrNotYours     = errors.New("sales: not found")
	ErrServiceEnded = errors.New("sales: the service is over; renew it first")
	ErrAmount       = errors.New("sales: the amount is not valid")
	// ErrRefunded: the panel failed after payment and the price went back to the wallet.
	ErrRefunded = errors.New("sales: the order was refunded")
	// ErrWaiting: no outgoing server could take the request. The order stays
	// paid and Recover finishes it.
	ErrWaiting = errors.New("sales: the order waits for an outgoing server")
)

// Notifier is where the words go (the bot implements it; tests record).
type Notifier interface {
	// Tell sends one customer a message.
	Tell(ctx context.Context, user int64, note botcopy.Note)
	// NotifyAdmins sends every admin who handles money a message; say writes
	// it for one of them, in the language of the ctx it is given.
	NotifyAdmins(ctx context.Context, say func(context.Context) string)
	// Speaking is ctx in the language of user: what is written for somebody
	// else than the one ctx belongs to is written in theirs.
	Speaking(ctx context.Context, user int64) context.Context
	// Delivered hands the customer what they bought: the link, QR and links.
	Delivered(ctx context.Context, o Outcome)
	// ReceiptSubmitted shows a receipt to the admins with approve/reject buttons.
	ReceiptSubmitted(ctx context.Context, p store.Payment)
	// PaymentDecided edits every tracked message of a payment to show the decision.
	PaymentDecided(ctx context.Context, p store.Payment, approved bool, by int64)
}

// Opener builds the driver for a stored panel.
type Opener func(ctx context.Context, p store.Panel) (panel.Panel, error)

// Outcome is what a fulfilled order produced.
type Outcome struct {
	Order   store.Order
	Service store.Service
	Links   []string // per-protocol links, when the panel returned them
	SubURL  string
	Changed bool // false: the order was already done (a retry)
}

// Sales runs the flows.
type Sales struct {
	st   *store.Store
	open Opener
	note Notifier
	now  func() time.Time
	rnd  func(n int) string
	log  *slog.Logger
	legs *legs.Keeper
	runs orderLocks
	eng  *payments.Engine
}

// Options are what New needs; Now, Rand and Log may be nil.
type Options struct {
	Store    *store.Store
	Open     Opener
	Notifier Notifier
	Now      func() time.Time
	Rand     func(n int) string
	Log      *slog.Logger
	// PublicURL is the bot's public https address; "" hides the providers
	// that send the payer back to one.
	PublicURL string
	// Switch reads a feature switch; nil keeps the engine's capabilities off.
	Switch func(ctx context.Context, key string) bool
	// HTTP reaches the payment providers; nil is the platform's outgoing exit.
	HTTP *http.Client
}

// New builds the flows.
func New(o Options) (*Sales, error) {
	if o.Store == nil || o.Open == nil || o.Notifier == nil {
		return nil, errors.New("sales: store, opener and notifier are required")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Rand == nil {
		o.Rand = randomName
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	keeper, err := legs.New(legs.Options{Store: o.Store, Open: o.Open, Now: o.Now, Log: o.Log})
	if err != nil {
		return nil, err
	}
	s := &Sales{st: o.Store, open: o.Open, note: o.Notifier, now: o.Now, rnd: o.Rand, log: o.Log, legs: keeper}
	if s.eng, err = s.newEngine(o); err != nil {
		return nil, err
	}
	return s, nil
}

// randomName is n characters of [a-z0-9] from the system's random source.
func randomName(n int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	var b strings.Builder
	for range n {
		i, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			panic("sales: the system random source failed: " + err.Error())
		}
		b.WriteByte(alphabet[i.Int64()])
	}
	return b.String()
}

func (s *Sales) settings(ctx context.Context) (settings.Values, error) {
	m, err := s.st.Settings(ctx)
	return settings.Parse(m), err
}

const gib = int64(1) << 30

// failClass names why a panel call failed, without the panel's own words.
func failClass(err error) string {
	switch {
	case errors.Is(err, panel.ErrUnavailable):
		return "unavailable"
	case errors.Is(err, panel.ErrAuth):
		return "auth"
	case errors.Is(err, panel.ErrOutOfStock):
		return "out_of_stock"
	case errors.Is(err, panel.ErrRejected):
		return "rejected"
	case errors.Is(err, panel.ErrNotFound):
		return "not_found"
	}
	return "other"
}

func latest(a time.Time, b *time.Time) time.Time {
	if b != nil && b.After(a) {
		return *b
	}
	return a
}

func idemKey(parts ...any) string {
	var b strings.Builder
	for i, p := range parts {
		if i > 0 {
			b.WriteByte(':')
		}
		fmt.Fprint(&b, p)
	}
	return b.String()
}

// ── the catalog the customer sees ─────────────────────────────────────────

// Locations lists the visible locations that have a healthy panel (V1).
func (s *Sales) Locations(ctx context.Context) ([]store.Location, error) {
	all, err := s.st.Locations(ctx)
	if err != nil {
		return nil, err
	}
	out := []store.Location{}
	for _, l := range all {
		if !l.Visible {
			continue
		}
		offers, err := s.st.Offers(ctx, l.ID)
		if err != nil {
			return nil, err
		}
		prods, err := s.ProductsAt(ctx, l.ID)
		if err != nil {
			return nil, err
		}
		if len(offers) > 0 || len(prods) > 0 {
			out = append(out, l)
		}
	}
	return out, nil
}

// ProductsAt lists the visible products sold in a location that has a
// healthy panel; none when the location cannot be sold from right now.
func (s *Sales) ProductsAt(ctx context.Context, locationID int) ([]store.Product, error) {
	offers, err := s.st.Offers(ctx, locationID)
	if err != nil {
		return []store.Product{}, err
	}
	all, err := s.st.Products(ctx)
	if err != nil {
		return nil, err
	}
	out := []store.Product{}
	for _, p := range all {
		if !p.Visible || !contains(p.LocationIDs, locationID) {
			continue
		}
		ok, err := s.sellable(ctx, p, offers)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func contains(ids []int, id int) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// ── opening orders ────────────────────────────────────────────────────────

// StartBuy opens (or returns, for the same key) an order for a product at a
// location. It refuses what cannot be sold right now.
func (s *Sales) StartBuy(ctx context.Context, user int64, productID, locationID int, key string) (store.Order, error) {
	prods, err := s.ProductsAt(ctx, locationID)
	if err != nil {
		return store.Order{}, err
	}
	for _, p := range prods {
		if p.ID == productID {
			o, _, err := s.st.CreateOrder(ctx, store.NewOrder{User: user, Kind: store.KindBuy, Key: idemKey("buy", user, key),
				Amount: p.PriceMinor, Currency: p.Currency, ProductID: p.ID, Detail: store.OrderDetail{LocationID: locationID}})
			return o, err
		}
	}
	return store.Order{}, ErrNoStock
}

// own loads a service the user owns, or ErrNotYours.
func (s *Sales) own(ctx context.Context, user, id int64) (store.Service, error) {
	v, err := s.st.Service(ctx, id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && (v.UserID != user || v.Status == store.SvcRemoved)) {
		return store.Service{}, ErrNotYours
	}
	return v, err
}

// ownExtendable is own for what may be renewed, extended or moved: a free
// trial may not.
func (s *Sales) ownExtendable(ctx context.Context, user, id int64) (store.Service, error) {
	v, err := s.own(ctx, user, id)
	if err == nil && v.Trial {
		return store.Service{}, ErrNotSold
	}
	return v, err
}

func ignoreNotFound(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}

// StartRenew opens an order that restarts a service with its product's
// volume and days, at the product's current price (the price paid when the
// product is gone); a composed plan is renewed at today's price for its size.
func (s *Sales) StartRenew(ctx context.Context, user, serviceID int64, key string) (store.Order, error) {
	v, err := s.ownExtendable(ctx, user, serviceID)
	if err != nil {
		return store.Order{}, err
	}
	if v.CustomGB > 0 && v.ProductID == 0 {
		return s.startCustomRenew(ctx, v, key)
	}
	amount, cur, err := s.renewPrice(ctx, v)
	if err != nil {
		return store.Order{}, err
	}
	o, _, err := s.st.CreateOrder(ctx, store.NewOrder{User: user, Kind: store.KindRenew, Key: idemKey("renew", user, key),
		Amount: amount, Currency: cur, ProductID: v.ProductID, ServiceID: v.ID})
	return o, err
}

// StartExtraVolume opens an order for gb more gigabytes.
func (s *Sales) StartExtraVolume(ctx context.Context, user, serviceID int64, gb int, key string) (store.Order, error) {
	v, err := s.ownExtendable(ctx, user, serviceID)
	if err != nil {
		return store.Order{}, err
	}
	cfg, err := s.settings(ctx)
	if err != nil {
		return store.Order{}, err
	}
	if gb < 1 || gb > MaxExtraGB {
		return store.Order{}, ErrAmount
	}
	if err := s.volumeRefusal(cfg, v); err != nil {
		return store.Order{}, err
	}
	o, _, err := s.st.CreateOrder(ctx, store.NewOrder{User: user, Kind: store.KindExtraVolume, Key: idemKey("xv", user, key),
		Amount: cfg.ExtraGBPrice * int64(gb), Currency: v.Currency, ServiceID: v.ID, Detail: store.OrderDetail{ExtraGB: gb}})
	return o, err
}

// StartExtraDays opens an order for n more days.
func (s *Sales) StartExtraDays(ctx context.Context, user, serviceID int64, n int, key string) (store.Order, error) {
	v, err := s.ownExtendable(ctx, user, serviceID)
	if err != nil {
		return store.Order{}, err
	}
	cfg, err := s.settings(ctx)
	if err != nil {
		return store.Order{}, err
	}
	if n < 1 || n > MaxExtraDays {
		return store.Order{}, ErrAmount
	}
	if err := daysRefusal(cfg, v); err != nil {
		return store.Order{}, err
	}
	o, _, err := s.st.CreateOrder(ctx, store.NewOrder{User: user, Kind: store.KindExtraDays, Key: idemKey("xd", user, key),
		Amount: cfg.ExtraDayPrice * int64(n), Currency: v.Currency, ServiceID: v.ID, Detail: store.OrderDetail{ExtraDays: n}})
	return o, err
}

// StartMove opens an order that moves a service to another location. The
// target must be sellable now (V1); the fee comes from the settings.
func (s *Sales) StartMove(ctx context.Context, user, serviceID int64, toLocation int, key string) (store.Order, error) {
	v, err := s.ownExtendable(ctx, user, serviceID)
	if err != nil {
		return store.Order{}, err
	}
	if v.LocationID == toLocation {
		return store.Order{}, ErrNotSold
	}
	category, err := s.categoryOfService(ctx, v)
	if err != nil {
		return store.Order{}, err
	}
	shared, err := s.legs.Shared(ctx, v.ID)
	if err != nil {
		return store.Order{}, err
	}
	if shared { // its panels come from its sub, not from a location
		return store.Order{}, ErrNotSold
	}
	targets, err := s.choose(ctx, want{location: toLocation, category: category}, 0)
	if err != nil {
		return store.Order{}, err
	}
	if len(targets) == 0 {
		return store.Order{}, ErrNoStock
	}
	cfg, err := s.settings(ctx)
	if err != nil {
		return store.Order{}, err
	}
	o, _, err := s.st.CreateOrder(ctx, store.NewOrder{User: user, Kind: store.KindMove, Key: idemKey("mv", user, key),
		Amount: cfg.MoveFee, Currency: v.Currency, ServiceID: v.ID, Detail: store.OrderDetail{ToLocationID: toLocation}})
	return o, err
}

// StartTopup opens an order that charges the wallet by amount.
func (s *Sales) StartTopup(ctx context.Context, user, amount int64, currency, key string) (store.Order, error) {
	cfg, err := s.settings(ctx)
	if err != nil {
		return store.Order{}, err
	}
	if amount <= 0 || amount < cfg.MinTopup || amount > 1_000_000_000_000 {
		return store.Order{}, ErrAmount
	}
	o, _, err := s.st.CreateOrder(ctx, store.NewOrder{User: user, Kind: store.KindTopup, Key: idemKey("tu", user, key),
		Amount: amount, Currency: currency})
	return o, err
}

// PrimaryCurrency is the currency the wallet is charged in: the one most
// visible products use (IRT when there are none).
func (s *Sales) PrimaryCurrency(ctx context.Context) (string, error) {
	ps, err := s.st.Products(ctx)
	if err != nil {
		return "", err
	}
	count := map[string]int{}
	best := "IRT"
	for _, p := range ps {
		if !p.Visible {
			continue
		}
		count[p.Currency]++
		if count[p.Currency] > count[best] {
			best = p.Currency
		}
	}
	return best, nil
}
