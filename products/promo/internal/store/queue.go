package store

import (
	"context"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/promo/internal/jobs"
)

// Claim takes up to n jobs due at now, pending or whose lease has expired,
// and leases them. FOR UPDATE SKIP LOCKED lets several workers claim at once
// without ever holding the same job.
func (s *Store) Claim(ctx context.Context, now time.Time, lease time.Duration, n int) ([]jobs.Job, error) {
	rows, err := s.pool.Query(ctx, `with due as (
			select id from jobs
			where (state = 'pending' and run_at <= $1) or (state = 'running' and lease_until <= $1)
			order by run_at, id limit $3 for update skip locked)
		update jobs j set state = 'running', lease_until = $2, attempts = j.attempts + 1, updated_at = now()
		from due where j.id = due.id
		returning j.id, j.kind, j.chat_id, coalesce(j.reservation_id, 0), j.arg, j.run_at, j.attempts`, now, now.Add(lease), n)
	if err != nil {
		return nil, wrap("claim jobs", err)
	}
	defer rows.Close()
	var out []jobs.Job
	for rows.Next() {
		var j jobs.Job
		var kind string
		if err := rows.Scan(&j.ID, &kind, &j.Chat, &j.Reservation, &j.Arg, &j.RunAt, &j.Attempts); err != nil {
			return nil, wrap("claim jobs", err)
		}
		j.Kind = jobs.Kind(kind)
		out = append(out, j)
	}
	sort.Slice(out, func(a, b int) bool {
		if !out[a].RunAt.Equal(out[b].RunAt) {
			return out[a].RunAt.Before(out[b].RunAt)
		}
		return out[a].ID < out[b].ID
	})
	return out, wrap("claim jobs", rows.Err())
}

// Complete marks a claimed job done. A job cancelled meanwhile stays cancelled.
func (s *Store) Complete(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `update jobs set state = 'done', lease_until = null, updated_at = now() where id = $1 and state = 'running'`, id)
	return wrap("complete job", err)
}

// Retry puts a claimed job back to run at at, remembering why.
func (s *Store) Retry(ctx context.Context, id int64, at time.Time, why string) error {
	_, err := s.pool.Exec(ctx, `update jobs set state = 'pending', run_at = $2, lease_until = null, last_error = left($3, 200), updated_at = now()
		where id = $1 and state = 'running'`, id, at, why)
	return wrap("retry job", err)
}

// Defer puts a claimed job back to run at at without counting the run.
func (s *Store) Defer(ctx context.Context, id int64, at time.Time) error {
	_, err := s.pool.Exec(ctx, `update jobs set state = 'pending', run_at = $2, lease_until = null, attempts = greatest(attempts - 1, 0),
		updated_at = now() where id = $1 and state = 'running'`, id, at)
	return wrap("defer job", err)
}

// Fail ends a job for good.
func (s *Store) Fail(ctx context.Context, id int64, why string) error {
	_, err := s.pool.Exec(ctx, `update jobs set state = 'failed', lease_until = null, last_error = left($2, 200), updated_at = now()
		where id = $1 and state = 'running'`, id, why)
	return wrap("fail job", err)
}

// Enqueue adds jobs; one whose key exists already is not added twice, and one
// that was cancelled earlier runs again.
func (s *Store) Enqueue(ctx context.Context, js ...jobs.NewJob) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("enqueue", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, j := range js {
		if err := addJob(ctx, tx, j); err != nil {
			return err
		}
	}
	return wrap("enqueue", tx.Commit(ctx))
}

func addJob(ctx context.Context, tx pgx.Tx, j jobs.NewJob) error {
	var res any
	if j.Reservation != 0 {
		res = j.Reservation
	}
	_, err := tx.Exec(ctx, `insert into jobs (kind, chat_id, reservation_id, arg, run_at, idem_key) values ($1,$2,$3,$4,$5,$6)
		on conflict (instance_id, idem_key) do update set state = 'pending', run_at = excluded.run_at, attempts = 0, last_error = '',
		lease_until = null, updated_at = now() where jobs.state = 'cancelled'`, string(j.Kind), j.Chat, res, j.Arg, j.RunAt, j.Key)
	return wrap("add job", err)
}

// JobCounts says how many jobs are in each state, for tests and the panel's
// status.
func (s *Store) JobCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.pool.Query(ctx, `select state, count(*) from jobs group by state`)
	if err != nil {
		return nil, wrap("job counts", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, wrap("job counts", err)
		}
		out[st] = n
	}
	return out, wrap("job counts", rows.Err())
}

var _ jobs.Queue = (*Store)(nil)
