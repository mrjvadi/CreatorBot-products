package sales

// Paying an order through the shared payment engine: what is offered, opening
// a way of paying, «I have paid» and a transaction hash. The engine decides;
// this only words its answers for the bot and the web app.

import (
	"context"
	"errors"
	"slices"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/wallet"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Way is one way an order can be paid now.
type Way struct {
	Kind, Label, Note string // Label is the owner's own, "" for none
}

// Offer is what a customer is shown to pay an order with, in the owner's order.
type Offer struct {
	Ways []Way
	// WalletShort: the wallet would be offered but does not cover the price.
	WalletShort bool
}

// Has says whether a way is offered.
func (o Offer) Has(kind string) bool {
	return slices.ContainsFunc(o.Ways, func(w Way) bool { return w.Kind == kind })
}

// Offer lists the ways of paying a pending order. The wallet is offered only
// when it covers the price; a free order only asks to be confirmed, which is
// the wallet's way.
func (s *Sales) Offer(ctx context.Context, o store.Order) (Offer, error) {
	if err := s.syncMethods(ctx); err != nil {
		return Offer{}, err
	}
	choices, due, err := s.eng.Choices(ctx, store.OrderRef(o.ID), o.UserID)
	if errors.Is(err, payments.ErrClosed) {
		return Offer{}, nil
	}
	if err != nil {
		return Offer{}, store.PayError(err)
	}
	balance, err := s.st.WalletBalance(ctx, o.UserID, due.Currency)
	if err != nil {
		return Offer{}, err
	}
	var out Offer
	for _, c := range choices {
		if c.Kind == payments.KindWallet && balance < due.Amount {
			out.WalletShort = true
			continue
		}
		out.Ways = append(out.Ways, Way{Kind: c.Kind, Label: c.Label, Note: c.Note})
	}
	return out, nil
}

// MethodName is what a way of paying is called: the owner's label, else the
// provider's name.
func MethodName(ctx context.Context, kind, label string) string {
	if label != "" {
		return label
	}
	return payWords(ctx, "pay."+kind+".label")
}

// payWords is a message of the engine's catalogue in the language of ctx.
func payWords(ctx context.Context, key string) string {
	code, ok := kitlang.From(ctx)
	if !ok {
		code = kitlang.Default
	}
	return lang.Pay().Printer(code).T(key)
}

// PayWithWallet takes the price from the wallet and does the work. It
// returns the outcome of the fulfilment; ErrInsufficient (store) means the
// balance is too low and nothing was taken.
func (s *Sales) PayWithWallet(ctx context.Context, orderID, user int64) (Outcome, error) {
	if err := s.syncMethods(ctx); err != nil {
		return Outcome{}, err
	}
	if _, err := s.eng.PayFromWallet(ctx, store.OrderRef(orderID), user); err != nil {
		if errors.Is(err, wallet.ErrInsufficient) {
			return Outcome{}, store.ErrInsufficient
		}
		return Outcome{}, store.PayError(err)
	}
	return s.Complete(ctx, orderID)
}

// Checkout is an opened payment with what its screen shows.
type Checkout struct {
	Payment store.Payment
	payments.Opening
}

// Held: the money may have moved and the owner is looking.
func (c Checkout) Held() bool { return c.Opening.Payment.State == payments.Held }

// Paid: there is nothing left to pay.
func (c Checkout) Paid() bool { return c.Opening.Payment.State == payments.Paid }

// Pay starts (or returns the open) payment of an order by a way of paying
// other than the wallet, after the engine has taken in the current settings.
func (s *Sales) Pay(ctx context.Context, orderID, user int64, kind string) (Checkout, error) {
	if err := s.syncMethods(ctx); err != nil {
		return Checkout{}, err
	}
	if kind == payments.KindWallet {
		return Checkout{}, ErrMethodOff
	}
	o, err := s.eng.Open(ctx, store.OrderRef(orderID), user, kind)
	if err != nil {
		return Checkout{}, payRefusal(err)
	}
	p, err := s.st.Payment(ctx, o.Payment.ID)
	return Checkout{Payment: p, Opening: o}, err
}

// CardInfo is where a card-to-card payment goes.
type CardInfo struct{ Number, Holder, Bank string }

// OpenCard starts (or returns the open) card payment of an order.
func (s *Sales) OpenCard(ctx context.Context, orderID, user int64) (store.Payment, CardInfo, error) {
	c, err := s.Pay(ctx, orderID, user, payments.KindCard)
	switch {
	case errors.Is(err, ErrMethodOff):
		return store.Payment{}, CardInfo{}, ErrCardOff
	case err != nil:
		return store.Payment{}, CardInfo{}, err
	case c.Card == nil:
		return c.Payment, CardInfo{}, ErrCardOff
	}
	return c.Payment, CardInfo{Number: c.Card.Number, Holder: c.Card.Holder, Bank: c.Card.Bank}, nil
}

// OpenStars starts (or returns the open) Stars payment; the invoice asks for
// ceil(price / stars_rate) stars.
func (s *Sales) OpenStars(ctx context.Context, orderID, user int64) (store.Payment, error) {
	c, err := s.Pay(ctx, orderID, user, payments.KindStars)
	if errors.Is(err, ErrMethodOff) {
		return store.Payment{}, ErrStarsOff
	}
	return c.Payment, err
}

// CheckPayment is the payer's «I have paid» on a provider's page: the provider
// is asked, and money it confirms does its work before this returns.
func (s *Sales) CheckPayment(ctx context.Context, paymentID, user int64) (store.Payment, error) {
	p, err := s.st.Payment(ctx, paymentID)
	switch {
	case errors.Is(err, store.ErrNotFound), err == nil && p.UserID != user:
		return store.Payment{}, ErrNotYours
	case err != nil:
		return store.Payment{}, err
	}
	if _, err := s.eng.Check(ctx, paymentID); err != nil {
		return p, payRefusal(err)
	}
	return s.st.Payment(ctx, paymentID)
}

// SubmitHash is the payer naming the transaction of a TON or TRON payment; the
// admins decide it.
func (s *Sales) SubmitHash(ctx context.Context, paymentID, user int64, hash string) (store.Payment, error) {
	_, err := s.eng.SubmitHash(ctx, paymentID, user, hash)
	switch {
	case errors.Is(err, payments.ErrDuplicate):
		return store.Payment{}, ErrDuplicate
	case errors.Is(err, payments.ErrInvalid):
		return store.Payment{}, ErrBadHash
	case errors.Is(err, payments.ErrNotFound), errors.Is(err, payments.ErrState):
		return store.Payment{}, ErrNotYours
	case err != nil:
		return store.Payment{}, err
	}
	return s.st.Payment(ctx, paymentID)
}

// payRefusal is an engine refusal in this package's words.
func payRefusal(err error) error {
	for _, m := range []struct{ engine, own error }{
		{payments.ErrNotOffered, ErrMethodOff},
		{payments.ErrNoRoom, ErrMethodOff},
		{payments.ErrGateway, ErrGatewayDown},
		{payments.ErrBusy, ErrPayBusy},
	} {
		if errors.Is(err, m.engine) {
			return m.own
		}
	}
	return store.PayError(err)
}
