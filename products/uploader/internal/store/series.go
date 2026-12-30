package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/pay"
)

// Series (0023): a folder sold as a multi-episode set. Its episodes are the
// codes of the folder and of the folders below it, so adding an episode is the
// ordinary "create a code in the season folder".

// subtreeSQL is the folder ids of series $2's folder and everything below it.
const subtreeSQL = `array(with recursive t as (
		select folder_id as id from series where id = $2
		union all select f.id from folders f join t on f.parent_id = t.id) select id from t)`

// subtreeOf is subtreeSQL for the series id in placeholder p ("$1").
func subtreeOf(p string) string { return strings.ReplaceAll(subtreeSQL, "$2", p) }

// errAlreadyOwned is a purchase of what the buyer already holds.
var errAlreadyOwned = errors.New("already owned")

// Series is a folder sold as a set. A price of 0 means "not sold that way";
// both 0 means the series is free.
type Series struct {
	ID           int64
	FolderID     string
	Title        string
	Description  string
	Cover        code.Cover
	Currency     pay.Currency
	PriceSeries  int64 // the whole series, future episodes included
	PriceEpisode int64 // one episode
	SortOrder    int
	Visible      bool
	CreatedAt    time.Time
}

// Free reports whether nothing is charged for the series.
func (s Series) Free() bool { return s.PriceSeries == 0 && s.PriceEpisode == 0 }

// Validate checks a series before it is stored.
func (s Series) Validate() error {
	t := strings.TrimSpace(s.Title)
	switch {
	case t == "" || len([]rune(t)) > 120:
		return fmt.Errorf("%w: the title must be 1-120 characters", ErrInvalid)
	case len([]rune(s.Description)) > 1000:
		return fmt.Errorf("%w: the description is longer than 1000 characters", ErrInvalid)
	case !s.Currency.Valid():
		return fmt.Errorf("%w: unknown currency", ErrInvalid)
	case s.PriceSeries < 0 || s.PriceEpisode < 0:
		return fmt.Errorf("%w: a price cannot be negative", ErrInvalid)
	case s.FolderID == "":
		return fmt.Errorf("%w: a series needs a folder", ErrInvalid)
	}
	return nil
}

const seriesColumns = `id, folder_id, title, description, coalesce(cover_file_id,''), coalesce(cover_unique_id,''), coalesce(cover_fingerprint,''),
	currency, coalesce(price_series_minor,0), coalesce(price_episode_minor,0), sort_order, visible, created_at`

func scanSeries(row pgx.Row) (Series, error) {
	var s Series
	var cur string
	err := row.Scan(&s.ID, &s.FolderID, &s.Title, &s.Description, &s.Cover.FileID, &s.Cover.FileUniqueID, &s.Cover.TokenFingerprint,
		&cur, &s.PriceSeries, &s.PriceEpisode, &s.SortOrder, &s.Visible, &s.CreatedAt)
	s.Currency = pay.Currency(cur)
	return s, err
}

// Series reads one series or ErrNotFound.
func (s *Store) Series(ctx context.Context, id int64) (Series, error) {
	v, err := scanSeries(s.pool.QueryRow(ctx, `select `+seriesColumns+` from series where id = $1`, id))
	return v, wrap("read series", err)
}

// SeriesList lists series in display order.
func (s *Store) SeriesList(ctx context.Context, onlyVisible bool) ([]Series, error) {
	rows, err := s.pool.Query(ctx, `select `+seriesColumns+` from series where ($1 = false or visible) order by sort_order, id`, onlyVisible)
	if err != nil {
		return nil, wrap("list series", err)
	}
	defer rows.Close()
	out := []Series{}
	for rows.Next() {
		v, err := scanSeries(rows)
		if err != nil {
			return nil, wrap("list series", err)
		}
		out = append(out, v)
	}
	return out, wrap("list series", rows.Err())
}

func nullPrice(n int64) any {
	if n <= 0 {
		return nil
	}
	return n
}

// CreateSeries marks a folder as a series. The episodes that exist now are
// recorded as known, so only codes added later count as new.
func (s *Store) CreateSeries(ctx context.Context, v Series) (rres Series, rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "series.create", itoa(rres.ID), rres.Title)
		}
	}()
	v.Title = strings.TrimSpace(v.Title)
	if err := v.Validate(); err != nil {
		return Series{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Series{}, wrap("create series", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	out, err := scanSeries(tx.QueryRow(ctx, `
		insert into series (folder_id, title, description, currency, price_series_minor, price_episode_minor, sort_order, visible)
		values ($1,$2,$3,$4,$5,$6,$7,$8) returning `+seriesColumns,
		v.FolderID, v.Title, v.Description, string(v.Currency), nullPrice(v.PriceSeries), nullPrice(v.PriceEpisode), v.SortOrder, v.Visible))
	if err != nil {
		return Series{}, wrap("create series", err)
	}
	if _, err := tx.Exec(ctx, episodesToKnowSQL(true), out.ID); err != nil {
		return Series{}, wrap("create series", err)
	}
	return out, wrap("create series", tx.Commit(ctx))
}

// UpdateSeries replaces a series' editable fields (not the folder or cover).
func (s *Store) UpdateSeries(ctx context.Context, v Series) (rres Series, rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "series.update", itoa(v.ID), "")
		}
	}()
	v.Title = strings.TrimSpace(v.Title)
	if v.FolderID == "" {
		v.FolderID = "-" // not stored by this method; Validate wants one
	}
	if err := v.Validate(); err != nil {
		return Series{}, err
	}
	out, err := scanSeries(s.pool.QueryRow(ctx, `
		update series set title=$2, description=$3, currency=$4, price_series_minor=$5, price_episode_minor=$6, sort_order=$7, visible=$8
		 where id = $1 returning `+seriesColumns,
		v.ID, v.Title, v.Description, string(v.Currency), nullPrice(v.PriceSeries), nullPrice(v.PriceEpisode), v.SortOrder, v.Visible))
	return out, wrap("update series", err)
}

// SetSeriesCover stores (or, with the zero Cover, clears) the cover photo.
func (s *Store) SetSeriesCover(ctx context.Context, id int64, c code.Cover) error {
	tag, err := s.pool.Exec(ctx, `update series set cover_file_id=$2, cover_unique_id=$3, cover_fingerprint=$4 where id=$1`,
		id, nullable(c.FileID), nullable(c.FileUniqueID), nullable(c.TokenFingerprint))
	if err != nil {
		return wrap("set series cover", err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("set series cover", pgx.ErrNoRows)
	}
	return nil
}

// ErrSeriesSold is a series someone has paid for: switch it off instead.
var ErrSeriesSold = fmt.Errorf("the series has buyers; hide it instead: %w", ErrConflict)

// DeleteSeries removes a series that nobody paid for. The folder and its codes
// stay.
func (s *Store) DeleteSeries(ctx context.Context, id int64) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "series.delete", itoa(id), "")
		}
	}()
	var sold bool
	if err := s.pool.QueryRow(ctx, `select exists (select 1 from series_entitlements where series_id = $1)`, id).Scan(&sold); err != nil {
		return wrap("delete series", err)
	}
	if sold {
		return ErrSeriesSold
	}
	tag, err := s.pool.Exec(ctx, `delete from series where id = $1`, id)
	if err != nil {
		if isForeignKeyViolation(err) {
			return ErrSeriesSold
		}
		return wrap("delete series", err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("delete series", pgx.ErrNoRows)
	}
	return nil
}

// ── episodes ───────────────────────────────────────────────────────────────

// Episode is a code of a series.
type Episode struct {
	CodeID      string
	Slug        string
	Title       string
	FolderID    string
	FolderTitle string
	Items       int
	AddedAt     time.Time // when the series first knew it; now for an episode it has not seen yet
	Known       bool      // the series has recorded it (a sweep has run since it appeared)
}

// episodeRows are the series' deliverable codes (enabled, with at least one
// item), in folder order, then code order.
var episodeSelect = `
	select c.id, c.slug, c.title, f.id, f.title,
	       (select count(*) from code_items i where i.code_id = c.id), coalesce(e.added_at, now()), e.code_id is not null
	  from codes c
	  join folders f on f.id = c.folder_id
	  left join series_episodes e on e.series_id = $1 and e.code_id = c.id
	 where c.folder_id = any(` + subtreeOf("$1") + `) and c.enabled
	   and exists (select 1 from code_items i where i.code_id = c.id)
	 order by f.sort_order, f.created_at, f.id, c.sort_order, c.created_at, c.id`

// SeriesEpisodes lists the episodes of a series.
func (s *Store) SeriesEpisodes(ctx context.Context, seriesID int64) ([]Episode, error) {
	rows, err := s.pool.Query(ctx, episodeSelect, seriesID)
	if err != nil {
		return nil, wrap("series episodes", err)
	}
	defer rows.Close()
	out := []Episode{}
	for rows.Next() {
		var e Episode
		if err := rows.Scan(&e.CodeID, &e.Slug, &e.Title, &e.FolderID, &e.FolderTitle, &e.Items, &e.AddedAt, &e.Known); err != nil {
			return nil, wrap("series episodes", err)
		}
		out = append(out, e)
	}
	return out, wrap("series episodes", rows.Err())
}

// episodesToKnowSQL records every current episode of series $1 as known.
// seed=true stamps them 'epoch' (they were there before the series was made).
func episodesToKnowSQL(seed bool) string {
	at := "now()"
	if seed {
		at = "'epoch'::timestamptz"
	}
	return `insert into series_episodes (series_id, code_id, added_at)
		select $1, c.id, ` + at + ` from codes c
		 where c.folder_id = any(array(with recursive t as (
			select folder_id as id from series where id = $1
			union all select f.id from folders f join t on f.parent_id = t.id) select id from t))
		   and c.enabled and exists (select 1 from code_items i where i.code_id = c.id)
		on conflict do nothing`
}

// ── what a buyer holds ─────────────────────────────────────────────────────

// grantSeriesTx gives the user the whole series (codeID "") or one episode,
// paid for by a payment or a ledger row. Holding it already is errAlreadyOwned
// for a ledger purchase (the wallet must not charge twice); for a payment the
// grant is idempotent (a double confirm cannot reach here, but a buyer who paid
// for what they hold keeps one row).
func grantSeriesTx(ctx context.Context, tx pgx.Tx, user, seriesID int64, codeID string, paymentID, ledgerID int64) error {
	var held bool
	if err := tx.QueryRow(ctx, `select exists (select 1 from series_entitlements
		where telegram_id = $1 and series_id = $2 and (code_id is null or code_id = nullif($3, '')))`, user, seriesID, codeID).Scan(&held); err != nil {
		return err
	}
	if held {
		if ledgerID != 0 {
			return errAlreadyOwned
		}
		return nil
	}
	var payArg, led any
	if paymentID != 0 {
		payArg = paymentID
	}
	if ledgerID != 0 {
		led = ledgerID
	}
	_, err := tx.Exec(ctx, `insert into series_entitlements (telegram_id, series_id, code_id, payment_id, ledger_id)
		values ($1, $2, nullif($3, ''), $4, $5)`, user, seriesID, codeID, payArg, led)
	return err
}

// SeriesGrant is what a user holds of one series.
type SeriesGrant struct {
	Whole    bool
	Episodes map[string]bool
}

// Owns reports whether the grant covers the episode.
func (g SeriesGrant) Owns(codeID string) bool { return g.Whole || g.Episodes[codeID] }

// UserSeriesGrant is what the user holds of the series.
func (s *Store) UserSeriesGrant(ctx context.Context, user, seriesID int64) (SeriesGrant, error) {
	rows, err := s.pool.Query(ctx, `select coalesce(code_id, '') from series_entitlements where telegram_id = $1 and series_id = $2`, user, seriesID)
	if err != nil {
		return SeriesGrant{}, wrap("series grant", err)
	}
	defer rows.Close()
	g := SeriesGrant{Episodes: map[string]bool{}}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return SeriesGrant{}, wrap("series grant", err)
		}
		if c == "" {
			g.Whole = true
		} else {
			g.Episodes[c] = true
		}
	}
	return g, wrap("series grant", rows.Err())
}

// GrantSeries gives a user a series or an episode by hand (an admin's gift).
// Holding it already is a no-op.
func (s *Store) GrantSeries(ctx context.Context, user, seriesID int64, codeID string, by int64) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, by, "series.grant", itoa(user), "series "+itoa(seriesID)+" "+codeID)
		}
	}()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("grant series", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// A gift has no payment or ledger row: record it as a zero-value 'grant'
	// payment, like GrantPlan does.
	plan, err := systemPlanID(ctx, tx)
	if err != nil {
		return wrap("grant series", err)
	}
	kind := pay.KindSeries
	if codeID != "" {
		kind = pay.KindEpisode
	}
	var cur string
	if err := tx.QueryRow(ctx, `select currency from series where id = $1`, seriesID).Scan(&cur); err != nil {
		return wrap("grant series", err)
	}
	var pid int64
	if err := tx.QueryRow(ctx, `
		insert into payments (telegram_id, plan_id, method, currency, amount_minor, status, decided_by, decided_at, kind, series_id, code_id)
		values ($1, $2, 'grant', $3, 0, 'confirmed', $4, now(), $5, $6, nullif($7, '')) returning id`,
		user, plan, cur, by, string(kind), seriesID, codeID).Scan(&pid); err != nil {
		return wrap("grant series", err)
	}
	if err := grantSeriesTx(ctx, tx, user, seriesID, codeID, pid, 0); err != nil {
		return wrap("grant series", err)
	}
	return wrap("grant series", tx.Commit(ctx))
}

// SeriesAccess says whether a code is sold as part of a series, and whether the
// user holds it. The bot's gate asks this for every code it delivers.
type SeriesAccess struct {
	SeriesID int64
	// Paid is true when the series charges for its episodes.
	Paid  bool
	Owned bool
}

// SeriesAccessFor finds the series the code belongs to (the nearest folder up
// the tree that is marked as one) and the user's holding of it. SeriesID 0
// means the code is not part of any series.
func (s *Store) SeriesAccessFor(ctx context.Context, user int64, codeID string) (SeriesAccess, error) {
	var a SeriesAccess
	err := s.pool.QueryRow(ctx, `
		with recursive up as (
			select c.folder_id as id, 0 as d from codes c where c.id = $1 and c.folder_id is not null
			union all select f.parent_id, up.d + 1 from folders f join up on f.id = up.id where f.parent_id is not null)
		select s.id, (s.price_series_minor is not null or s.price_episode_minor is not null),
		       exists (select 1 from series_entitlements e
		                where e.series_id = s.id and e.telegram_id = $2 and (e.code_id is null or e.code_id = $1))
		  from series s join up on s.folder_id = up.id order by up.d limit 1`, codeID, user).Scan(&a.SeriesID, &a.Paid, &a.Owned)
	if errors.Is(err, pgx.ErrNoRows) {
		return SeriesAccess{}, nil
	}
	return a, wrap("series access", err)
}

// SeriesStats are the numbers the panel shows next to a series.
type SeriesStats struct {
	Episodes     int
	WholeBuyers  int
	EpisodeSales int
	// Revenue is the sum of confirmed payments and wallet purchases, in the
	// series' currency.
	Revenue int64
}

// SeriesStatsFor counts buyers and revenue of one series.
func (s *Store) SeriesStatsFor(ctx context.Context, id int64) (SeriesStats, error) {
	var st SeriesStats
	err := s.pool.QueryRow(ctx, `
		select (select count(*) from series_entitlements where series_id = $1 and code_id is null),
		       (select count(*) from series_entitlements where series_id = $1 and code_id is not null),
		       coalesce((select sum(amount_minor) from payments where series_id = $1 and status = 'confirmed' and method <> 'grant'), 0)
		     + coalesce((select sum(-l.delta) from wallet_ledger l join series_entitlements e on e.ledger_id = l.id
		                  where e.series_id = $1 and l.reason = 'purchase'), 0)`, id).Scan(&st.WholeBuyers, &st.EpisodeSales, &st.Revenue)
	if err != nil {
		return st, wrap("series stats", err)
	}
	eps, err := s.SeriesEpisodes(ctx, id)
	st.Episodes = len(eps)
	return st, err
}

// ── "last opened", for «جدید» ──────────────────────────────────────────────

// TouchSeriesSeen records that the user opened the series now and returns when
// they opened it before (the zero time the first time).
func (s *Store) TouchSeriesSeen(ctx context.Context, user, seriesID int64, now time.Time) (time.Time, error) {
	var prev *time.Time
	err := s.pool.QueryRow(ctx, `
		with old as (select seen_at from series_seen where telegram_id = $1 and series_id = $2),
		     up as (insert into series_seen (telegram_id, series_id, seen_at) values ($1, $2, $3)
		            on conflict (instance_id, telegram_id, series_id) do update set seen_at = excluded.seen_at returning 1)
		select (select seen_at from old) from up`, user, seriesID, now).Scan(&prev)
	return timeOrZero(prev), wrap("series seen", err)
}

// ── notices to whole-series buyers ─────────────────────────────────────────

// SeriesNotice is one "a new episode is out" message to send.
type SeriesNotice struct {
	SeriesID    int64
	SeriesTitle string
	CodeID      string
	Slug        string
	Title       string
	User        int64
}

// SweepSeries finds episodes the series did not know yet, records them, and
// queues one notice per (episode, whole-series buyer). It returns how many
// notices were queued. Safe to run often and from several processes: both
// inserts are ON CONFLICT DO NOTHING.
func (s *Store) SweepSeries(ctx context.Context) (queued int, err error) {
	list, err := s.SeriesList(ctx, false)
	if err != nil {
		return 0, err
	}
	for _, v := range list {
		eps, err := s.SeriesEpisodes(ctx, v.ID)
		if err != nil {
			return queued, err
		}
		for _, e := range eps {
			if e.Known {
				continue
			}
			tag, err := s.pool.Exec(ctx, `
				with new as (insert into series_episodes (series_id, code_id) values ($1, $2)
				             on conflict do nothing returning 1)
				insert into series_notices (series_id, code_id, telegram_id)
				select $1, $2, e.telegram_id from series_entitlements e, new
				 where e.series_id = $1 and e.code_id is null
				on conflict do nothing`, v.ID, e.CodeID)
			if err != nil {
				return queued, wrap("sweep series", err)
			}
			queued += int(tag.RowsAffected())
		}
	}
	return queued, nil
}

// ClaimSeriesNotices takes up to limit queued notices and marks them sent, in
// one statement: a notice is claimed by exactly one process, once.
func (s *Store) ClaimSeriesNotices(ctx context.Context, limit int, now time.Time) ([]SeriesNotice, error) {
	rows, err := s.pool.Query(ctx, `
		with picked as (
			select n.series_id, n.code_id, n.telegram_id from series_notices n
			 where n.state = 'queued' order by n.created_at, n.telegram_id limit $1 for update skip locked),
		     upd as (
			update series_notices n set state = 'sent', sent_at = $2
			  from picked p where n.series_id = p.series_id and n.code_id = p.code_id and n.telegram_id = p.telegram_id
			returning n.series_id, n.code_id, n.telegram_id)
		select u.series_id, se.title, u.code_id, coalesce(c.slug, ''), coalesce(c.title, ''), u.telegram_id
		  from upd u join series se on se.id = u.series_id left join codes c on c.id = u.code_id`, limit, now)
	if err != nil {
		return nil, wrap("claim series notices", err)
	}
	defer rows.Close()
	var out []SeriesNotice
	for rows.Next() {
		var n SeriesNotice
		if err := rows.Scan(&n.SeriesID, &n.SeriesTitle, &n.CodeID, &n.Slug, &n.Title, &n.User); err != nil {
			return nil, wrap("claim series notices", err)
		}
		out = append(out, n)
	}
	return out, wrap("claim series notices", rows.Err())
}

// SkipSeriesNotice marks a claimed notice as not delivered (the user blocked
// the bot): it stays out of the queue for good.
func (s *Store) SkipSeriesNotice(ctx context.Context, n SeriesNotice) error {
	_, err := s.pool.Exec(ctx, `update series_notices set state = 'skipped' where series_id = $1 and code_id = $2 and telegram_id = $3`,
		n.SeriesID, n.CodeID, n.User)
	return wrap("skip series notice", err)
}
