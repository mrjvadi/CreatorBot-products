package payment

import (
	"context"
	"html"
	"strconv"
	"strings"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/paymsg"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// An attempt closed to free its discount code can still be paid: a card
// transfer whose receipt comes late, a gateway page left open, a Stars receipt.
// The money is never turned away.

// givenUp reports whether p is a discounted attempt that was closed unpaid.
func givenUp(p store.Payment) bool { return p.Status == pay.Failed && p.DiscountCode != "" }

// takesProof reports whether a receipt or a hash may still be attached to p.
func takesProof(p store.Payment) bool {
	return p.Status == pay.Pending || (givenUp(p) && p.ExternalRef == "" && p.ReceiptFileID == "")
}

// LooksLikeHash reports whether a message could be a transaction hash.
func LooksLikeHash(s string) bool { return hashRe.MatchString(strings.TrimSpace(s)) }

// AwaitingProof is the manual payment a receipt (photo true) or a transaction
// hash sent outside the payment step could belong to; ErrNotFound when the user
// has none. The user is asked before it is attached.
func (s *Service) AwaitingProof(ctx context.Context, user int64, photo bool) (store.Payment, error) {
	methods := []string{string(pay.TONWal), string(pay.TRONWal)}
	if photo {
		methods = []string{string(pay.Card)}
	}
	return s.c.Store.AwaitingProof(ctx, user, methods, s.c.Now().Add(-paymsg.ProofWindow))
}

// DeclineProof remembers that what the user sent was not a receipt.
func (s *Service) DeclineProof(ctx context.Context, user int64) error {
	return s.c.Store.DeclineProof(ctx, user)
}

// AskProofAgain asks about the user's next receipt after a no.
func (s *Service) AskProofAgain(ctx context.Context, user int64) error {
	return s.c.Store.AskProofAgain(ctx, user)
}

// noticeLate tells the admins that money arrived after an attempt was closed.
func (s *Service) noticeLate(ctx context.Context, p store.Payment) {
	text := say("admin.lapsed", kitlang.V{"id": s.Code(p.ID), "user": strconv.FormatInt(p.TelegramID, 10),
		"amount": html.EscapeString(Money(p.AmountMinor, p.Currency))})
	s.reviewers(ctx, func(chat int64) { s.notify(ctx, chat, text, nil) })
}
