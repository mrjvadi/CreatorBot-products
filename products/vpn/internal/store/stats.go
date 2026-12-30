package store

import (
	"context"
	"time"
)

// SalesSince is what customers paid for finished orders since t, per currency
// (minor units). Wallet top-ups are not sales: the money is only parked.
func (s *Store) SalesSince(ctx context.Context, since time.Time) (map[string]int64, error) {
	return s.sums(ctx, "sales", `select currency, coalesce(sum(amount_minor), 0) from orders
		where status = 'fulfilled' and kind <> 'topup' and created_at >= $1 group by currency`, since)
}

// WalletHeld is the sum of every customer's balance, per currency: what the
// shop owes its customers.
func (s *Store) WalletHeld(ctx context.Context) (map[string]int64, error) {
	return s.sums(ctx, "wallet totals", `select currency, coalesce(sum(balance), 0) from wallet_balances group by currency`)
}

func (s *Store) sums(ctx context.Context, what, query string, args ...any) (map[string]int64, error) {
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, wrap(what, err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var cur string
		var sum int64
		if err := rows.Scan(&cur, &sum); err != nil {
			return nil, wrap(what, err)
		}
		out[cur] = sum
	}
	return out, wrap(what, rows.Err())
}
