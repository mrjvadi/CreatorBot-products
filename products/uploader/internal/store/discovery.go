package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/bulk"
	"github.com/mrjvadi/products/uploader/internal/code"
)

// Lane D: settings in bulk, real votes, reports, the audit log, listings of
// ungated codes, download resets and the bulk tools. Everything is scoped to
// the instance by the connection (RLS), like the rest of the store.

// ── settings ───────────────────────────────────────────────────────────────

// SettingsByKeys reads several settings in one query; absent keys are absent.
func (s *Store) SettingsByKeys(ctx context.Context, keys []string) (map[string]string, error) {
	out := map[string]string{}
	rows, err := s.pool.Query(ctx, `select key, value from settings where key = any($1)`, keys)
	if err != nil {
		return nil, wrap("read settings", err)
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, wrap("read settings", err)
		}
		out[k] = v
	}
	return out, wrap("read settings", rows.Err())
}

// SetSettings writes several settings in one transaction.
func (s *Store) SetSettings(ctx context.Context, kv map[string]string) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "settings.set", joinKeys(kv), "")
		}
	}()
	return s.inTx(ctx, "write settings", func(tx pgx.Tx) error {
		for k, v := range kv {
			if err := writeSetting(ctx, tx, k, v); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteSettings removes settings, which puts them back to their defaults.
func (s *Store) DeleteSettings(ctx context.Context, keys []string) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "settings.delete", strings.Join(keys, ","), "")
		}
	}()
	return s.inTx(ctx, "reset settings", func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `delete from settings where key = any($1)`, keys); err != nil {
			return err
		}
		for _, k := range keys {
			if err := supersedeText(ctx, tx, k); err != nil {
				return err
			}
		}
		return nil
	})
}

// ── votes ──────────────────────────────────────────────────────────────────

// VoteCounts are the real votes on a code.
type VoteCounts struct{ Likes, Dislikes int }

// Received reports whether the user was ever handed the code (a reset of
// their downloads does not undo that).
func (s *Store) Received(ctx context.Context, codeID code.ID, telegramID int64) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `select exists(select 1 from deliveries where code_id = $1 and telegram_id = $2)`,
		string(codeID), telegramID).Scan(&ok)
	return ok, wrap("received", err)
}

// DeliveryCount is how many times a code was handed out, ever.
func (s *Store) DeliveryCount(ctx context.Context, codeID code.ID) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `select count(*) from deliveries where code_id = $1`, string(codeID)).Scan(&n)
	return n, wrap("delivery count", err)
}

// VoteCountsFor counts a code's votes.
func (s *Store) VoteCountsFor(ctx context.Context, codeID code.ID) (VoteCounts, error) {
	var v VoteCounts
	err := s.pool.QueryRow(ctx, `
		select count(*) filter (where value = 1), count(*) filter (where value = -1)
		  from code_votes where code_id = $1`, string(codeID)).Scan(&v.Likes, &v.Dislikes)
	return v, wrap("vote counts", err)
}

// Vote records value (+1 or -1) for a person. Pressing the same button again
// takes the vote back; the other button switches it. It returns the person's
// vote afterwards (0 = none) and the new counts. One person has one row, so
// two presses at once cannot count twice.
func (s *Store) Vote(ctx context.Context, codeID code.ID, telegramID int64, value int) (int, VoteCounts, error) {
	if value != 1 && value != -1 {
		return 0, VoteCounts{}, ErrInvalid
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, VoteCounts{}, wrap("vote", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	now := value
	var got int
	err = tx.QueryRow(ctx, `
		insert into code_votes (code_id, telegram_id, value) values ($1, $2, $3)
		on conflict (instance_id, code_id, telegram_id)
		do update set value = excluded.value, voted_at = now() where code_votes.value <> excluded.value
		returning value`, string(codeID), telegramID, value).Scan(&got)
	if errors.Is(err, pgx.ErrNoRows) {
		// Same button again: take the vote back.
		if _, err := tx.Exec(ctx, `delete from code_votes where code_id = $1 and telegram_id = $2 and value = $3`,
			string(codeID), telegramID, value); err != nil {
			return 0, VoteCounts{}, wrap("vote", err)
		}
		now = 0
	} else if err != nil {
		return 0, VoteCounts{}, wrap("vote", err)
	}
	var c VoteCounts
	if err := tx.QueryRow(ctx, `
		select count(*) filter (where value = 1), count(*) filter (where value = -1)
		  from code_votes where code_id = $1`, string(codeID)).Scan(&c.Likes, &c.Dislikes); err != nil {
		return 0, VoteCounts{}, wrap("vote", err)
	}
	return now, c, wrap("vote", tx.Commit(ctx))
}

// ── audit log ──────────────────────────────────────────────────────────────

// Audit is one row of the log.
type Audit struct {
	ID     int64
	Actor  int64
	Action string
	Target string
	Detail string
	At     time.Time
}

// WriteAudit appends a row. Other lanes call it for their destructive actions.
func (s *Store) WriteAudit(ctx context.Context, a Audit) error {
	_, err := s.pool.Exec(ctx, `insert into audit_log (actor, action, target, detail) values ($1, $2, $3, $4)`,
		a.Actor, trunc(a.Action, 64), trunc(a.Target, 200), trunc(a.Detail, 1000))
	return wrap("audit", err)
}

func auditTx(ctx context.Context, tx pgx.Tx, a Audit) error {
	_, err := tx.Exec(ctx, `insert into audit_log (actor, action, target, detail) values ($1, $2, $3, $4)`,
		a.Actor, trunc(a.Action, 64), trunc(a.Target, 200), trunc(a.Detail, 1000))
	return wrap("audit", err)
}

func trunc(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// AuditLog lists rows newest first; before (an id, 0 = from the top) pages.
func (s *Store) AuditLog(ctx context.Context, limit int, before int64) ([]Audit, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		select id, actor, action, target, detail, at from audit_log
		 where ($2::bigint = 0 or id < $2) order by id desc limit $1`, limit, before)
	if err != nil {
		return nil, wrap("audit log", err)
	}
	defer rows.Close()
	out := []Audit{}
	for rows.Next() {
		var a Audit
		if err := rows.Scan(&a.ID, &a.Actor, &a.Action, &a.Target, &a.Detail, &a.At); err != nil {
			return nil, wrap("audit log", err)
		}
		out = append(out, a)
	}
	return out, wrap("audit log", rows.Err())
}

// ── reports ────────────────────────────────────────────────────────────────

// Report is a user's report of a code.
type Report struct {
	ID        int64
	CodeID    code.ID
	CodeSlug  string
	Reporter  int64
	CreatedAt time.Time
	HandledBy int64
	HandledAt time.Time
	Action    string
	Note      string
}

// Open reports whether nobody has handled it.
func (r Report) Open() bool { return r.HandledAt.IsZero() }

// Report actions.
const (
	ReportDismiss    = "dismissed"
	ReportDeleteCode = "code_deleted"
	ReportBan        = "reporter_banned"
)

const reportCols = `id, code_id, code_slug, reporter, created_at, coalesce(handled_by, 0), handled_at, action, note`

func scanReport(row pgx.Row) (Report, error) {
	var r Report
	var id string
	var at *time.Time
	err := row.Scan(&r.ID, &id, &r.CodeSlug, &r.Reporter, &r.CreatedAt, &r.HandledBy, &at, &r.Action, &r.Note)
	r.CodeID, r.HandledAt = code.ID(id), timeOrZero(at)
	return r, err
}

// AddReport files a report. created is false when this person already has an
// open report on the code (pressing the button twice is one report).
func (s *Store) AddReport(ctx context.Context, c code.Code, reporter int64) (Report, bool, error) {
	row := s.pool.QueryRow(ctx, `
		insert into reports (code_id, code_slug, reporter) values ($1, $2, $3)
		on conflict (instance_id, code_id, reporter) where handled_at is null do nothing
		returning `+reportCols, string(c.ID), string(c.Slug), reporter)
	r, err := scanReport(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Report{}, false, nil
	}
	return r, err == nil, wrap("add report", err)
}

// Reports lists reports newest first; openOnly hides handled ones.
func (s *Store) Reports(ctx context.Context, openOnly bool, limit int) ([]Report, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `select `+reportCols+` from reports
		where (not $1 or handled_at is null) order by created_at desc, id desc limit $2`, openOnly, limit)
	if err != nil {
		return nil, wrap("reports", err)
	}
	defer rows.Close()
	out := []Report{}
	for rows.Next() {
		r, err := scanReport(rows)
		if err != nil {
			return nil, wrap("reports", err)
		}
		out = append(out, r)
	}
	return out, wrap("reports", rows.Err())
}

// Report reads one.
func (s *Store) Report(ctx context.Context, id int64) (Report, error) {
	r, err := scanReport(s.pool.QueryRow(ctx, `select `+reportCols+` from reports where id = $1`, id))
	return r, wrap("report", err)
}

// ErrAlreadyHandled reports a report someone else got to first.
var ErrAlreadyHandled = errors.New("store: the report was already handled")

// HandleReport closes a report with an action and writes the audit row, in one
// transaction. Only one caller wins; the other gets ErrAlreadyHandled. For
// ReportDeleteCode the code is deleted in the same transaction and every other
// open report on it is closed with it. Banning the reporter is the caller's
// next step (BanUser), after this returns.
func (s *Store) HandleReport(ctx context.Context, id, by int64, action string) (Report, error) {
	switch action {
	case ReportDismiss, ReportDeleteCode, ReportBan:
	default:
		return Report{}, ErrInvalid
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Report{}, wrap("handle report", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	r, err := scanReport(tx.QueryRow(ctx, `
		update reports set handled_by = $2, handled_at = now(), action = $3
		 where id = $1 and handled_at is null returning `+reportCols, id, by, action))
	if errors.Is(err, pgx.ErrNoRows) {
		var exists bool
		_ = tx.QueryRow(ctx, `select exists(select 1 from reports where id = $1)`, id).Scan(&exists)
		if exists {
			return Report{}, ErrAlreadyHandled
		}
		return Report{}, ErrNotFound
	}
	if err != nil {
		return Report{}, wrap("handle report", err)
	}
	if action == ReportDeleteCode {
		if _, err := tx.Exec(ctx, `
			update reports set handled_by = $2, handled_at = now(), action = 'code_deleted'
			 where code_id = $1 and handled_at is null`, string(r.CodeID), by); err != nil {
			return Report{}, wrap("handle report", err)
		}
		if _, err := tx.Exec(ctx, `delete from codes where id = $1`, string(r.CodeID)); err != nil {
			return Report{}, wrap("handle report", err)
		}
	}
	if err := auditTx(ctx, tx, Audit{Actor: by, Action: "report." + action, Target: r.CodeSlug,
		Detail: "report " + itoa(r.ID) + " from " + itoa(r.Reporter)}); err != nil {
		return Report{}, err
	}
	return r, wrap("handle report", tx.Commit(ctx))
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// ── listing and search (ungated codes only) ────────────────────────────────

// Listed is one line of a list: a code anyone may see.
type Listed struct {
	Slug       string
	Title      string
	Deliveries int
}

// ungated is the one definition of "a code a stranger may be told exists":
// the same predicate as inline search. A code behind a membership lock, a
// password or a subscription is never listed (UP-04).
const ungated = `not c.named_links_only and c.enabled and cardinality(c.require_membership) = 0 and c.password_hash is null
	and c.entitlement is null and (c.expires_at is null or c.expires_at > now())
	and exists (select 1 from code_items i where i.code_id = c.id)
	and ` + archiveOpen + `
`

// ListKind picks a list.
type ListKind string

// The lists.
const (
	ListNewest  ListKind = "newest"  // most recently added
	ListPopular ListKind = "popular" // most delivered in the last 7 days
	ListTop     ListKind = "top"     // most delivered ever
)

// ListUngated returns up to limit ungated codes for a list, with their real
// delivery counts. Popular and top skip codes nobody has received.
func (s *Store) ListUngated(ctx context.Context, kind ListKind, limit int) ([]Listed, error) {
	if limit <= 0 || limit > 30 {
		limit = 10
	}
	q := `select c.slug, c.title, count(d.id) from codes c left join deliveries d on d.code_id = c.id`
	switch kind {
	case ListNewest:
		q += ` where ` + ungated + ` group by c.instance_id, c.id order by c.created_at desc, c.slug limit $1`
	case ListPopular:
		q = `select c.slug, c.title, count(d.id) from codes c join deliveries d on d.code_id = c.id
			and d.delivered_at > now() - interval '7 days'
			where ` + ungated + ` group by c.instance_id, c.id order by count(d.id) desc, c.created_at desc, c.slug limit $1`
	case ListTop:
		q += ` where ` + ungated + ` group by c.instance_id, c.id having count(d.id) > 0 order by count(d.id) desc, c.created_at desc, c.slug limit $1`
	default:
		return nil, ErrInvalid
	}
	rows, err := s.pool.Query(ctx, q, limit)
	if err != nil {
		return nil, wrap("list", err)
	}
	defer rows.Close()
	out := []Listed{}
	for rows.Next() {
		var l Listed
		if err := rows.Scan(&l.Slug, &l.Title, &l.Deliveries); err != nil {
			return nil, wrap("list", err)
		}
		out = append(out, l)
	}
	return out, wrap("list", rows.Err())
}

var mediaWords = map[string]string{
	"video": "video", "ویدیو": "video", "فیلم": "video", "ویدئو": "video",
	"photo": "photo", "عکس": "photo", "تصویر": "photo",
	"audio": "audio", "صوت": "audio", "موزیک": "audio", "آهنگ": "audio",
	"document": "document", "سند": "document", "فایل": "document",
	"voice": "voice", "ویس": "voice",
	"animation": "animation", "gif": "animation", "گیف": "animation",
	"sticker": "sticker", "استیکر": "sticker",
}

// SearchUngated finds ungated codes by slug, title, a caption, or a media
// word ("video", "عکس"). Gated codes are never returned.
func (s *Store) SearchUngated(ctx context.Context, text string, limit int) ([]Listed, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return []Listed{}, nil
	}
	if limit <= 0 || limit > 30 {
		limit = 10
	}
	var rows pgx.Rows
	var err error
	if kind, ok := mediaWords[strings.ToLower(text)]; ok {
		rows, err = s.pool.Query(ctx, `select c.slug, c.title, 0 from codes c where `+ungated+`
			and exists (select 1 from code_items i where i.code_id = c.id and i.kind = $1)
			order by c.created_at desc limit $2`, kind, limit)
	} else {
		like := "%" + escapeLike(strings.ToLower(text)) + "%"
		rows, err = s.pool.Query(ctx, `select c.slug, c.title, 0 from codes c where `+ungated+`
			and (lower(c.title) like $1 escape '\' or c.slug like $1 escape '\'
			     or exists (select 1 from code_items i where i.code_id = c.id and lower(i.caption) like $1 escape '\'))
			order by c.title limit $2`, like, limit)
	}
	if err != nil {
		return nil, wrap("search", err)
	}
	defer rows.Close()
	out := []Listed{}
	for rows.Next() {
		var l Listed
		if err := rows.Scan(&l.Slug, &l.Title, &l.Deliveries); err != nil {
			return nil, wrap("search", err)
		}
		out = append(out, l)
	}
	return out, wrap("search", rows.Err())
}

// ── resets and bulk tools ──────────────────────────────────────────────────

// UserDelivery is one code a person received.
type UserDelivery struct {
	Slug    string
	Title   string
	Counted int // toward the limit
	Total   int // ever
	Last    time.Time
}

// UserDeliveries lists the codes a person received, newest first.
func (s *Store) UserDeliveries(ctx context.Context, telegramID int64, limit int) ([]UserDelivery, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		select c.slug, c.title, count(*) filter (where d.counted), count(*), max(d.delivered_at)
		  from deliveries d join codes c on c.id = d.code_id
		 where d.telegram_id = $1 group by c.instance_id, c.id order by max(d.delivered_at) desc limit $2`, telegramID, limit)
	if err != nil {
		return nil, wrap("user deliveries", err)
	}
	defer rows.Close()
	out := []UserDelivery{}
	for rows.Next() {
		var u UserDelivery
		if err := rows.Scan(&u.Slug, &u.Title, &u.Counted, &u.Total, &u.Last); err != nil {
			return nil, wrap("user deliveries", err)
		}
		out = append(out, u)
	}
	return out, wrap("user deliveries", rows.Err())
}

// ResetUserDownloads stops a person's deliveries counting toward the download
// limit (all codes, or only slug). The history stays. Returns how many rows
// stopped counting. Audited.
func (s *Store) ResetUserDownloads(ctx context.Context, actor, telegramID int64, slug string) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, wrap("reset downloads", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		update deliveries set counted = false
		 where telegram_id = $1 and counted
		   and ($2 = '' or code_id = (select id from codes where slug = $2))`, telegramID, slug)
	if err != nil {
		return 0, wrap("reset downloads", err)
	}
	target := itoa(telegramID)
	if slug != "" {
		target += " " + slug
	}
	if err := auditTx(ctx, tx, Audit{Actor: actor, Action: "downloads.reset_user", Target: target, Detail: itoa(tag.RowsAffected()) + " rows"}); err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), wrap("reset downloads", tx.Commit(ctx))
}

// CountedDeliveries counts the rows a "reset everybody" would touch.
func (s *Store) CountedDeliveries(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `select count(*) from deliveries where counted`).Scan(&n)
	return n, wrap("counted deliveries", err)
}

// CountCodes counts the codes.
func (s *Store) CountCodes(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `select count(*) from codes`).Scan(&n)
	return n, wrap("count codes", err)
}

// ErrNotConfirmed reports a bulk tool whose typed confirmation did not match.
var ErrNotConfirmed = errors.New("store: the confirmation does not match")

// RunBulk applies a bulk tool after checking the typed confirmation against the
// current count, and writes the audit row, all in one transaction. arg is "1"/"0"
// for Protect and seconds for AutoDelete. It returns how many rows changed.
func (s *Store) RunBulk(ctx context.Context, actor int64, a bulk.Action, arg int, typed string) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, wrap("bulk", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var n int
	countSQL := `select count(*) from codes`
	if a == bulk.ResetDownload {
		countSQL = `select count(*) from deliveries where counted`
	}
	if !a.Valid() {
		return 0, ErrInvalid
	}
	if err := tx.QueryRow(ctx, countSQL).Scan(&n); err != nil {
		return 0, wrap("bulk", err)
	}
	if !bulk.Confirmed(a, n, typed) {
		return 0, ErrNotConfirmed
	}
	var tag interface{ RowsAffected() int64 }
	detail := ""
	switch a {
	case bulk.Protect:
		t, err := tx.Exec(ctx, `update codes set protect_content = $1`, arg == 1)
		if err != nil {
			return 0, wrap("bulk", err)
		}
		tag, detail = t, "on="+itoa(int64(arg))
	case bulk.AutoDelete:
		if arg < 0 || arg > code.MaxAutoDeleteSeconds {
			return 0, ErrInvalid
		}
		t, err := tx.Exec(ctx, `update codes set auto_delete_after_s = $1`, arg)
		if err != nil {
			return 0, wrap("bulk", err)
		}
		tag, detail = t, "seconds="+itoa(int64(arg))
	case bulk.DeleteAll:
		t, err := tx.Exec(ctx, `delete from codes`)
		if err != nil {
			return 0, wrap("bulk", err)
		}
		tag = t
	case bulk.ResetDownload:
		t, err := tx.Exec(ctx, `update deliveries set counted = false where counted`)
		if err != nil {
			return 0, wrap("bulk", err)
		}
		tag = t
	}
	if err := auditTx(ctx, tx, Audit{Actor: actor, Action: "bulk." + string(a), Detail: strings.TrimSpace(itoa(tag.RowsAffected()) + " rows " + detail)}); err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), wrap("bulk", tx.Commit(ctx))
}
