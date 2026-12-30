package sales

// What the bot and the web app both ask before they draw a button.

import (
	"context"
	"errors"
	"strconv"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// What a customer may do with one of their services.
const (
	ActConnect = "connect"
	ActRenew   = "renew"
	ActVolume  = "volume"
	ActDays    = "days"
	ActMove    = "move"
)

// The amounts of extra volume and days offered at a press, and the most one
// order takes.
var (
	VolumeOptions = []int{5, 10, 20, 50} //nolint:gochecknoglobals // a fixed list
	DayOptions    = []int{7, 15, 30, 60} //nolint:gochecknoglobals // a fixed list
)

// The most one order of extras takes.
const (
	MaxExtraGB   = 10000
	MaxExtraDays = 3650
)

// Own is a service of user, or ErrNotYours; a removed one is nobody's.
func (s *Sales) Own(ctx context.Context, user, id int64) (store.Service, error) {
	return s.own(ctx, user, id)
}

// Actions are the things a service's card offers: a free trial is only used;
// the panels of a sub service come from its sub, so it does not move.
func (s *Sales) Actions(ctx context.Context, v store.Service) []string {
	if v.Trial {
		return []string{ActConnect}
	}
	out := []string{ActConnect, ActRenew, ActVolume, ActDays}
	if !s.Shared(ctx, v.ID) {
		out = append(out, ActMove)
	}
	return out
}

// Terms is what the extras of one service cost and where it may go.
type Terms struct {
	Actions           []string
	Renew             *Price
	GBPrice, DayPrice int64
	MoveFee           int64
	MoveTo            []store.Location
}

// Price is an amount with its currency.
type Price struct {
	Amount   int64
	Currency string
}

// TermsOf is Actions without those an order would be refused for now.
func (s *Sales) TermsOf(ctx context.Context, v store.Service) (Terms, error) {
	cfg, err := s.settings(ctx)
	if err != nil {
		return Terms{}, err
	}
	t := Terms{Actions: []string{}, GBPrice: cfg.ExtraGBPrice, DayPrice: cfg.ExtraDayPrice, MoveFee: cfg.MoveFee, MoveTo: []store.Location{}}
	for _, a := range s.Actions(ctx, v) {
		ok := true
		switch a {
		case ActRenew:
			t.Renew, err = s.renewal(ctx, v)
			ok = t.Renew != nil
		case ActVolume:
			ok = s.volumeRefusal(cfg, v) == nil
		case ActDays:
			ok = daysRefusal(cfg, v) == nil
		case ActMove:
			t.MoveTo, err = s.moveTargets(ctx, v)
			ok = len(t.MoveTo) > 0
		}
		if err != nil {
			return Terms{}, err
		}
		if ok {
			t.Actions = append(t.Actions, a)
		}
	}
	return t, nil
}

// renewPrice is what renewing a product's service costs now: the product's
// price, or the price paid when the product is gone.
func (s *Sales) renewPrice(ctx context.Context, v store.Service) (int64, string, error) {
	if v.ProductID == 0 {
		return 0, "", ErrNotSold // a service sold from a deleted product has nothing to renew into
	}
	p, err := s.st.Product(ctx, v.ProductID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return v.PriceMinor, v.Currency, nil
	case err != nil:
		return 0, "", err
	}
	return p.PriceMinor, p.Currency, nil
}

// renewal is the price of renewing v now, nil when it cannot be renewed.
func (s *Sales) renewal(ctx context.Context, v store.Service) (*Price, error) {
	var amount int64
	var cur string
	var err error
	if v.CustomGB > 0 && v.ProductID == 0 {
		amount, err = s.customPrice(ctx, v.CustomGB, v.CustomDays)
		cur = v.Currency
	} else {
		amount, cur, err = s.renewPrice(ctx, v)
	}
	switch {
	case errors.Is(err, ErrNotSold), errors.Is(err, ErrAmount):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return &Price{Amount: amount, Currency: cur}, nil
}

// moveTargets are the locations a service may be offered to move to.
func (s *Sales) moveTargets(ctx context.Context, v store.Service) ([]store.Location, error) {
	all, err := s.Locations(ctx)
	out := []store.Location{}
	for _, l := range all {
		if l.ID != v.LocationID {
			out = append(out, l)
		}
	}
	return out, err
}

func (s *Sales) volumeRefusal(cfg settings.Values, v store.Service) error {
	switch {
	case cfg.ExtraGBPrice == 0 || v.VolumeBytes == 0:
		return ErrNotSold
	case v.ExpiresAt != nil && !v.ExpiresAt.After(s.now()):
		return ErrServiceEnded
	}
	return nil
}

func daysRefusal(cfg settings.Values, v store.Service) error {
	if cfg.ExtraDayPrice == 0 || v.ExpiresAt == nil {
		return ErrNotSold
	}
	return nil
}

// OrderTitle is what an order is called, in plain words.
func OrderTitle(ctx context.Context, words *botcopy.Copy, o store.Order) string {
	name := func(key string, v bottext.Values) string { return words.Words(ctx, key, v) }
	switch o.Kind {
	case store.KindBuy:
		service := o.ProductTxt
		if o.Detail.CustomGB > 0 {
			service = CustomTitle(ctx, o.Detail.CustomGB, o.Detail.CustomDays)
		}
		return name("order.title_buy", bottext.Values{"service": service})
	case store.KindRenew:
		return name("order.title_renew", nil)
	case store.KindExtraVolume:
		return name("order.title_volume", bottext.Values{"volume": texts.ExtraGigabytes(ctx, o.Detail.ExtraGB)})
	case store.KindExtraDays:
		return name("order.title_days", bottext.Values{"days": texts.Days(ctx, o.Detail.ExtraDays)})
	case store.KindMove:
		return name("order.title_move", nil)
	case store.KindTopup:
		return name("order.title_topup", nil)
	}
	return lang.T(ctx, "value.order")
}

// InvoiceText is the name and the description of an order's Stars invoice,
// within Telegram's 32 and 255 characters.
func InvoiceText(ctx context.Context, words *botcopy.Copy, o store.Order) (name, about string) {
	v := bottext.Values{"title": OrderTitle(ctx, words, o)}
	return short(words.Words(ctx, "pay.invoice_title", v), 32), short(words.Words(ctx, "pay.invoice_text", v), 255)
}

// InvoicePayload names the payment a Stars invoice is for.
func InvoicePayload(payment int64) string { return payloadPrefix + strconv.FormatInt(payment, 10) }

const payloadPrefix = "pay:"

func short(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return string(r[:limit-1]) + "…"
	}
	return s
}

// LedgerLabel is a wallet ledger row in the customer's words.
func LedgerLabel(ctx context.Context, reason, ref string) string {
	kind := store.LedgerKind(reason, ref)
	switch kind {
	case store.LedgerReferralReward:
		return lang.T(ctx, "ledger.referral_reward")
	case store.LedgerReferralReversal:
		return lang.T(ctx, "ledger.referral_reversal")
	case "topup", "purchase", "refund", "admin_adjust":
		return lang.T(ctx, "ledger."+kind)
	}
	return reason
}

// CodeRefusal is the key of the text that says why a discount code was not
// taken ("code.invalid" for any other refusal).
func CodeRefusal(err error) string {
	switch {
	case errors.Is(err, store.ErrCodeTooMany):
		return "code.too_many"
	case errors.Is(err, store.ErrCodeUsedUp):
		return "code.used_up"
	case errors.Is(err, store.ErrCodePerUser):
		return "code.per_user"
	case errors.Is(err, store.ErrCodeMinOrder):
		return "code.min_order"
	case errors.Is(err, store.ErrCodeNotHere):
		return "code.not_here"
	}
	return "code.invalid"
}
