package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/jobs"
)

const reservationCols = `id, campaign_id, banner_id, chat_id, scheduled_at, end_at, state, main_id, reply_index, live_ids, posted_ids, pinned_id`

func scanReservation(r pgx.Row) (jobs.Reservation, error) {
	var x jobs.Reservation
	err := r.Scan(&x.ID, &x.Campaign, &x.Banner, &x.Chat, &x.At, &x.End, &x.State, &x.Main, &x.ReplyIndex, &x.Live, &x.Posted, &x.Pinned)
	return x, err
}

// Reserve adds a planned send and its jobs in one transaction. A send planned
// before is left alone (false); one that was cancelled is planned again.
func (s *Store) Reserve(ctx context.Context, r jobs.NewReservation) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, wrap("reserve", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// The campaign's start and send limit are applied here, under its row
	// lock, so concurrent planners cannot exceed them.
	var within bool
	err = tx.QueryRow(ctx, `select not $3 or (start_at is null or start_at <= $2) and (max_sends = 0 or
		(select count(*) from banner_posts p where p.campaign_id = c.id and p.state in ('planned', 'live', 'done', 'cut')) < max_sends)
		from campaigns c where id = $1 and archived_at is null for update`, r.Campaign, r.At, s.capped(ctx)).Scan(&within)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !within {
		return false, nil
	}
	if err != nil {
		return false, wrap("reserve", err)
	}
	var id int64
	err = tx.QueryRow(ctx, `insert into reservations (campaign_id, banner_id, chat_id, scheduled_at, end_at, next_at)
		values ($1,$2,$3,$4,$5,$6)
		on conflict (instance_id, campaign_id, chat_id, scheduled_at) do update set banner_id = excluded.banner_id,
		end_at = excluded.end_at, next_at = excluded.next_at, state = 'planned', updated_at = now()
		where reservations.state = 'cancelled' returning id`, r.Campaign, r.Banner, r.Chat, r.At, r.End, r.Next).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, wrap("reserve", err)
	}
	for _, j := range r.Jobs {
		j.Reservation = id
		if err := addJob(ctx, tx, j); err != nil {
			return false, err
		}
	}
	return true, wrap("reserve", tx.Commit(ctx))
}

// Reservation returns one send or ErrNotFound.
func (s *Store) Reservation(ctx context.Context, id int64) (jobs.Reservation, error) {
	r, err := scanReservation(s.pool.QueryRow(ctx, `select `+reservationCols+` from reservations where id = $1`, id))
	return r, wrap("reservation", err)
}

type locked struct {
	res jobs.Reservation
	tx  pgx.Tx
}

func (l *locked) Get() jobs.Reservation { return l.res }

func (l *locked) Save(ctx context.Context, p jobs.Progress) error {
	_, err := l.tx.Exec(ctx, `update reservations set state = $2, main_id = $3, reply_index = $4, live_ids = $5,
		posted_ids = posted_ids || $6::bigint[], pinned_id = $7, updated_at = now(),
		flight_job = case when $8 then 0 else flight_job end, flight_step = case when $8 then '' else flight_step end
		where id = $1`,
		l.res.ID, p.State, p.Main, p.ReplyIndex, nonNil(p.Live), nonNil(p.NewPosted), p.Pinned, p.EndFlight || len(p.NewPosted) > 0)
	return wrap("save reservation", err)
}

func nonNil(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

// WithReservation holds the send's row for the whole of fn, so the steps of
// one send never run at the same time.
func (s *Store) WithReservation(ctx context.Context, id int64, fn func(context.Context, jobs.Locked) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("lock reservation", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	r, err := scanReservation(tx.QueryRow(ctx, `select `+reservationCols+` from reservations where id = $1 for update`, id))
	if err != nil {
		return wrap("lock reservation", err)
	}
	if err := fn(ctx, &locked{res: r, tx: tx}); err != nil {
		return err
	}
	return wrap("lock reservation", tx.Commit(ctx))
}

// OpenReservations lists the sends that are planned or on display.
func (s *Store) OpenReservations(ctx context.Context) ([]jobs.OpenReservation, error) {
	rows, err := s.pool.Query(ctx, `select r.id, r.campaign_id, r.banner_id, r.chat_id, r.scheduled_at, r.end_at, r.state = 'live', c.state
		from reservations r join campaigns c on c.id = r.campaign_id and c.instance_id = r.instance_id
		where r.state in ('planned', 'live') order by r.scheduled_at`)
	if err != nil {
		return nil, wrap("open reservations", err)
	}
	defer rows.Close()
	var out []jobs.OpenReservation
	for rows.Next() {
		var o jobs.OpenReservation
		if err := rows.Scan(&o.ID, &o.Campaign, &o.Banner, &o.Chat, &o.At, &o.End, &o.Live, &o.CampaignState); err != nil {
			return nil, wrap("open reservations", err)
		}
		out = append(out, o)
	}
	return out, wrap("open reservations", rows.Err())
}

// CancelReservations cancels planned sends and their pending jobs.
func (s *Store) CancelReservations(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("cancel reservations", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `update jobs set state = 'cancelled', updated_at = now() where state in ('pending', 'running')
		and reservation_id in (select id from reservations where id = any($1) and state = 'planned')`, ids); err != nil {
		return wrap("cancel reservations", err)
	}
	if _, err := tx.Exec(ctx, `update reservations set state = 'cancelled', updated_at = now() where id = any($1) and state = 'planned'`, ids); err != nil {
		return wrap("cancel reservations", err)
	}
	return wrap("cancel reservations", tx.Commit(ctx))
}

// CutReservations closes sends on display at now: no reply comes after this,
// and an end_cycle job deletes what is up.
func (s *Store) CutReservations(ctx context.Context, ids []int64, now time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("cut reservations", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `update jobs set state = 'cancelled', updated_at = now()
		where reservation_id = any($1) and kind = 'reply' and state = 'pending'`, ids); err != nil {
		return wrap("cut reservations", err)
	}
	if _, err := tx.Exec(ctx, `insert into jobs (kind, chat_id, reservation_id, arg, run_at, idem_key)
		select 'end_cycle', chat_id, id, $2, $3, 'r' || id || ':cut' from reservations where id = any($1) and state = 'live'
		on conflict (instance_id, idem_key) do nothing`, ids, jobs.CloseCut, now); err != nil {
		return wrap("cut reservations", err)
	}
	return wrap("cut reservations", tx.Commit(ctx))
}

// CancelChannelWork stops everything planned in a channel the bot lost: pending
// jobs are cancelled, planned sends cancelled, sends on display closed (their
// messages cannot be deleted without the rights).
func (s *Store) CancelChannelWork(ctx context.Context, chat int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("cancel channel work", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `update jobs set state = 'cancelled', updated_at = now() where chat_id = $1 and state in ('pending', 'running')`, chat); err != nil {
		return wrap("cancel channel work", err)
	}
	if _, err := tx.Exec(ctx, `update reservations set state = case state when 'planned' then 'cancelled' else 'cut' end, updated_at = now()
		where chat_id = $1 and state in ('planned', 'live')`, chat); err != nil {
		return wrap("cancel channel work", err)
	}
	return wrap("cancel channel work", tx.Commit(ctx))
}

// BannerContent is a banner as the planner and the poster read it.
func (s *Store) BannerContent(ctx context.Context, id int32) (banner.Banner, error) {
	b, err := s.Banner(ctx, id)
	return b.Banner, err
}

// CanServe reports whether the bot may work in a channel now: registered,
// healthy and holding every right a banner needs.
func (s *Store) CanServe(ctx context.Context, chat int64) (bool, error) {
	c, err := s.Channel(ctx, chat)
	if err != nil {
		return false, err
	}
	return c.OK() && len(c.Missing()) == 0, nil
}

// OwnsPost reports whether a message was made by the bot for some send.
func (s *Store) OwnsPost(ctx context.Context, chat, id int64) (bool, error) {
	var own bool
	err := s.pool.QueryRow(ctx, `select exists (select 1 from reservations where chat_id = $1 and $2 = any(posted_ids))`, chat, id).Scan(&own)
	return own, wrap("owns post", err)
}

// LiveInChat lists the banners on display in a channel, oldest send first, so
// the newest ends up last when they are all reposted.
func (s *Store) LiveInChat(ctx context.Context, chat int64) ([]jobs.LiveRes, error) {
	rows, err := s.pool.Query(ctx, `select id, banner_id, live_ids, posted_ids from reservations
		where chat_id = $1 and state = 'live' order by scheduled_at, id`, chat)
	if err != nil {
		return nil, wrap("live in chat", err)
	}
	defer rows.Close()
	var out []jobs.LiveRes
	var bids []int32
	for rows.Next() {
		l := jobs.LiveRes{Chat: chat}
		var bid int32
		if err := rows.Scan(&l.Reservation, &bid, &l.Live, &l.Posted); err != nil {
			return nil, wrap("live in chat", err)
		}
		out, bids = append(out, l), append(bids, bid)
	}
	if err := rows.Err(); err != nil {
		return nil, wrap("live in chat", err)
	}
	rows.Close()
	for i, bid := range bids {
		b, err := s.BannerContent(ctx, bid)
		if err != nil {
			return nil, err
		}
		out[i].Banner = b
	}
	return out, nil
}

// NotifyTargets are the people told about a coming send: the owners and every
// admin who may manage banners.
func (s *Store) NotifyTargets(ctx context.Context) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `select telegram_id from admins where is_owner or can_banners order by telegram_id`)
	if err != nil {
		return nil, wrap("notify targets", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, wrap("notify targets", err)
		}
		out = append(out, id)
	}
	return out, wrap("notify targets", rows.Err())
}
