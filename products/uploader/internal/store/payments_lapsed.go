package store

import (
	"context"
	"time"
)

// A pending payment that holds a discount code is closed after a while so the
// code can be used by someone else. Money the payer sent for it can still
// arrive: these statements put such a payment back in front of whoever decides
// it, marked, at the amount the payer was shown.

// unproven is an attempt money may still be on its way to: open, or closed to
// free its code, with no receipt or hash.
const unproven = `external_ref = '' and receipt_file_id is null
	and (status = 'pending' or (status = 'failed' and discount_code <> ''))`

// AwaitingProof is the user's newest attempt of one of these manual methods a
// receipt or hash sent out of the blue could belong to; ErrNotFound when there
// is none since the given time, or the user has said no.
func (s *Store) AwaitingProof(ctx context.Context, user int64, methods []string, since time.Time) (Payment, error) {
	p, err := scanPayment(s.pool.QueryRow(ctx, `select `+paymentColumns+paymentFrom+`
		where p.telegram_id = $1 and p.method = any($2) and p.created_at >= $3 and not p.proof_declined
		  and p.external_ref = '' and p.receipt_file_id is null
		  and (p.status = 'pending' or (p.status = 'failed' and p.discount_code <> ''))
		order by p.id desc limit 1`, user, methods, since))
	return p, wrap("payment awaiting proof", err)
}

// DeclineProof records that what the user sent was not a receipt: none of the
// attempts open now is asked about again. AskProofAgain undoes it.
func (s *Store) DeclineProof(ctx context.Context, user int64) error {
	_, err := s.pool.Exec(ctx, `update payments set proof_declined = true where telegram_id = $1 and `+unproven, user)
	return wrap("decline proof", err)
}

// AskProofAgain lets the user's next receipt be asked about again.
func (s *Store) AskProofAgain(ctx context.Context, user int64) error {
	_, err := s.pool.Exec(ctx, `update payments set proof_declined = false where telegram_id = $1 and proof_declined`, user)
	return wrap("ask proof again", err)
}
