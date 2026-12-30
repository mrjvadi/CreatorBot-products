package payment

import (
	"context"
	"errors"

	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/payments/gateway"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Begun is a payment that was opened.
type Begun struct {
	Payment store.Payment
	// PayURL is where to send the payer (gateways only).
	PayURL string
	// Card, Holder and Address are where a manual payment goes; Comment is what
	// a TON transfer carries.
	Card, Holder, Address, Comment string
	// InvoiceSent is true for Stars: Telegram's own invoice message was sent.
	InvoiceSent bool
}

// TopupTitle names a top-up wherever a payment's subject is shown.
func TopupTitle() string { return store.TopupTitle() }

// Begin opens a payment for user to buy a plan. forCode is the code they were
// trying to open.
func (s *Service) Begin(ctx context.Context, user, planID int64, m pay.Method, forCode string) (Begun, error) {
	plan, err := s.c.Store.Plan(ctx, planID)
	if err != nil {
		return Begun{}, err
	}
	if !plan.Active {
		return Begun{}, invalid("this plan is not on sale")
	}
	return s.begin(ctx, user, pay.PlanSubject(plan), plan.Title+" — "+Duration(plan.DurationDays), m, forCode)
}

// BeginSeries opens a payment for a whole series (codeID "") or one episode of
// it, at the series' current price.
func (s *Service) BeginSeries(ctx context.Context, user, seriesID int64, codeID string, m pay.Method, forCode string) (Begun, error) {
	subj, err := s.SeriesSubject(ctx, seriesID, codeID)
	if err != nil {
		return Begun{}, err
	}
	return s.begin(ctx, user, subj, subj.Title, m, forCode)
}

// SeriesSubject is what buying a series or one of its episodes costs right now.
func (s *Service) SeriesSubject(ctx context.Context, seriesID int64, codeID string) (pay.Subject, error) {
	v, err := s.c.Store.Series(ctx, seriesID)
	if err != nil {
		return pay.Subject{}, err
	}
	subj := pay.Subject{Kind: pay.KindSeries, SeriesID: v.ID, Title: v.Title, Currency: v.Currency, Amount: v.PriceSeries}
	if codeID != "" {
		subj.Kind, subj.CodeID, subj.Amount = pay.KindEpisode, codeID, v.PriceEpisode
		eps, err := s.c.Store.SeriesEpisodes(ctx, seriesID)
		if err != nil {
			return pay.Subject{}, err
		}
		found := false
		for _, e := range eps {
			if e.CodeID == codeID {
				subj.Title, found = v.Title+" · "+e.Title, true
			}
		}
		if !found {
			return pay.Subject{}, invalid("this episode is not in the series")
		}
	}
	if !v.Visible || subj.Amount <= 0 {
		return pay.Subject{}, invalid("this is not for sale")
	}
	return subj, nil
}

// BeginSubject opens a payment for a plan, a series or an episode that carries
// a discount code (subj.DiscountID).
func (s *Service) BeginSubject(ctx context.Context, user int64, subj pay.Subject, m pay.Method, forCode string) (Begun, error) {
	return s.begin(ctx, user, subj, subj.Title, m, forCode)
}

// BeginTopup opens a payment that puts amount into the user's wallet. The
// amount must respect the instance's limits for the currency.
func (s *Service) BeginTopup(ctx context.Context, user int64, c pay.Currency, amount int64, m pay.Method) (Begun, error) {
	ws, err := s.WalletSettings(ctx)
	if err != nil {
		return Begun{}, err
	}
	if !ws.TopupOn {
		return Begun{}, invalid("charging the account is switched off")
	}
	lim := ws.Limit(c)
	if amount < lim.Min || amount > lim.Max {
		return Begun{}, invalid("the amount must be between %s and %s", Money(lim.Min, c), Money(lim.Max, c))
	}
	return s.begin(ctx, user, pay.Subject{Kind: pay.KindTopup, Title: TopupTitle(), Currency: c, Amount: amount}, TopupTitle(), m, "")
}

func (s *Service) begin(ctx context.Context, user int64, subj pay.Subject, desc string, m pay.Method, forCode string) (Begun, error) {
	if err := s.offered(ctx, subj.Currency, m); err != nil {
		return Begun{}, err
	}
	if subj.DiscountID > 0 {
		s.giveUpHeld(ctx, user, subj.DiscountID)
		if err := s.codeStillTakes(ctx, user, subj); err != nil {
			return Begun{}, err
		}
	}
	op, err := s.eng.Open(ctx, pay.Order{Subject: subj, ForCode: forCode}.Ref(), user, string(m))
	if err != nil {
		return Begun{}, s.openError(m, err)
	}
	row, err := s.c.Store.Payment(ctx, op.Payment.ID)
	if err != nil {
		return Begun{}, err
	}
	b := Begun{Payment: row, PayURL: op.URL, Address: op.Address}
	switch {
	case m == pay.Stars:
		if err := s.c.Stars.SendInvoice(ctx, user, subj.Title, desc, payments.StarsPayload(row.ID), op.Payment.Asked); err != nil {
			_, _, _ = s.eng.Close(ctx, row.ID, 0)
			s.c.Log.Warn("send stars invoice", "payment", row.ID, "err", err)
			return Begun{}, errors.New("could not send the invoice")
		}
		b.InvoiceSent = true
	case m.Gateway() && op.URL == "":
		return Begun{}, errors.New("an earlier payment of this order is being checked")
	case op.Card != nil:
		b.Card, b.Holder = op.Card.Number, op.Card.Holder
	case m == pay.TONWal:
		b.Comment = s.Code(row.ID)
	}
	return b, nil
}

func (s *Service) offered(ctx context.Context, c pay.Currency, m pay.Method) error {
	ms, err := s.MethodsFor(ctx, c)
	if err != nil {
		return err
	}
	for _, x := range ms {
		if x == m {
			return nil
		}
	}
	return invalid("this payment method is not available for this purchase")
}

// codeStillTakes says why the discount code is refused, in the discount
// package's words, before a payment is opened.
func (s *Service) codeStillTakes(ctx context.Context, user int64, subj pay.Subject) error {
	price, cur, err := s.PriceOf(ctx, store.WalletPurchase{User: user, Kind: subj.Kind, PlanID: subj.PlanID,
		SeriesID: subj.SeriesID, CodeID: subj.CodeID})
	if err != nil {
		return err
	}
	q, err := s.quote(ctx, user, subj.DiscountID, price, cur)
	if err == nil && (q.Pay <= 0 || cur != subj.Currency) {
		return invalid("the price changed")
	}
	if discount.IsRefusal(err) {
		return err
	}
	return err
}

func (s *Service) openError(m pay.Method, err error) error {
	var refused *gateway.Refused
	switch {
	case errors.As(err, &refused):
		return errors.New("the gateway refused the request (" + refused.Code + ")")
	case errors.Is(err, payments.ErrGateway):
		return errors.New("the gateway did not answer")
	case errors.Is(err, payments.ErrNotOffered), errors.Is(err, payments.ErrNoRoom):
		return invalid("this payment method is not available for this purchase")
	case errors.Is(err, payments.ErrClosed):
		return invalid("this is not for sale")
	}
	s.c.Log.Warn("open payment", "method", m, "err", err)
	return errOf(err)
}
