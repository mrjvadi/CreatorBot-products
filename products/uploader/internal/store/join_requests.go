package store

import "context"

// Join requests of the chats whose lock accepts a request (0025) are kept by
// forcejoin.RequestStore, embedded in Store. A request is not a membership: it
// never counts toward a member cap or a joined number.

// JoinRequestCounts is, per chat, how many asked and were not seen joining.
func (s *Store) JoinRequestCounts(ctx context.Context, chats []int64) (map[int64]int, error) {
	out := make(map[int64]int, len(chats))
	rows, err := s.pool.Query(ctx, `select chat_id, count(*) from lock_join_requests
		where chat_id = any($1) and not joined group by chat_id`, chats)
	if err != nil {
		return nil, wrap("count join requests", err)
	}
	defer rows.Close()
	for rows.Next() {
		var chat int64
		var n int
		if err := rows.Scan(&chat, &n); err != nil {
			return nil, wrap("count join requests", err)
		}
		out[chat] = n
	}
	return out, wrap("count join requests", rows.Err())
}
