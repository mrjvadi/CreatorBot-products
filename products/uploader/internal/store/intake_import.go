package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/postimport"
)

// Import jobs (migration 0027). Every write is conditional on the job still
// running, so a cancel is final the moment it commits.

var _ postimport.Store = (*Store)(nil)

const importColumns = `id, user_id, source_ref, source_chat_id, source_title, first_id, last_id, next_id, mode, state, reason,
	found, skipped, failed, codes, attempts, next_run_at, progress_msg_id, reported, created_at`

func scanImport(row pgx.Row) (postimport.Job, error) {
	var j postimport.Job
	err := row.Scan(&j.ID, &j.UserID, &j.Source, &j.ChatID, &j.Title, &j.First, &j.Last, &j.Next, &j.Mode, &j.State, &j.Reason,
		&j.Found, &j.Skipped, &j.Failed, &j.Codes, &j.Attempts, &j.NextRun, &j.ProgressMsg, &j.Reported, &j.CreatedAt)
	return j, err
}

// CreateImport starts a job. ErrConflict: one is already running.
func (s *Store) CreateImport(ctx context.Context, j postimport.Job) (postimport.Job, error) {
	if err := postimport.CheckRange(j.First, j.Last); err != nil || !j.Mode.Valid() || j.Source == "" || j.UserID == 0 {
		return postimport.Job{}, fmt.Errorf("store: create import: %w", ErrInvalid)
	}
	out, err := scanImport(s.pool.QueryRow(ctx, `
		insert into import_jobs (user_id, source_ref, first_id, last_id, next_id, mode, progress_msg_id, next_run_at)
		values ($1, $2, $3, $4, $3, $5, $6, $7) returning `+importColumns,
		j.UserID, j.Source, j.First, j.Last, string(j.Mode), j.ProgressMsg, j.NextRun))
	if err != nil {
		return postimport.Job{}, wrap("create import", err)
	}
	s.auditCtx(ctx, j.UserID, "import.start", j.Source, fmt.Sprintf("%d-%d", j.First, j.Last))
	return out, nil
}

// Import reads one job.
func (s *Store) Import(ctx context.Context, id int64) (postimport.Job, error) {
	j, err := scanImport(s.pool.QueryRow(ctx, `select `+importColumns+` from import_jobs where id = $1`, id))
	return j, wrap("import", err)
}

// LatestImport is the running job, or else the newest one.
func (s *Store) LatestImport(ctx context.Context) (postimport.Job, error) {
	j, err := scanImport(s.pool.QueryRow(ctx, `select `+importColumns+` from import_jobs
		order by (state = 'running') desc, id desc limit 1`))
	return j, wrap("latest import", err)
}

// PendingImport is the job that needs work: running, or ended and not yet
// reported. ok is false when there is none.
func (s *Store) PendingImport(ctx context.Context) (postimport.Job, bool, error) {
	j, err := scanImport(s.pool.QueryRow(ctx, `select `+importColumns+` from import_jobs
		where state = 'running' or not reported order by (state = 'running'), id limit 1`))
	if errors.Is(err, pgx.ErrNoRows) {
		return postimport.Job{}, false, nil
	}
	return j, err == nil, wrap("pending import", err)
}

// running runs an update that applies only to a running job.
func (s *Store) running(ctx context.Context, op, sql string, args ...any) error {
	tag, err := s.pool.Exec(ctx, sql, args...)
	if err != nil {
		return wrap(op, err)
	}
	if tag.RowsAffected() == 0 {
		return postimport.ErrStopped
	}
	return nil
}

// SetImportSource records what the source resolved to.
func (s *Store) SetImportSource(ctx context.Context, id, chatID int64, title string) error {
	return s.running(ctx, "import source",
		`update import_jobs set source_chat_id = $2, source_title = $3 where id = $1 and state = 'running'`, id, chatID, title)
}

// DelayImport sets when the job runs next.
func (s *Store) DelayImport(ctx context.Context, id int64, next time.Time, attempts int) error {
	return s.running(ctx, "delay import",
		`update import_jobs set next_run_at = $2, attempts = $3 where id = $1 and state = 'running'`, id, next, attempts)
}

// SkipImportTo moves the job's position forward without counting anything.
func (s *Store) SkipImportTo(ctx context.Context, id, next int64) error {
	return s.running(ctx, "skip import",
		`update import_jobs set next_id = $2 where id = $1 and state = 'running' and next_id <= $2`, id, next)
}

// RecordPost stores a post and advances the job from it, in one transaction.
// A job that already moved past p (or stopped) answers ErrStopped: a post is
// never recorded twice.
func (s *Store) RecordPost(ctx context.Context, job int64, p postimport.Post, next time.Time) error {
	var item any
	if p.Item != nil {
		raw, err := json.Marshal(p.Item)
		if err != nil {
			return wrap("record post", err)
		}
		item = string(raw)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("record post", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		update import_jobs set next_id = $2 + 1, next_run_at = $3, attempts = 0,
		       found = found + ($4 = 'item')::int,
		       skipped = skipped + ($4 = 'skipped')::int,
		       failed = failed + ($4 = 'failed')::int
		 where id = $1 and state = 'running' and next_id = $2`, job, p.ID, next, string(p.Outcome))
	if err != nil {
		return wrap("record post", err)
	}
	if tag.RowsAffected() == 0 {
		return postimport.ErrStopped
	}
	if _, err := tx.Exec(ctx, `
		insert into import_posts (job_id, message_id, outcome, item, album, class, posted_at)
		values ($1, $2, $3, $4, $5, $6, $7)`, job, p.ID, string(p.Outcome), item, p.Album, p.Class, p.Date); err != nil {
		return wrap("record post", err)
	}
	return wrap("record post", tx.Commit(ctx))
}

// ImportPosts is what the job has read, in channel order.
func (s *Store) ImportPosts(ctx context.Context, job int64) ([]postimport.Post, error) {
	rows, err := s.pool.Query(ctx, `select message_id, outcome, item, album, class, posted_at
		from import_posts where job_id = $1 order by message_id`, job)
	if err != nil {
		return nil, wrap("import posts", err)
	}
	defer rows.Close()
	var out []postimport.Post
	for rows.Next() {
		var p postimport.Post
		var item []byte
		if err := rows.Scan(&p.ID, &p.Outcome, &item, &p.Album, &p.Class, &p.Date); err != nil {
			return nil, wrap("import posts", err)
		}
		if item != nil {
			if err := json.Unmarshal(item, &p.Item); err != nil {
				return nil, wrap("import posts", err)
			}
		}
		out = append(out, p)
	}
	return out, wrap("import posts", rows.Err())
}

// FinishImport ends a running job; the report is then owed.
func (s *Store) FinishImport(ctx context.Context, id int64, state postimport.State, reason postimport.Reason, codes int) error {
	return s.running(ctx, "finish import", `update import_jobs
		set state = $2, reason = $3, codes = $4, finished_at = now(), reported = false
		where id = $1 and state = 'running'`, id, string(state), string(reason), codes)
}

// CancelImport stops a running job. ErrNotFound: there is nothing to cancel.
func (s *Store) CancelImport(ctx context.Context, id int64) error {
	err := s.FinishImport(ctx, id, postimport.Cancelled, postimport.ReasonNone, 0)
	if errors.Is(err, postimport.ErrStopped) {
		return fmt.Errorf("store: cancel import: %w", ErrNotFound)
	}
	if err == nil {
		s.auditCtx(ctx, 0, "import.cancel", itoa(id), "")
	}
	return err
}

// SetImportProgress remembers the message that shows the job's progress.
func (s *Store) SetImportProgress(ctx context.Context, id, msg int64) error {
	_, err := s.pool.Exec(ctx, `update import_jobs set progress_msg_id = $2 where id = $1`, id, msg)
	return wrap("import progress", err)
}

// MarkImportReported records that the end report went out.
func (s *Store) MarkImportReported(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `update import_jobs set reported = true where id = $1 and state <> 'running'`, id)
	return wrap("import reported", err)
}
