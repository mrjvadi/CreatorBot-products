package store

import (
	"context"
	"time"
)

// What a lock did (0004): per chat, who was sent there, who joined, who is
// still in. The bot writes one row per check; the panel reads counts.

// RecordMembership remembers what Telegram said about one person in one
// chat. joined_at is set the first time they are seen as a member and never
// cleared, so someone who joins, takes the file and leaves is counted as
// "joined, then left" rather than as never having come.
func (s *Store) RecordMembership(ctx context.Context, chatID, telegramID int64, member bool, at time.Time) error {
	_, err := s.pool.Exec(ctx, `
		insert into memberships (chat_id, telegram_id, member, checked_at, joined_at, first_seen)
		values ($1, $2, $3, $4::timestamptz, case when $3::boolean then $4::timestamptz end, $4::timestamptz)
		on conflict (instance_id, chat_id, telegram_id) do update
		   set member = excluded.member,
		       checked_at = excluded.checked_at,
		       joined_at = coalesce(memberships.joined_at, excluded.joined_at)`,
		chatID, telegramID, member, at)
	return wrap("record membership", err)
}

// LockStats is how one lock performed.
type LockStats struct {
	// Sent is how many people were asked to join: every person checked.
	Sent int
	// Joined is how many were ever seen as a member.
	Joined int
	// Inside is how many the last check found still in the chat.
	Inside int
}

// Left is how many joined and are no longer there.
func (l LockStats) Left() int { return l.Joined - l.Inside }

// LockStatsFor counts, per chat, for the chats given. A chat with no rows
// is present in the map with zeros, so the caller never has to special-case
// a lock nobody has hit yet.
func (s *Store) LockStatsFor(ctx context.Context, chats []int64) (map[int64]LockStats, error) {
	out := make(map[int64]LockStats, len(chats))
	for _, c := range chats {
		out[c] = LockStats{}
	}
	if len(chats) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		select chat_id,
		       count(*),
		       count(*) filter (where joined_at is not null),
		       count(*) filter (where member)
		  from memberships
		 where chat_id = any($1)
		 group by chat_id`, chats)
	if err != nil {
		return nil, wrap("lock stats", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			chat int64
			st   LockStats
		)
		if err := rows.Scan(&chat, &st.Sent, &st.Joined, &st.Inside); err != nil {
			return nil, wrap("lock stats", err)
		}
		out[chat] = st
	}
	return out, wrap("lock stats", rows.Err())
}
