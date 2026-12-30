package store

import "context"

// LatestPayments is the newest payment of each of a user's orders that has
// one; another user's order is not in the answer.
func (s *Store) LatestPayments(ctx context.Context, user int64, orders []int64) (map[int64]Payment, error) {
	rows, err := s.pool.Query(ctx, `select distinct on (p.order_id) `+paymentCols+paymentFrom+`
		where o.user_id = $1::bigint and p.order_id = any($2::bigint[]) order by p.order_id, p.id desc`, user, orders)
	if err != nil {
		return nil, wrap("latest payments", err)
	}
	defer rows.Close()
	out := map[int64]Payment{}
	for rows.Next() {
		p, err := s.scanPayment(rows)
		if err != nil {
			return nil, wrap("latest payments", err)
		}
		out[p.OrderID] = p
	}
	return out, wrap("latest payments", rows.Err())
}
