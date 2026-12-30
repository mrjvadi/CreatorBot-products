package store

import "github.com/mrjvadi/products/kit/forcejoin"

// Locks is the forced-join table (kit/forcejoin).
func (s *Store) Locks() (*forcejoin.Store, error) {
	return forcejoin.NewStore(s.pool, forcejoin.Schema{Table: "locks", Source: "link_source", Position: "position"})
}
