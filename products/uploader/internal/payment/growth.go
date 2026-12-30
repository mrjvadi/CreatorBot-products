package payment

import (
	"context"
	"errors"
	"time"

	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

// Discount codes on what the uploader sells. An unpaid attempt keeps a code's
// use only so long: HoldFor, or GatewayHoldFor for a gateway, which is asked
// first. A gateway payment that was never verified is returned to the payer by
// the gateway itself, so giving one up cannot keep their money.
const (
	HoldFor        = 2 * time.Hour
	GatewayHoldFor = 24 * time.Hour
)

type growthStore interface {
	SettingsByKeys(ctx context.Context, keys []string) (map[string]string, error)
	ItemPrice(ctx context.Context, kind pay.Kind, planID, seriesID int64, codeID string) (int64, pay.Currency, error)
	HeldPayments(ctx context.Context, user int64, codeID int, olderThan time.Time) ([]store.Payment, error)
	HasLiveDiscount(ctx context.Context, now time.Time) (bool, error)
	Quote(ctx context.Context, ref discount.Ref, o discount.Order, now time.Time) (discount.Quote, error)
	Try(ctx context.Context, user int64, now time.Time, f func() error) error
	Select(ctx context.Context, user int64, target string, codeID int) error
	Selected(ctx context.Context, user int64, target string) (int, error)
}

// Switched reports whether the owner turned a capability on (switches).
func (s *Service) Switched(ctx context.Context, key string) bool {
	return switches.On(ctx, s.c.Store, s.c.Log, key)
}

// DiscountOffered reports whether a screen should offer to enter a code.
func (s *Service) DiscountOffered(ctx context.Context) bool {
	if !s.Switched(ctx, switches.Discounts) {
		return false
	}
	ok, err := s.c.Store.HasLiveDiscount(ctx, s.c.Now())
	if err != nil {
		s.c.Log.Warn("discount codes unreadable", "err", err)
	}
	return ok
}

func (s *Service) quote(ctx context.Context, user int64, codeID int, price int64, cur pay.Currency) (discount.Quote, error) {
	if !s.Switched(ctx, switches.Discounts) {
		return discount.Quote{}, discount.ErrUnknown
	}
	return s.c.Store.Quote(ctx, discount.Ref{ID: codeID}, discount.Order{User: user, Base: price, Currency: string(cur)}, s.c.Now())
}

// ApplyCode remembers the typed code for the item named target, when the code
// takes it. The discount package's errors say why it is refused; guessing is
// limited.
func (s *Service) ApplyCode(ctx context.Context, user int64, target string, subj pay.Subject, code string) error {
	if !s.Switched(ctx, switches.Discounts) {
		return discount.ErrUnknown
	}
	s.giveUpCode(ctx, user, code)
	var q discount.Quote
	err := s.c.Store.Try(ctx, user, s.c.Now(), func() error {
		var err error
		q, err = s.c.Store.Quote(ctx, discount.Ref{Code: code},
			discount.Order{User: user, Base: subj.Amount, Currency: string(subj.Currency)}, s.c.Now())
		return err
	})
	if err != nil {
		return err
	}
	return s.c.Store.Select(ctx, user, target, q.ID)
}

// AppliedCode is what the code the user applied to target makes of subj; a
// zero quote when none was applied.
func (s *Service) AppliedCode(ctx context.Context, user int64, target string, subj pay.Subject) (discount.Quote, error) {
	id, err := s.c.Store.Selected(ctx, user, target)
	if err != nil {
		return discount.Quote{}, err
	}
	if id == 0 {
		return discount.Quote{}, discount.ErrUnknown
	}
	s.giveUpHeld(ctx, user, id)
	return s.quote(ctx, user, id, subj.Amount, subj.Currency)
}

// giveUpCode drops the user's unpaid attempts holding the typed code, so an
// abandoned one does not use up their allowance.
func (s *Service) giveUpCode(ctx context.Context, user int64, code string) {
	held, err := s.c.Store.HeldPayments(ctx, user, 0, s.c.Now())
	if err != nil {
		s.c.Log.Warn("held payments", "err", err)
		return
	}
	for _, p := range held {
		if p.DiscountCode == discount.NormalizeCode(code) {
			s.giveUp(ctx, p)
		}
	}
}

func (s *Service) giveUpHeld(ctx context.Context, user int64, codeID int) {
	held, err := s.c.Store.HeldPayments(ctx, user, codeID, s.c.Now())
	if err != nil {
		s.c.Log.Warn("held payments", "err", err)
		return
	}
	for _, p := range held {
		s.giveUp(ctx, p)
	}
}

// giveUp closes an unpaid attempt, which gives its code's use back, and reports
// whether it did. A gateway is asked first: a paid one is confirmed instead,
// and one that does not answer is left alone.
func (s *Service) giveUp(ctx context.Context, p store.Payment) bool {
	if s.eng == nil {
		return false
	}
	if p.Method.Gateway() {
		out, err := s.Verify(ctx, p.ID, 0)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return false
		}
		if out.Payment.Status != pay.Pending {
			return false
		}
	}
	_, changed, err := s.eng.Close(ctx, p.ID, 0)
	if err != nil {
		s.c.Log.Warn("give up a held payment", "payment", p.ID, "err", err)
	}
	return changed
}

// ExpireHeld gives back the uses of attempts that were never paid.
func (s *Service) ExpireHeld(ctx context.Context) {
	now := s.c.Now()
	held, err := s.c.Store.HeldPayments(ctx, 0, 0, now.Add(-HoldFor))
	if err != nil {
		s.c.Log.Warn("held payments", "err", err)
		return
	}
	for _, p := range held {
		if p.Method.Gateway() && p.CreatedAt.After(now.Add(-GatewayHoldFor)) {
			continue
		}
		if s.giveUp(ctx, p) {
			s.tell(ctx, p.TelegramID, "pay.expired", s.paymentID(p), nil)
		}
	}
}
