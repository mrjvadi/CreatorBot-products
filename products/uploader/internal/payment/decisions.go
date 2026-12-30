package payment

import (
	"context"
	"errors"
	"fmt"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Confirm is an admin confirming a manual payment. Idempotent: changed is
// false when it was already confirmed, and nothing is granted twice.
func (s *Service) Confirm(ctx context.Context, id, by int64) (store.Payment, bool, error) {
	p, err := s.c.Store.Payment(ctx, id)
	if err != nil {
		return store.Payment{}, false, err
	}
	if p.Status == pay.Pending && (!p.Method.Manual() || p.ExternalRef == "") {
		return p, false, invalid("only a manual payment with a submitted reference can be confirmed by hand")
	}
	return s.decide(ctx, p, func() (bool, error) {
		_, changed, err := s.eng.Approve(ctx, id, by)
		return changed, err
	})
}

// Reject is an admin refusing a pending payment. Idempotent.
func (s *Service) Reject(ctx context.Context, id, by int64) (store.Payment, bool, error) {
	p, err := s.c.Store.Payment(ctx, id)
	if err != nil {
		return store.Payment{}, false, err
	}
	return s.decide(ctx, p, func() (bool, error) {
		_, changed, err := s.eng.Reject(ctx, id, by)
		return changed, err
	})
}

// decide runs one engine decision and reads the payment back.
func (s *Service) decide(ctx context.Context, p store.Payment, f func() (bool, error)) (store.Payment, bool, error) {
	if s.eng == nil {
		return p, false, errNoEngine
	}
	changed, err := f()
	if err != nil {
		return p, false, errOf(err)
	}
	out, err := s.c.Store.Payment(ctx, p.ID)
	return out, changed, err
}

// Refund returns a Stars payment through Telegram and takes the access back.
// Other methods are refunded outside the bot (revoke the subscription by hand).
func (s *Service) Refund(ctx context.Context, id, by int64) (store.Payment, bool, error) {
	p, err := s.c.Store.Payment(ctx, id)
	if err != nil {
		return store.Payment{}, false, err
	}
	if p.Status == pay.Refunded {
		return p, false, nil
	}
	if p.Method != pay.Stars || p.Status != pay.Confirmed || p.ExternalRef == "" || s.c.Stars == nil {
		return p, false, invalid("only a confirmed Stars payment can be refunded here")
	}
	if p.Kind == pay.KindTopup {
		// The credit comes back out of the wallet; refuse before Telegram
		// returns the money if it was already spent.
		if have, err := s.c.Store.WalletBalance(ctx, p.TelegramID, p.Currency); err == nil && have < p.AmountMinor {
			return p, false, invalid("the top-up was already spent")
		}
	}
	if err := s.c.Stars.RefundStarPayment(ctx, p.TelegramID, p.ExternalRef); err != nil {
		s.c.Log.Warn("refund stars", "payment", id, "err", err)
		return p, false, errors.New("Telegram did not accept the refund")
	}
	out, changed, err := s.c.Store.RefundPayment(ctx, id, by, s.c.Now())
	if errors.Is(err, store.ErrInvalid) {
		return out, false, fmt.Errorf("%w: %s", ErrInvalid, err.Error())
	}
	if changed {
		s.tell(ctx, out.TelegramID, "pay.refunded", s.paymentID(out), nil)
	}
	return out, changed, err
}

// RefundToWallet refunds a confirmed payment into the buyer's wallet and takes
// back what it granted. Idempotent.
func (s *Service) RefundToWallet(ctx context.Context, id, by int64) (store.Payment, bool, error) {
	out, changed, err := s.c.Store.RefundPaymentToWallet(ctx, id, by, s.c.Now())
	if errors.Is(err, store.ErrInvalid) {
		return out, false, fmt.Errorf("%w: %s", ErrInvalid, err.Error())
	}
	if err == nil && changed {
		s.tell(ctx, out.TelegramID, "wallet.returned", bottext.Values{"amount": Money(out.AmountMinor, out.Currency), "subject": subjectOf(out)}, nil)
	}
	return out, changed, err
}

// Grant gives a plan by hand.
func (s *Service) Grant(ctx context.Context, user, planID, by int64) (store.Payment, error) {
	p, err := s.c.Store.GrantPlan(ctx, user, planID, by, s.c.Now())
	if err == nil {
		s.notifyConfirmed(ctx, p)
	}
	return p, err
}
