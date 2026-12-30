package store

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/kit/referral"
)

// ── users ──────────────────────────────────────────────────────────────────

// User is one person who has talked to the bot.
type User struct {
	TelegramID  int64
	FirstSeenAt time.Time
	LastSeenAt  time.Time
	BlockedAt   time.Time // zero when reachable: the user's decision
	BannedAt    time.Time // zero when allowed: the admin's decision
	BannedBy    int64
	BanReason   string

	// Downloads is how many deliveries they have received. Filled by Users
	// and User; zero elsewhere.
	Downloads int
}

// Blocked reports whether the last thing Telegram said about this user is
// that they blocked the bot.
func (u User) Blocked() bool { return !u.BlockedAt.IsZero() }

// Banned reports whether an admin has shut this user out.
func (u User) Banned() bool { return !u.BannedAt.IsZero() }

const userColumns = `telegram_id, first_seen_at, last_seen_at, blocked_at, banned_at, banned_by, ban_reason`

func scanUser(row interface{ Scan(dest ...any) error }, u *User, extra ...any) error {
	var blocked, banned *time.Time
	var bannedBy *int64
	dest := []any{&u.TelegramID, &u.FirstSeenAt, &u.LastSeenAt, &blocked, &banned, &bannedBy, &u.BanReason}
	dest = append(dest, extra...)
	if err := row.Scan(dest...); err != nil {
		return err
	}
	u.BlockedAt, u.BannedAt = timeOrZero(blocked), timeOrZero(banned)
	if bannedBy != nil {
		u.BannedBy = *bannedBy
	}
	return nil
}

// TouchUser records that a user is here now and returns their row, so the
// caller learns in the same round trip whether they are banned. Called on
// every private message and callback; it clears a stale block, because a
// user who is talking to the bot has evidently unblocked it.
func (s *Store) TouchUser(ctx context.Context, telegramID int64) (User, error) {
	var u User
	err := scanUser(s.pool.QueryRow(ctx, `
		insert into users (telegram_id) values ($1)
		on conflict (instance_id, telegram_id) do update
		   set last_seen_at = now(), blocked_at = null, placeholder = false
		returning `+userColumns, telegramID), &u)
	return u, wrap("touch user", err)
}

// TouchInvitedUser is TouchUser for a /start that carries an invitation: the
// inviter is stored only if this call creates the row, the inviter is a user
// of this bot and is not the new one. An existing row is never changed.
func (s *Store) TouchInvitedUser(ctx context.Context, telegramID, inviter int64) error {
	_, err := s.pool.Exec(ctx, `
		insert into users (telegram_id, invited_by) values ($1, `+referral.InviterSQL(1, 2)+`)
		on conflict (instance_id, telegram_id) do nothing`, telegramID, inviter)
	return wrap("touch invited user", err)
}

// SlugTaken reports whether a code or a named link answers to the slug.
func (s *Store) SlugTaken(ctx context.Context, slug string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `select exists (select 1 from codes where slug = lower($1))
		or exists (select 1 from code_links where payload = lower($1))`, slug).Scan(&ok)
	return ok, wrap("slug taken", err)
}

// User reads one person, with their download count, or ErrNotFound.
func (s *Store) User(ctx context.Context, telegramID int64) (User, error) {
	var u User
	err := scanUser(s.pool.QueryRow(ctx, `
		select `+userColumns+`, (select count(*) from deliveries d where d.telegram_id = u.telegram_id)
		  from users u where telegram_id = $1`, telegramID), &u, &u.Downloads)
	return u, wrap("read user", err)
}

// BanUser shuts a person out. Someone the bot has never seen can be banned
// too — a placeholder row holds the ban, but it is not a member: it is not
// counted, not listed (except under the "banned" filter) and never a
// broadcast recipient. It becomes a normal row when the person first talks to
// the bot. Banning an admin is refused: remove them as admin first.
func (s *Store) BanUser(ctx context.Context, telegramID, by int64, reason string) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "user.ban", itoa(telegramID), reason)
		}
	}()
	if telegramID == 0 || by == 0 {
		return fmt.Errorf("a ban needs a user and an admin: %w", ErrInvalid)
	}
	var isAdmin bool
	if err := s.pool.QueryRow(ctx, `select exists (select 1 from admins where telegram_id = $1)`, telegramID).Scan(&isAdmin); err != nil {
		return wrap("ban user", err)
	}
	if isAdmin {
		return fmt.Errorf("this person is an admin; remove them as admin first: %w", ErrInvalid)
	}
	_, err := s.pool.Exec(ctx, `
		insert into users (telegram_id, banned_at, banned_by, ban_reason, placeholder) values ($1, now(), $2, $3, true)
		on conflict (instance_id, telegram_id) do update
		   set banned_at = now(), banned_by = excluded.banned_by, ban_reason = excluded.ban_reason`,
		telegramID, by, strings.TrimSpace(reason))
	return wrap("ban user", err)
}

// UnbanUser lifts a ban. ErrNotFound when there was none.
func (s *Store) UnbanUser(ctx context.Context, telegramID int64) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "user.unban", itoa(telegramID), "")
		}
	}()
	// A placeholder (never seen) has nothing left to keep once unbanned.
	del, err := s.pool.Exec(ctx, `
		delete from users where telegram_id = $1 and placeholder and banned_at is not null`, telegramID)
	if err != nil {
		return wrap("unban user", err)
	}
	if del.RowsAffected() > 0 {
		return nil
	}
	tag, err := s.pool.Exec(ctx, `
		update users set banned_at = null, banned_by = null, ban_reason = ''
		 where telegram_id = $1 and banned_at is not null`, telegramID)
	if err != nil {
		return wrap("unban user", err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("unban user", ErrNotFound)
	}
	return nil
}

// MarkBlocked records a 403 from Telegram. Broadcasts skip blocked users.
func (s *Store) MarkBlocked(ctx context.Context, telegramID int64) error {
	_, err := s.pool.Exec(ctx, `
		update users set blocked_at = now() where telegram_id = $1 and blocked_at is null`, telegramID)
	return wrap("mark blocked", err)
}

// UserStats is what the members page leads with.
type UserStats struct {
	Total     int
	Active7d  int
	Active30d int
	NewToday  int
	Blocked   int
	Banned    int
	// Reachable is who a broadcast would go to: members, not blocked, not banned.
	Reachable int
}

// UserStats counts. One query; the intervals are on the database clock,
// which is also the clock the rows were stamped on.
func (s *Store) UserStats(ctx context.Context) (UserStats, error) {
	var u UserStats
	err := s.pool.QueryRow(ctx, `
		select count(*) filter (where not placeholder),
		       count(*) filter (where not placeholder and last_seen_at  > now() - interval '7 days'),
		       count(*) filter (where not placeholder and last_seen_at  > now() - interval '30 days'),
		       count(*) filter (where not placeholder and first_seen_at > date_trunc('day', now())),
		       count(*) filter (where not placeholder and blocked_at is not null),
		       count(*) filter (where banned_at is not null),
		       count(*) filter (where not placeholder and blocked_at is null and banned_at is null)
		  from users`).Scan(&u.Total, &u.Active7d, &u.Active30d, &u.NewToday, &u.Blocked, &u.Banned, &u.Reachable)
	return u, wrap("user stats", err)
}

// UserFilter narrows a listing.
type UserFilter string

const (
	UsersAll     UserFilter = ""
	UsersBanned  UserFilter = "banned"
	UsersBlocked UserFilter = "blocked"
)

// Users lists people, most recently seen first, with how many files each has
// received. query, when set, matches a telegram id by prefix — the only
// thing there is to search. offset/limit page it.
func (s *Store) Users(ctx context.Context, query string, filter UserFilter, limit, offset int) ([]User, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	query = strings.TrimSpace(query)
	if query != "" {
		if _, err := strconv.ParseInt(query, 10, 64); err != nil {
			return []User{}, 0, nil // not an id; nothing can match
		}
	}
	where := ` where (not placeholder or $2 = 'banned') and ($1 = '' or telegram_id::text like $1 || '%')
	           and ($2 = '' or ($2 = 'banned' and banned_at is not null) or ($2 = 'blocked' and blocked_at is not null))`
	var total int
	if err := s.pool.QueryRow(ctx, `select count(*) from users`+where, query, string(filter)).Scan(&total); err != nil {
		return nil, 0, wrap("count users", err)
	}
	rows, err := s.pool.Query(ctx, `
		select `+userColumns+`, (select count(*) from deliveries d where d.telegram_id = users.telegram_id)
		  from users`+where+`
		 order by last_seen_at desc
		 limit $3 offset $4`, query, string(filter), limit, offset)
	if err != nil {
		return nil, 0, wrap("list users", err)
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		var u User
		if err := scanUser(rows, &u, &u.Downloads); err != nil {
			return nil, 0, wrap("list users", err)
		}
		out = append(out, u)
	}
	return out, total, wrap("list users", rows.Err())
}

// ── stats ──────────────────────────────────────────────────────────────────

// DeliveryStats counts files handed out.
type DeliveryStats struct {
	Today int
	D7    int
	D30   int
	Total int
}

// DeliveryStats counts.
func (s *Store) DeliveryStats(ctx context.Context) (DeliveryStats, error) {
	var d DeliveryStats
	err := s.pool.QueryRow(ctx, `
		select count(*) filter (where delivered_at > date_trunc('day', now())),
		       count(*) filter (where delivered_at > now() - interval '7 days'),
		       count(*) filter (where delivered_at > now() - interval '30 days'),
		       count(*)
		  from deliveries`).Scan(&d.Today, &d.D7, &d.D30, &d.Total)
	return d, wrap("delivery stats", err)
}

// DayCount is one day's deliveries.
type DayCount struct {
	Day   time.Time // midnight, database time zone
	Count int
}

// DeliveriesByDay returns one row per day for the last n days, including days
// with nothing, oldest first — a chart wants the zeros.
func (s *Store) DeliveriesByDay(ctx context.Context, days int) ([]DayCount, error) {
	if days <= 0 || days > 90 {
		days = 14
	}
	rows, err := s.pool.Query(ctx, `
		with days as (
			select generate_series(date_trunc('day', now()) - ($1 - 1) * interval '1 day',
			                       date_trunc('day', now()), interval '1 day') as day)
		select days.day, count(d.id)
		  from days
		  left join deliveries d on date_trunc('day', d.delivered_at) = days.day
		 group by days.day order by days.day`, days)
	if err != nil {
		return nil, wrap("deliveries by day", err)
	}
	defer rows.Close()
	out := []DayCount{}
	for rows.Next() {
		var c DayCount
		if err := rows.Scan(&c.Day, &c.Count); err != nil {
			return nil, wrap("deliveries by day", err)
		}
		out = append(out, c)
	}
	return out, wrap("deliveries by day", rows.Err())
}

// CodeCount is one code's deliveries over a period.
type CodeCount struct {
	Slug  string
	Title string
	Count int
}

// TopCodes lists the most delivered codes over the last n days.
func (s *Store) TopCodes(ctx context.Context, days, limit int) ([]CodeCount, error) {
	if days <= 0 {
		days = 30
	}
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows, err := s.pool.Query(ctx, `
		select c.slug, c.title, count(*)
		  from deliveries d join codes c on c.id = d.code_id
		 where d.delivered_at > now() - $1 * interval '1 day'
		 group by c.slug, c.title
		 order by count(*) desc, c.slug
		 limit $2`, days, limit)
	if err != nil {
		return nil, wrap("top codes", err)
	}
	defer rows.Close()
	out := []CodeCount{}
	for rows.Next() {
		var c CodeCount
		if err := rows.Scan(&c.Slug, &c.Title, &c.Count); err != nil {
			return nil, wrap("top codes", err)
		}
		out = append(out, c)
	}
	return out, wrap("top codes", rows.Err())
}

// CodeStats counts codes.
type CodeStats struct {
	Total   int
	Enabled int
	Files   int
}

// CodeStats counts.
func (s *Store) CodeStats(ctx context.Context) (CodeStats, error) {
	var c CodeStats
	err := s.pool.QueryRow(ctx, `
		select (select count(*) from codes),
		       (select count(*) from codes where enabled and (expires_at is null or expires_at > now())),
		       (select count(*) from code_items)`).Scan(&c.Total, &c.Enabled, &c.Files)
	return c, wrap("code stats", err)
}
