// Package store is one platform bot's rows. A Store is opened for one bot and
// the database shows it nothing else.
package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/pgstore"
)

// Store is one bot's tenant.
type Store struct {
	pgstore.SettingsTable
	pool  *pgxpool.Pool
	locks *forcejoin.Store
}

// Locks is the forced-join channels of the bot.
func (s *Store) Locks() forcejoin.Repo { return s.locks }

// Pool is the tenant's connections, for the report tables.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// Open connects as bot.
func Open(ctx context.Context, dsn, bot string) (*Store, error) {
	pool, err := pgstore.Open(ctx, dsn, pgstore.Tenant{
		Setting: "platformbots.instance", IdentityFunc: "platformbots_current_instance()", ID: bot, MaxConns: 4,
	})
	if err != nil {
		return nil, err
	}
	locks, err := forcejoin.NewStore(pool, forcejoin.Schema{Table: "join_locks", Source: "source", Position: "position", CreatedBy: "created_by"})
	if err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{SettingsTable: pgstore.SettingsTable{Pool: pool}, pool: pool, locks: locks}, nil
}

// Close releases the connections.
func (s *Store) Close() { s.pool.Close() }

// Ping checks the database.
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// unknownTime is how a time the older records do not say is stored: Go's zero
// time.
const unknownTime = `'0001-01-01 00:00:00+00'::timestamptz`

// Seen records a real use of the bot: it clears the "from history" mark, and
// then the first time seen is this one if it is earlier.
func (s *Store) Seen(ctx context.Context, user int64, at time.Time) error {
	_, err := s.pool.Exec(ctx, `
		insert into users (user_id, first_seen, last_seen) values ($1, $2, $2)
		on conflict (instance_id, user_id) do update set
		    first_seen = least(nullif(users.first_seen, `+unknownTime+`), excluded.first_seen),
		    last_seen = case when users.from_history then excluded.last_seen else greatest(users.last_seen, excluded.last_seen) end,
		    from_history = false, blocked_at = null`, user, at)
	return pgstore.Wrap("seen", err)
}

// Past is a person known from the platform's older records; a time is zero
// when the records do not say.
type Past struct {
	User        int64
	First, Last time.Time
}

// ImportHistory adds the people not known yet, marked from history, and
// returns how many were new.
func (s *Store) ImportHistory(ctx context.Context, people []Past) (int, error) {
	batch := &pgx.Batch{}
	for _, p := range people {
		batch.Queue(`insert into users (user_id, first_seen, last_seen, from_history) values ($1, $2, $3, true)
			on conflict (instance_id, user_id) do nothing`, p.User, p.First, p.Last)
	}
	added := 0
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		r := tx.SendBatch(ctx, batch)
		for range people {
			tag, err := r.Exec()
			if err != nil {
				_ = r.Close()
				return err
			}
			added += int(tag.RowsAffected())
		}
		return r.Close()
	})
	return added, pgstore.Wrap("import history", err)
}

// Counts keeps the two groups apart: who has used the bot, and who is only
// known from history.
type Counts struct {
	Users    int `json:"users"`
	Active30 int `json:"active_30d"`
	New7     int `json:"new_7d"`
	History  int `json:"history"`
	// Reachable and ReachableAll are who a message would be tried for:
	// without and with the people from history. Blocked is who it will not.
	Reachable    int `json:"reachable"`
	ReachableAll int `json:"reachable_all"`
	Blocked      int `json:"blocked"`
}

// Counts reads the totals at now.
func (s *Store) Counts(ctx context.Context, now time.Time) (Counts, error) {
	var c Counts
	err := s.pool.QueryRow(ctx, `
		select count(*) filter (where not from_history),
		       count(*) filter (where not from_history and last_seen >= $1),
		       count(*) filter (where not from_history and first_seen >= $2),
		       count(*) filter (where from_history),
		       count(*) filter (where not from_history and blocked_at is null),
		       count(*) filter (where blocked_at is null),
		       count(*) filter (where blocked_at is not null)
		  from users`, now.AddDate(0, 0, -30), now.AddDate(0, 0, -7)).
		Scan(&c.Users, &c.Active30, &c.New7, &c.History, &c.Reachable, &c.ReachableAll, &c.Blocked)
	return c, pgstore.Wrap("counts", err)
}

// User is one row of the users page; a time nobody knows is null.
type User struct {
	ID          int64      `json:"id"`
	FirstSeen   *time.Time `json:"first_seen"`
	LastSeen    *time.Time `json:"last_seen"`
	FromHistory bool       `json:"from_history"`
	Blocked     bool       `json:"blocked"`
}

// Users lists one group, the latest first; id finds one person in either.
// total is the size of what was asked for.
func (s *Store) Users(ctx context.Context, history bool, id int64, limit, offset int) (items []User, total int, err error) {
	const where = ` from users where case when $2::bigint > 0 then user_id = $2 else from_history = $1 end`
	if err := s.pool.QueryRow(ctx, `select count(*)`+where, history, id).Scan(&total); err != nil {
		return nil, 0, pgstore.Wrap("users", err)
	}
	rows, err := s.pool.Query(ctx, `select user_id, nullif(first_seen, `+unknownTime+`), nullif(last_seen, `+unknownTime+`), from_history, blocked_at is not null`+where+`
		order by users.last_seen desc, user_id limit $3 offset $4`, history, id, limit, offset)
	if err != nil {
		return nil, 0, pgstore.Wrap("users", err)
	}
	items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[User])
	if items == nil {
		items = []User{}
	}
	return items, total, pgstore.Wrap("users", err)
}

// Audit records what an operator changed.
func (s *Store) Audit(ctx context.Context, actor int64, action, detail string) error {
	_, err := s.pool.Exec(ctx, `insert into audit (actor, action, detail) values ($1, $2, $3)`, actor, action, detail)
	return pgstore.Wrap("audit", err)
}

// Blocked records that the person cannot be reached.
func (s *Store) Blocked(ctx context.Context, user int64) error {
	_, err := s.pool.Exec(ctx, `update users set blocked_at = coalesce(blocked_at, now()) where user_id = $1`, user)
	return pgstore.Wrap("blocked", err)
}

// Tested reports whether this very message has reached this operator as a
// test.
func (s *Store) Tested(ctx context.Context, operator int64, text, buttonTitle, buttonURL string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `select exists (select 1 from broadcasts where audience = 'test' and created_by = $1
		and text = $2 and button_title = $3 and button_url = $4 and sent > 0)`, operator, text, buttonTitle, buttonURL).Scan(&ok)
	return ok, pgstore.Wrap("tested", err)
}
