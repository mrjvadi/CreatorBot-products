package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mrjvadi/mediaarchive/internal/parse"
)

// Source is one channel being archived.
type Source struct {
	ID             int64
	Handle         string
	Account        string
	State          string
	RatePerMin     int
	Cursor         int64
	BackfillCursor int64
	BackfillOn     bool
	BackfillUntil  int64
	BackfillDone   bool
	PauseUntil     *time.Time
	Failures       int
	LastError      string
	ErrorNotified  bool
}

const sourceCols = `id, handle, account, state, rate_per_min, cursor, backfill_cursor, backfill_on,
	backfill_until_id, backfill_done, pause_until, failures, last_error, error_notified`

func scanSource(r pgx.Row) (Source, error) {
	var x Source
	err := r.Scan(&x.ID, &x.Handle, &x.Account, &x.State, &x.RatePerMin, &x.Cursor, &x.BackfillCursor, &x.BackfillOn,
		&x.BackfillUntil, &x.BackfillDone, &x.PauseUntil, &x.Failures, &x.LastError, &x.ErrorNotified)
	return x, err
}

// Sources lists every source.
func (s *Store) Sources(ctx context.Context) ([]Source, error) {
	rows, err := s.pool.Query(ctx, `select `+sourceCols+` from sources order by id`)
	if err != nil {
		return nil, wrap("sources", err)
	}
	defer rows.Close()
	var out []Source
	for rows.Next() {
		x, err := scanSource(rows)
		if err != nil {
			return nil, wrap("sources", err)
		}
		out = append(out, x)
	}
	return out, wrap("sources", rows.Err())
}

// Source reads one.
func (s *Store) Source(ctx context.Context, id int64) (Source, error) {
	x, err := scanSource(s.pool.QueryRow(ctx, `select `+sourceCols+` from sources where id = $1`, id))
	return x, wrap("source", err)
}

// SaveSource creates (id 0) or updates a source's account and rate.
func (s *Store) SaveSource(ctx context.Context, id int64, handle, account string, rate int) (Source, error) {
	var row pgx.Row
	if id == 0 {
		row = s.pool.QueryRow(ctx, `insert into sources (handle, account, rate_per_min) values ($1, $2, $3)
			returning `+sourceCols, handle, account, rate)
	} else {
		row = s.pool.QueryRow(ctx, `update sources set handle = $2, account = $3, rate_per_min = $4, updated_at = now()
			where id = $1 returning `+sourceCols, id, handle, account, rate)
	}
	x, err := scanSource(row)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return Source{}, ErrConflict
	}
	return x, wrap("save source", err)
}

// SetSourceState pauses or resumes. Resuming forgives earlier failures and
// lets the next failure be reported again.
func (s *Store) SetSourceState(ctx context.Context, id int64, state string) (Source, error) {
	x, err := scanSource(s.pool.QueryRow(ctx, `update sources set state = $2, failures = 0, error_notified = false,
		pause_until = null, last_error = case when $2 = 'running' then '' else last_error end, updated_at = now()
		where id = $1 returning `+sourceCols, id, state))
	return x, wrap("source state", err)
}

// SetBackfill sets where the walk back stops; off stops it.
func (s *Store) SetBackfill(ctx context.Context, id, until int64, off bool) (Source, error) {
	x, err := scanSource(s.pool.QueryRow(ctx, `update sources set backfill_on = $3, backfill_until_id = $2,
		backfill_done = false, updated_at = now() where id = $1 returning `+sourceCols, id, until, !off))
	return x, wrap("backfill", err)
}

// PauseUntil makes the source wait out a flood wait.
func (s *Store) PauseUntil(ctx context.Context, id int64, t time.Time) error {
	_, err := s.pool.Exec(ctx, `update sources set pause_until = $2 where id = $1`, id, t)
	return wrap("pause until", err)
}

// RecordSuccess clears the failure streak.
func (s *Store) RecordSuccess(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `update sources set failures = 0 where id = $1 and failures <> 0`, id)
	return wrap("record success", err)
}

// RecordFailure counts a failure. At pauseAfter in a row the source is paused.
// notify is true exactly once per streak: the operator is told once.
func (s *Store) RecordFailure(ctx context.Context, id int64, msg string, pauseAfter int) (paused, notify bool, err error) {
	msg = strings.ToValidUTF8(msg, "")
	if len(msg) > 300 {
		msg = msg[:300]
	}
	var failures int
	var notified bool
	err = s.pool.QueryRow(ctx, `update sources set failures = failures + 1, last_error = $2, updated_at = now(),
		state = case when failures + 1 >= $3 then 'paused' else state end
		where id = $1 returning failures, error_notified`, id, msg, pauseAfter).Scan(&failures, &notified)
	if err != nil {
		return false, false, wrap("record failure", err)
	}
	paused = failures >= pauseAfter
	if paused && !notified {
		_, err = s.pool.Exec(ctx, `update sources set error_notified = true where id = $1`, id)
		return paused, true, wrap("record failure", err)
	}
	return paused, false, nil
}

// NoteOnce stores a message for the operator and reports whether it is the
// first since the last resume (so the caller logs it once).
func (s *Store) NoteOnce(ctx context.Context, id int64, msg string) (bool, error) {
	var first bool
	err := s.pool.QueryRow(ctx, `update sources set last_error = $2,
		error_notified = true where id = $1 returning not (select error_notified from sources where id = $1)`, id, msg).Scan(&first)
	return first, wrap("note once", err)
}

// Page is one read of a source: posts and the cursors that go with them.
type Page struct {
	Posts          []Post
	Cursor         int64 // new value, 0 = leave
	BackfillCursor int64 // new value, 0 = leave
	BackfillDone   bool
}

// Post is a source message taken into the pipeline.
type Post struct {
	ID    int64
	Text  string
	State string
	Step  string
	// Reason is set for a post that needs no work (skipped).
	Reason string
	File   *PostFile
	// Links are the bot deep links of a post, in the order it gives them; each
	// owns PartsPerLink part numbers.
	Links []BotLink
}

// BotLink is a deep link into a bot: t.me/<Bot>?start=<Start>.
type BotLink struct {
	Bot, Start string
	// Meta is what the post says about this link; it is stored with the item.
	Meta parse.LinkMeta
}

// PostFile describes the file a post itself carries.
type PostFile struct {
	Chat, Name, Mime string
	Caption          string
	MsgID, Size      int64
	Fingerprint      string
	// NoForwards is Telegram's protected-content flag.
	NoForwards bool
	// GroupID is the album id; AlbumIDs are the message ids of the whole
	// album (lead first, at most ten) and are empty for a single file.
	GroupID  string
	AlbumIDs []int64
}

// IngestPage stores the posts and moves the cursors in one transaction, so a
// crash never advances a cursor past posts that were not stored.
func (s *Store) IngestPage(ctx context.Context, sourceID int64, p Page) error {
	return s.inTx(ctx, "ingest", func(tx pgx.Tx) error {
		for _, post := range p.Posts {
			if err := insertPost(ctx, tx, sourceID, post); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `update sources set
			cursor = greatest(cursor, $2),
			backfill_cursor = case when $3::bigint > 0 and (backfill_cursor = 0 or $3 < backfill_cursor) then $3 else backfill_cursor end,
			backfill_done = backfill_done or $4, updated_at = now() where id = $1`,
			sourceID, p.Cursor, p.BackfillCursor, p.BackfillDone)
		return err
	})
}

func insertPost(ctx context.Context, tx pgx.Tx, sourceID int64, p Post) error {
	if len(p.Links) == 0 {
		return insertItem(ctx, tx, sourceID, p, 0, BotLink{})
	}
	for i, l := range p.Links {
		if err := insertItem(ctx, tx, sourceID, p, i*PartsPerLink, l); err != nil {
			return err
		}
	}
	return nil
}

func insertItem(ctx context.Context, tx pgx.Tx, sourceID int64, p Post, part int, l BotLink) error {
	f := p.File
	if f == nil {
		f = &PostFile{}
	}
	text := p.Text
	if len(text) > 4000 {
		text = strings.ToValidUTF8(text[:4000], "")
	}
	_, err := tx.Exec(ctx, `insert into items (source_id, post_id, part, state, step, reason, post_text, file_chat, file_msg_id,
		file_name, file_mime, file_size, fingerprint, bot, bot_start, no_forwards, album_ids, hint)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
		on conflict (source_id, post_id, part) do nothing`,
		sourceID, p.ID, part, p.State, p.Step, p.Reason, text, f.Chat, f.MsgID, f.Name, f.Mime, f.Size, f.Fingerprint, l.Bot, l.Start,
		f.NoForwards, albumIDs(f.AlbumIDs), l.Meta)
	return err
}
