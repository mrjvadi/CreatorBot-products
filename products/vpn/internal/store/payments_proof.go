package store

import (
	"context"
	"time"
)

// unproven matches the card payments of user $1 that still wait for a receipt.
const unproven = `p.method = 'card' and p.status = 'pending' and p.receipt_file_id is null
	and p.order_id in (select o.id from orders o where o.user_id = $1)`

// AwaitingProof is the user's newest card payment since that time that has no
// receipt and was not declined.
func (s *Store) AwaitingProof(ctx context.Context, user int64, since time.Time) (Payment, error) {
	p, err := s.scanPayment(s.pool.QueryRow(ctx, `select `+paymentCols+paymentFrom+`
		where `+unproven+` and not p.proof_declined and p.created_at >= $2
		order by p.id desc limit 1`, user, since))
	return p, wrap("payment awaiting proof", err)
}

// DeclineProof records that what the user sent was not a receipt: none of the
// payments waiting now is asked about again. AskProofAgain undoes it.
func (s *Store) DeclineProof(ctx context.Context, user int64) error {
	_, err := s.pool.Exec(ctx, `update payments p set proof_declined = true where `+unproven, user)
	return wrap("decline proof", err)
}

// AskProofAgain lets the user's next picture be asked about again.
func (s *Store) AskProofAgain(ctx context.Context, user int64) error {
	_, err := s.pool.Exec(ctx, `update payments p set proof_declined = false
		where p.proof_declined and `+unproven, user)
	return wrap("ask proof again", err)
}
