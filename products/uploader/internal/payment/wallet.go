package payment

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The wallet from the buyer's and the admin's side: how top-ups are set up,
// buying from the balance, and refunding into it. The balance itself and its
// ledger are the store's (internal/store/wallet.go).

// Setting keys of the wallet.
const (
	KeyTopupOn = "wallet.topup_on" // "0" switches top-ups off; anything else (or unset) is on
)

func keyMin(c pay.Currency) string     { return "wallet.min." + strings.ToLower(string(c)) }
func keyMax(c pay.Currency) string     { return "wallet.max." + strings.ToLower(string(c)) }
func keyPresets(c pay.Currency) string { return "wallet.presets." + strings.ToLower(string(c)) }

// TopupLimits is the range and the quick amounts of a top-up in one currency,
// all in minor units.
type TopupLimits struct {
	Min, Max int64
	Presets  []int64
}

// DefaultLimits is what a currency allows until the admin sets something.
func DefaultLimits(c pay.Currency) TopupLimits {
	switch c {
	case pay.TON:
		return TopupLimits{Min: 100_000_000, Max: 1_000_000_000_000, Presets: []int64{1_000_000_000, 5_000_000_000, 10_000_000_000}}
	case pay.TRON:
		return TopupLimits{Min: 1_000_000, Max: 100_000_000_000, Presets: []int64{10_000_000, 50_000_000, 100_000_000}}
	case pay.XTR:
		return TopupLimits{Min: 10, Max: 100_000, Presets: []int64{50, 100, 250, 500}}
	}
	return TopupLimits{Min: 10_000, Max: 100_000_000, Presets: []int64{50_000, 100_000, 200_000, 500_000}}
}

// WalletSettings are the top-up switches and limits.
type WalletSettings struct {
	TopupOn bool
	Limits  map[pay.Currency]TopupLimits
}

// Limit is the limits of a currency (the defaults where none were set).
func (w WalletSettings) Limit(c pay.Currency) TopupLimits {
	if l, ok := w.Limits[c]; ok {
		return l
	}
	return DefaultLimits(c)
}

var currencies = []pay.Currency{pay.IRT, pay.TON, pay.TRON, pay.XTR}

// WalletSettings reads the wallet configuration.
func (s *Service) WalletSettings(ctx context.Context) (WalletSettings, error) {
	w := WalletSettings{TopupOn: true, Limits: map[pay.Currency]TopupLimits{}}
	get := func(k string) string {
		v, err := s.c.Store.Setting(ctx, k)
		if err != nil {
			s.c.Log.Warn("read wallet setting", "key", k, "err", err)
		}
		return v
	}
	w.TopupOn = get(KeyTopupOn) != "0"
	for _, c := range currencies {
		l := DefaultLimits(c)
		if n, err := strconv.ParseInt(get(keyMin(c)), 10, 64); err == nil && n > 0 {
			l.Min = n
		}
		if n, err := strconv.ParseInt(get(keyMax(c)), 10, 64); err == nil && n > 0 {
			l.Max = n
		}
		if raw := get(keyPresets(c)); raw != "" {
			l.Presets = parsePresets(raw)
		}
		w.Limits[c] = l
	}
	return w, nil
}

func parsePresets(raw string) []int64 {
	var out []int64
	for _, f := range strings.Split(raw, ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(f), 10, 64); err == nil && n > 0 {
			out = append(out, n)
		}
	}
	return out
}

// WalletPatch changes the wallet settings; nil fields stay.
type WalletPatch struct {
	TopupOn *bool
	Limits  map[pay.Currency]TopupLimits
}

// SaveWalletSettings validates and stores a patch: min <= max, every preset
// inside the range, at most six presets.
func (s *Service) SaveWalletSettings(ctx context.Context, p WalletPatch) error {
	type kv struct{ k, v string }
	var w []kv
	if p.TopupOn != nil {
		w = append(w, kv{KeyTopupOn, b01(*p.TopupOn)})
	}
	for c, l := range p.Limits {
		switch {
		case !c.Valid():
			return invalid("unknown currency")
		case l.Min <= 0 || l.Max < l.Min:
			return invalid("the smallest amount must be above zero and not above the largest")
		case len(l.Presets) > 6:
			return invalid("at most six quick amounts")
		}
		strs := make([]string, 0, len(l.Presets))
		for _, n := range l.Presets {
			if n < l.Min || n > l.Max {
				return invalid("every quick amount must be between the smallest and the largest")
			}
			strs = append(strs, strconv.FormatInt(n, 10))
		}
		w = append(w, kv{keyMin(c), strconv.FormatInt(l.Min, 10)}, kv{keyMax(c), strconv.FormatInt(l.Max, 10)}, kv{keyPresets(c), strings.Join(strs, ",")})
	}
	for _, x := range w {
		if err := s.c.Store.SetSetting(ctx, x.k, x.v); err != nil {
			return err
		}
	}
	return nil
}

// TopupCurrencies are the currencies a user can top up in now: top-ups on, and
// a payment method switched on and configured for it.
func (s *Service) TopupCurrencies(ctx context.Context) ([]pay.Currency, error) {
	ws, err := s.WalletSettings(ctx)
	if err != nil || !ws.TopupOn {
		return nil, err
	}
	var out []pay.Currency
	for _, c := range currencies {
		ms, err := s.MethodsFor(ctx, c)
		if err != nil {
			return nil, err
		}
		if len(ms) > 0 {
			out = append(out, c)
		}
	}
	return out, nil
}

// ErrInsufficientFunds is a wallet purchase the balance cannot cover; Short is
// how much is missing.
type ErrInsufficientFunds struct {
	Short    int64
	Currency pay.Currency
}

func (e *ErrInsufficientFunds) Error() string {
	return "the wallet balance is too low: " + Money(e.Short, e.Currency) + " short"
}

// PriceOf is what the purchase costs right now, and its currency.
func (s *Service) PriceOf(ctx context.Context, w store.WalletPurchase) (int64, pay.Currency, error) {
	if w.Kind == pay.KindPlan {
		p, err := s.c.Store.Plan(ctx, w.PlanID)
		if err != nil {
			return 0, "", err
		}
		return p.PriceMinor, p.Currency, nil
	}
	subj, err := s.SeriesSubject(ctx, w.SeriesID, w.CodeID)
	if err != nil {
		return 0, "", err
	}
	return subj.Amount, subj.Currency, nil
}

// PayFromWallet buys the item from the user's balance. When the balance is
// short it returns *ErrInsufficientFunds saying by how much, so the caller can
// offer the other methods for the full price (no split payments).
func (s *Service) PayFromWallet(ctx context.Context, w store.WalletPurchase) (store.WalletReceipt, error) {
	if !s.WalletOn(ctx) {
		return store.WalletReceipt{}, invalid("paying from the balance is switched off")
	}
	price, cur, err := s.PriceOf(ctx, w)
	if err != nil {
		return store.WalletReceipt{}, err
	}
	if w.DiscountID > 0 {
		s.giveUpHeld(ctx, w.User, w.DiscountID)
		q, err := s.quote(ctx, w.User, w.DiscountID, price, cur)
		if err != nil {
			return store.WalletReceipt{}, err
		}
		price = q.Pay
	}
	rc, err := s.c.Store.PayWithWallet(ctx, w, s.c.Now())
	switch {
	case errors.Is(err, store.ErrInsufficientFunds):
		have, _ := s.c.Store.WalletBalance(ctx, w.User, cur)
		return store.WalletReceipt{}, &ErrInsufficientFunds{Short: max(price-have, 1), Currency: cur}
	case errors.Is(err, store.ErrInvalid):
		return store.WalletReceipt{}, fmt.Errorf("%w: %s", ErrInvalid, err.Error())
	case err != nil:
		return store.WalletReceipt{}, err
	}
	return rc, nil
}

// subjectOf is what a payment is for, in words: «پلن X», «شارژ حساب», «سریال X».
func subjectOf(p store.Payment) string {
	switch p.Kind {
	case pay.KindTopup:
		return TopupTitle()
	case pay.KindSeries:
		return "سریال «" + p.Subject + "»"
	case pay.KindEpisode:
		return "قسمت «" + p.Subject + "»"
	}
	return "پلن «" + p.PlanTitle + "»"
}

// walletCredited is the message a user gets when their account is credited.
func (s *Service) walletCredited(ctx context.Context, p store.Payment) {
	vals := bottext.Values{"amount": Money(p.AmountMinor, p.Currency)}
	if bal, err := s.c.Store.WalletBalance(ctx, p.TelegramID, p.Currency); err == nil {
		vals["balance"] = Money(bal, p.Currency)
	}
	kb := &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{s.userButton(ctx, "btn.my_account", "wl:h", "")}}
	s.tell(ctx, p.TelegramID, "wallet.topped", vals, kb)
}
