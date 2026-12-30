package sales

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/kit/bottext"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// ── paying ────────────────────────────────────────────────────────────────

// SubmitReceipt attaches the receipt photo to the payer's card payment and
// shows it to the admins.
func (s *Sales) SubmitReceipt(ctx context.Context, paymentID, user int64, fileID, uniqueID, kind string) (store.Payment, error) {
	if fileID == "" || uniqueID == "" || (kind != "photo" && kind != "document") {
		return store.Payment{}, ErrAmount
	}
	_, err := s.eng.SubmitReceipt(ctx, paymentID, user, fileID, uniqueID, kind)
	switch {
	case errors.Is(err, payments.ErrDuplicate):
		return store.Payment{}, ErrDuplicate
	case errors.Is(err, payments.ErrNotFound), errors.Is(err, payments.ErrState):
		return store.Payment{}, ErrNotYours
	case err != nil:
		return store.Payment{}, err
	}
	return s.st.Payment(ctx, paymentID)
}

// decided reads the row of an engine decision and records who made it.
func (s *Sales) decided(ctx context.Context, paymentID, by int64, action string, changed bool, err error) (store.Payment, bool, error) {
	if err != nil {
		return store.Payment{}, false, store.PayError(err)
	}
	p, err := s.st.Payment(ctx, paymentID)
	if err == nil && changed && by != 0 {
		s.audit(ctx, by, action, paymentID, map[string]any{"amount": p.Amount, "currency": p.Currency, "user": p.UserID})
	}
	return p, changed, err
}

// Approve is an admin accepting a card payment. A top-up credits the wallet;
// anything else is fulfilled. Idempotent: a second approval changes nothing.
func (s *Sales) Approve(ctx context.Context, paymentID, by int64) (store.Payment, bool, error) {
	_, changed, err := s.eng.Approve(ctx, paymentID, by)
	return s.decided(ctx, paymentID, by, "payment.approve", changed, err)
}

func (s *Sales) afterApproved(ctx context.Context, p store.Payment) {
	if p.OrderKind == store.KindTopup {
		bal, _ := s.st.WalletBalance(ctx, p.UserID, p.Currency)
		to := s.note.Speaking(ctx, p.UserID)
		s.note.Tell(to, p.UserID, moneyNote(to, "wallet.charged", p.Amount, p.Currency, bal))
		return
	}
	// an order that ended meanwhile (expired, or replaced by a discounted one)
	// was not paid: the money went to the wallet, and the customer is told
	if o, err := s.st.Order(ctx, p.OrderID); err == nil && o.Status == store.OrderCancelled {
		bal, _ := s.st.WalletBalance(ctx, p.UserID, p.Currency)
		to := s.note.Speaking(ctx, p.UserID)
		s.note.Tell(to, p.UserID, moneyNote(to, "wallet.order_closed", p.Amount, p.Currency, bal))
		return
	}
	if _, err := s.Complete(ctx, p.OrderID); err != nil {
		s.log.Warn("complete after approval", "order", p.OrderID, "err", err)
	}
}

// Reject is an admin refusing a card payment.
func (s *Sales) Reject(ctx context.Context, paymentID, by int64) (store.Payment, bool, error) {
	_, changed, err := s.eng.Reject(ctx, paymentID, by)
	return s.decided(ctx, paymentID, by, "payment.reject", changed, err)
}

func (s *Sales) audit(ctx context.Context, by int64, action string, id int64, detail map[string]any) {
	if err := s.st.Audit(ctx, by, action, fmt.Sprintf("payment:%d", id), detail); err != nil {
		s.log.Error("audit line lost", "action", action, "payment", id, "err", err)
	}
}

// PreCheckout answers Telegram's «may this Stars payment go ahead?»: yes only
// for the payer's own open Stars payment, at the amount asked, for an order
// still open at that price.
func (s *Sales) PreCheckout(ctx context.Context, from int64, currency string, total int64, payload string) bool {
	return s.eng.PreCheckout(ctx, from, currency, total, payload)
}

// StarsPaid records a Stars payment Telegram says succeeded and does the
// work. A receipt that matches nothing is reported to the admins (the stars
// are theirs to refund), never silently dropped. Idempotent per charge id.
func (s *Sales) StarsPaid(ctx context.Context, from int64, currency string, total int64, payload, charge string) {
	p, _, err := s.eng.StarsPaid(ctx, from, currency, total, payload, charge)
	switch {
	case errors.Is(err, payments.ErrNotFound):
		s.note.NotifyAdmins(ctx, func(ctx context.Context) string {
			return lang.T(ctx, "admin.stars_unmatched", kitlang.V{"user": strconv.FormatInt(from, 10),
				"stars": strconv.FormatInt(total, 10), "charge": texts.Esc(charge)})
		})
	case err != nil:
		s.log.Error("stars payment not recorded", "payment", p.ID, "err", err)
		code := payload
		if id, ok := strings.CutPrefix(payload, "pay:"); ok {
			if n, perr := strconv.ParseInt(id, 10, 64); perr == nil {
				code = s.st.PaymentCode(n)
			}
		}
		s.note.NotifyAdmins(ctx, func(ctx context.Context) string {
			return lang.T(ctx, "admin.stars_unrecorded", kitlang.V{"user": strconv.FormatInt(from, 10),
				"charge": texts.Esc(charge), "payment": code})
		})
	}
}

// moneyNote says where money went: how much, and what the wallet holds now.
func moneyNote(ctx context.Context, key string, amount int64, currency string, balance int64) botcopy.Note {
	return botcopy.Note{Key: key, Values: bottext.Values{
		"amount": texts.Money(ctx, amount, currency), "balance": texts.Money(ctx, balance, currency)}}
}
