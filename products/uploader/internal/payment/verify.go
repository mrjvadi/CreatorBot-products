package payment

import (
	"context"
	"errors"
	"time"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Outcome is the result of Verify.
type Outcome struct {
	Payment store.Payment
	// Paid is true when the payment is (now or already) confirmed.
	Paid    bool
	Changed bool
	// Message is a short sentence for the payer.
	Message string
}

// Verify asks the gateway whether a gateway payment was paid, and confirms it
// when so. user, when not 0, must own the payment. NOTHING the payer's
// browser sent is trusted: only what the engine stored when it opened the page.
func (s *Service) Verify(ctx context.Context, id, user int64) (Outcome, error) {
	p, err := s.c.Store.Payment(ctx, id)
	if err != nil {
		return Outcome{}, err
	}
	if (user != 0 && p.TelegramID != user) || !p.Method.Gateway() || s.eng == nil {
		return Outcome{}, ErrNotFound
	}
	switch p.Status {
	case pay.Confirmed:
		return Outcome{Payment: p, Paid: true, Message: s.words(ctx, "toast.paid")}, nil
	case pay.Rejected, pay.Refunded:
		return Outcome{Payment: p, Message: s.words(ctx, "toast.gate_dead")}, nil
	}
	got, err := s.eng.Check(ctx, id)
	switch {
	case errors.Is(err, payments.ErrBusy), errors.Is(err, payments.ErrDecided):
		return Outcome{Payment: p, Message: s.words(ctx, "toast.gate_pending")}, nil
	case errors.Is(err, payments.ErrState), errors.Is(err, payments.ErrNotFound):
		return Outcome{Payment: p, Message: s.words(ctx, "toast.gate_unsent")}, nil
	case err != nil:
		s.c.Log.Warn("gateway check", "method", p.Method, "payment", p.ID, "err", err)
		return Outcome{Payment: p}, errors.New("the gateway did not answer")
	}
	out, err := s.c.Store.Payment(ctx, id)
	if err != nil {
		return Outcome{}, err
	}
	res := Outcome{Payment: out}
	switch got.State {
	case payments.Paid:
		res.Paid, res.Changed, res.Message = true, true, s.words(ctx, "toast.paid_now")
	case payments.Held:
		res.Message = s.words(ctx, "toast.gate_held")
	case payments.Failed:
		res.Message = s.words(ctx, "toast.gate_dead")
	default:
		res.Message = s.words(ctx, "toast.gate_pending")
	}
	return res, nil
}

// words is a short answer for the payer, without styles.
func (s *Service) words(ctx context.Context, key string) string {
	return s.c.Texts.Words(ctx, key, nil)
}

// Throttle reports whether a public callback for id came too soon after the last.
func (s *Service) Throttle(id int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.c.Now()
	if t, ok := s.last[id]; ok && now.Sub(t) < 2*time.Second {
		return true
	}
	if len(s.last) > 5000 {
		s.last = map[int64]time.Time{}
	}
	s.last[id] = now
	return false
}

// HasPublicCallback reports whether gateway returns reach this instance
// (PRODUCT_PUBLIC_URL is set); otherwise the payer presses "I paid".
func (s *Service) HasPublicCallback() bool { return s.c.PublicURL != "" }
