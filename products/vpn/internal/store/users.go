package store

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// User is a customer of the bot.
type User struct {
	TelegramID   int64
	Username     string
	JoinedAt     time.Time
	Blocked      bool
	Phone        string
	ServiceCount int
	LastSeen     *time.Time // nil: never, or before this was recorded
	BotBlocked   bool       // they blocked the bot
	InvitedBy    int64      // 0: nobody
	InviterName  string
}

// EnsureUser records a customer on first contact and keeps their @username
// current. created tells the caller it is the first /start.
func (s *Store) EnsureUser(ctx context.Context, id int64, username string) (u User, created bool, err error) {
	username = strings.TrimPrefix(strings.TrimSpace(username), "@")
	if len(username) > 64 {
		username = username[:64]
	}
	err = s.pool.QueryRow(ctx, `
		insert into users (telegram_id, tg_username) values ($1, $2)
		on conflict (instance_id, telegram_id) do update set tg_username = case when $2 = '' then users.tg_username else $2 end
		returning telegram_id, tg_username, joined_at, blocked, phone, (xmax = 0)`, id, username).
		Scan(&u.TelegramID, &u.Username, &u.JoinedAt, &u.Blocked, &u.Phone, &created)
	return u, created, wrap("ensure user", err)
}

const userCols = `u.telegram_id, u.tg_username, u.joined_at, u.blocked, u.phone,
	(select count(*) from services s where s.instance_id = u.instance_id and s.user_id = u.telegram_id and s.status <> 'removed'),
	u.last_seen_at, u.bot_blocked_at is not null, coalesce(u.invited_by, 0),
	coalesce((select i.tg_username from users i where i.instance_id = u.instance_id and i.telegram_id = u.invited_by), '')`

func scanUser(r pgx.Row) (User, error) {
	var u User
	err := r.Scan(&u.TelegramID, &u.Username, &u.JoinedAt, &u.Blocked, &u.Phone, &u.ServiceCount,
		&u.LastSeen, &u.BotBlocked, &u.InvitedBy, &u.InviterName)
	return u, err
}

// User returns one customer or ErrNotFound.
func (s *Store) User(ctx context.Context, id int64) (User, error) {
	u, err := scanUser(s.pool.QueryRow(ctx, `select `+userCols+` from users u where u.telegram_id = $1`, id))
	return u, wrap("user", err)
}

// Users lists customers newest first. query matches the id or the @username
// (a part of it); before is a keyset cursor on the join time (zero = newest).
func (s *Store) Users(ctx context.Context, query string, before time.Time, limit int) ([]User, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if before.IsZero() {
		before = time.Now().Add(24 * time.Hour)
	}
	query = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(query), "@"))
	rows, err := s.pool.Query(ctx, `select `+userCols+` from users u
		where u.joined_at < $1 and ($2 = '' or u.telegram_id::text = $2 or lower(u.tg_username) like '%' || replace(replace($2, '%', ''), '_', '') || '%')
		order by u.joined_at desc, u.telegram_id desc limit $3`, before, query, limit)
	if err != nil {
		return nil, wrap("users", err)
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, wrap("users", err)
		}
		out = append(out, u)
	}
	return out, wrap("users", rows.Err())
}

// SetBlocked stops (or restores) a customer's use of the bot.
func (s *Store) SetBlocked(ctx context.Context, id int64, blocked bool) error {
	tag, err := s.pool.Exec(ctx, `update users set blocked = $2 where telegram_id = $1`, id, blocked)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return wrap("set blocked", err)
}

// SetFirstName keeps the name Telegram gave with the customer's last message,
// for the texts that greet by name outside a conversation.
func (s *Store) SetFirstName(ctx context.Context, id int64, name string) error {
	if r := []rune(name); len(r) > 64 {
		name = string(r[:64])
	}
	_, err := s.pool.Exec(ctx, `update users set first_name = $2 where telegram_id = $1 and first_name <> $2`, id, name)
	return wrap("set first name", err)
}

// Greeting is what a text may call a customer by.
func (s *Store) Greeting(ctx context.Context, id int64) (firstName, username string, err error) {
	err = s.pool.QueryRow(ctx, `select first_name, tg_username from users where telegram_id = $1`, id).Scan(&firstName, &username)
	return firstName, username, wrap("greeting", err)
}
