package store

import "context"

// CountUsers is this instance's users, for /healthz (row security keeps the
// count to the instance).
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `select count(*) from users where not placeholder`).Scan(&n)
	return n, wrap("count users", err)
}
