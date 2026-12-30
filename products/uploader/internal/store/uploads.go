package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/upload"
)

// Lane H: user uploads with an admin approval queue (migration 0012). Every
// table rides on the connection's instance (RLS) like the rest of the store.
// The vocabulary is in internal/upload; this is the rows and the three things
// that must be atomic:
//
//   - taking a unit of a person's daily quota (one insert .. on conflict ..
//     where count < cap), so two uploads at cap-1 cannot both pass;
//   - the claim of a decision (update .. where status = 'pending' returning),
//     so two admins pressing at once produce one winner;
//   - the code an approval makes, written in the same transaction as the claim,
//     so there is never an approved row without its code.

// The real store must satisfy the service's interface, or approvals vanish at
// run time with no error anywhere. Checked at build time.
var _ upload.Store = (*Store)(nil)

// ── settings ───────────────────────────────────────────────────────────────

// UploadSettings reads the three settings in one query. A key never written
// reads as its default, so a fresh instance has uploads off.
func (s *Store) UploadSettings(ctx context.Context) (upload.Settings, error) {
	m, err := s.SettingsByKeys(ctx, upload.Keys())
	if err != nil {
		return upload.Settings{}, err
	}
	return upload.FromValues(m), nil
}

// SaveUploadSettings validates and writes the three settings, with an audit
// row, in one transaction. by is the admin.
func (s *Store) SaveUploadSettings(ctx context.Context, v upload.Settings, by int64) error {
	if err := v.Validate(); err != nil {
		return fmt.Errorf("%s: %w", err, ErrInvalid)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("save upload settings", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for k, val := range v.Values() {
		if _, err := tx.Exec(ctx, `
			insert into settings (key, value) values ($1, $2)
			on conflict (instance_id, key) do update set value = excluded.value, updated_at = now()`, k, val); err != nil {
			return wrap("save upload settings", err)
		}
	}
	vals := v.Values()
	if err := auditTx(ctx, tx, Audit{Actor: by, Action: "uploads.settings",
		Detail: "on=" + vals[upload.KeyOn] + " daily_cap=" + vals[upload.KeyDailyCap] + " max_mb=" + vals[upload.KeyMaxMB]}); err != nil {
		return err
	}
	return wrap("save upload settings", tx.Commit(ctx))
}

// ── requests ───────────────────────────────────────────────────────────────

const uploadColumns = `id, telegram_id, uploader_name, uploader_username, kind, file_id, file_unique_id,
	token_fingerprint, file_size, caption, caption_entities, status, reject_reason, code_id, code_slug,
	coalesce(decided_by, 0), decided_at, created_at`

func scanUpload(row pgx.Row) (upload.Request, error) {
	var (
		r        upload.Request
		entities []byte
		decided  *time.Time
	)
	if err := row.Scan(&r.ID, &r.TelegramID, &r.Name, &r.Username, &r.Kind, &r.FileID, &r.FileUniqueID,
		&r.TokenFingerprint, &r.FileSize, &r.Caption, &entities, &r.Status, &r.RejectReason, &r.CodeID, &r.CodeSlug,
		&r.DecidedBy, &decided, &r.CreatedAt); err != nil {
		return upload.Request{}, err
	}
	r.DecidedAt = timeOrZero(decided)
	if err := json.Unmarshal(entities, &r.CaptionEntities); err != nil {
		return upload.Request{}, fmt.Errorf("caption entities of upload %d: %w", r.ID, err)
	}
	if len(r.CaptionEntities) == 0 {
		r.CaptionEntities = nil
	}
	return r, nil
}

// UploadRequest reads one request, or ErrNotFound.
func (s *Store) UploadRequest(ctx context.Context, id int64) (upload.Request, error) {
	r, err := scanUpload(s.pool.QueryRow(ctx, `select `+uploadColumns+` from upload_requests where id = $1`, id))
	return r, wrap("read upload", err)
}

// UploadRequests lists one status, newest first. before (a request id, 0 = from
// the top) pages: pass the last id of the previous page. next is that id when
// more remain, else 0.
func (s *Store) UploadRequests(ctx context.Context, status upload.Status, before int64, limit int) (out []upload.Request, next int64, err error) {
	if !status.Valid() {
		return nil, 0, fmt.Errorf("status must be pending, approved or rejected: %w", ErrInvalid)
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		select `+uploadColumns+` from upload_requests
		 where status = $1 and ($2::bigint = 0 or id < $2)
		 order by id desc limit $3`, string(status), before, limit+1)
	if err != nil {
		return nil, 0, wrap("list uploads", err)
	}
	defer rows.Close()
	out = []upload.Request{}
	for rows.Next() {
		r, err := scanUpload(rows)
		if err != nil {
			return nil, 0, wrap("list uploads", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, wrap("list uploads", err)
	}
	if len(out) > limit {
		out = out[:limit]
		next = out[len(out)-1].ID
	}
	return out, next, nil
}

// PendingUploads counts the requests waiting for a decision.
func (s *Store) PendingUploads(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `select count(*) from upload_requests where status = 'pending'`).Scan(&n)
	return n, wrap("count pending uploads", err)
}

// ── submitting ─────────────────────────────────────────────────────────────

// UploadSubmit is one file a user sent.
type UploadSubmit struct {
	TelegramID   int64
	Name         string
	Username     string
	Kind         code.Kind
	FileID       string
	FileUniqueID string
	Fingerprint  string
	Size         int64
	Caption      string
	Entities     []code.Entity
	// DailyCap is the settings' limit; Now decides which UTC day the unit is
	// taken from (the bot's injected clock).
	DailyCap int
	Now      time.Time
}

// UploadSubmitted says what SubmitUpload did.
type UploadSubmitted struct {
	Request upload.Request
	// Duplicate: the same person's identical file is still waiting. Nothing was
	// created and no quota was taken; Request is the one already waiting.
	Duplicate bool
	// Used is how many of today's units the person has used, this one included.
	Used int
	// Pending is how many requests wait now.
	Pending int
}

// SubmitUpload files a request, in one transaction: dedupe on the file, check
// the queue's size, take a unit of the person's daily quota, insert. The errors
// are upload.ErrQueueFull and upload.ErrQuota; neither leaves anything behind.
//
// A per-instance advisory lock serialises submissions, which is what makes the
// queue limit exact rather than "about". The quota statement is atomic on its
// own and would hold without it.
func (s *Store) SubmitUpload(ctx context.Context, in UploadSubmit) (UploadSubmitted, error) {
	switch {
	case in.TelegramID == 0, in.FileID == "", in.FileUniqueID == "", len(in.Fingerprint) != 16, in.Size <= 0,
		in.DailyCap < upload.MinDailyCap, in.Now.IsZero(), !upload.SupportedKind(in.Kind):
		return UploadSubmitted{}, fmt.Errorf("an upload needs a person, a supported file of known size and a limit: %w", ErrInvalid)
	}
	entities, err := json.Marshal(nonNilEntities(in.Entities))
	if err != nil {
		return UploadSubmitted{}, wrap("submit upload", err)
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return UploadSubmitted{}, wrap("submit upload", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended(uploader_current_instance() || ':uploads', 0))`); err != nil {
		return UploadSubmitted{}, wrap("submit upload", err)
	}

	// 1. The same file, same person, still waiting: tell them, take nothing.
	if dup, err := scanUpload(tx.QueryRow(ctx, `
		select `+uploadColumns+` from upload_requests
		 where telegram_id = $1 and file_unique_id = $2 and status = 'pending'`, in.TelegramID, in.FileUniqueID)); err == nil {
		return UploadSubmitted{Request: dup, Duplicate: true}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return UploadSubmitted{}, wrap("submit upload", err)
	}

	// 2. The queue is bounded, so storage cannot grow without limit.
	var pending int
	if err := tx.QueryRow(ctx, `select count(*) from upload_requests where status = 'pending'`).Scan(&pending); err != nil {
		return UploadSubmitted{}, wrap("submit upload", err)
	}
	if pending >= upload.QueueMax {
		return UploadSubmitted{Pending: pending}, upload.ErrQueueFull
	}

	// 3. One unit of today's quota, or nothing.
	day := upload.Day(in.Now)
	var used int
	err = tx.QueryRow(ctx, `
		insert into upload_quota (telegram_id, day, count) values ($1, $2, 1)
		on conflict (instance_id, telegram_id, day) do update set count = upload_quota.count + 1
		 where upload_quota.count < $3
		returning count`, in.TelegramID, day, in.DailyCap).Scan(&used)
	if errors.Is(err, pgx.ErrNoRows) {
		return UploadSubmitted{Pending: pending}, upload.ErrQuota
	}
	if err != nil {
		return UploadSubmitted{}, wrap("submit upload", err)
	}
	if used == 1 {
		// First upload of this person today: a good moment to forget old days.
		if _, err := tx.Exec(ctx, `delete from upload_quota where day < $1`, day.AddDate(0, 0, -30)); err != nil {
			return UploadSubmitted{}, wrap("submit upload", err)
		}
	}

	// 4. The request.
	req, err := scanUpload(tx.QueryRow(ctx, `
		insert into upload_requests (telegram_id, uploader_name, uploader_username, kind, file_id, file_unique_id,
		                             token_fingerprint, file_size, caption, caption_entities, created_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb, $11)
		returning `+uploadColumns,
		in.TelegramID, trunc(in.Name, 200), trunc(in.Username, 64), string(in.Kind), in.FileID, in.FileUniqueID,
		in.Fingerprint, in.Size, trunc(in.Caption, 4096), string(entities), in.Now))
	if err != nil {
		return UploadSubmitted{}, wrap("submit upload", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return UploadSubmitted{}, wrap("submit upload", err)
	}
	return UploadSubmitted{Request: req, Used: used, Pending: pending + 1}, nil
}

// ── deciding ───────────────────────────────────────────────────────────────

func newUploadCodeID() (code.ID, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return code.ID("c" + hex.EncodeToString(b[:])), nil
}

// ApproveUpload approves a pending request and creates its code, in one
// transaction: the claim (update .. where status = 'pending' and the file is
// this token's), the code with its one item, and the audit row. Either all of
// it happens or none, so there is never an approved request without a code, and
// two admins pressing at once get one code and one *upload.DecidedError.
//
// A request from another token is refused with upload.ErrWrongToken and stays
// pending: its file_id cannot be sent, so approving would only create a dead
// code.
func (s *Store) ApproveUpload(ctx context.Context, id int64, o upload.ApproveOptions) (upload.Request, code.Code, error) {
	if id <= 0 || o.By == 0 || len(o.Fingerprint) != 16 || o.Now.IsZero() {
		return upload.Request{}, code.Code{}, fmt.Errorf("an approval needs a request, an admin and the token's fingerprint: %w", ErrInvalid)
	}
	for try := 0; ; try++ {
		req, c, err := s.approveOnce(ctx, id, o)
		// Another writer took the generated slug between picking and saving it.
		if errors.Is(err, ErrConflict) && try < 3 {
			continue
		}
		return req, c, err
	}
}

func (s *Store) approveOnce(ctx context.Context, id int64, o upload.ApproveOptions) (upload.Request, code.Code, error) {
	slug, err := s.NextFreeSlug(ctx, o.Prefix)
	if err != nil {
		return upload.Request{}, code.Code{}, err
	}
	codeID, err := newUploadCodeID()
	if err != nil {
		return upload.Request{}, code.Code{}, wrap("approve upload", err)
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return upload.Request{}, code.Code{}, wrap("approve upload", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	req, err := scanUpload(tx.QueryRow(ctx, `
		update upload_requests
		   set status = 'approved', code_id = $2, code_slug = $3, decided_by = $4, decided_at = $5
		 where id = $1 and status = 'pending' and token_fingerprint = $6
		returning `+uploadColumns, id, string(codeID), string(slug), o.By, o.Now, o.Fingerprint))
	if errors.Is(err, pgx.ErrNoRows) {
		_ = tx.Rollback(ctx)
		return s.explainUndecided(ctx, id)
	}
	if err != nil {
		return upload.Request{}, code.Code{}, wrap("approve upload", err)
	}

	title := upload.Title(req.Caption)
	if title == "" {
		title = string(slug)
	}
	c, err := code.New(codeID, slug, title, o.By, o.Now)
	if err != nil {
		return upload.Request{}, code.Code{}, fmt.Errorf("%s: %w", strings.TrimPrefix(err.Error(), "code: "), ErrInvalid)
	}
	c, err = c.WithItem(code.Item{
		Kind: req.Kind, FileID: req.FileID, FileUniqueID: req.FileUniqueID,
		TokenFingerprint: req.TokenFingerprint, Caption: req.Caption, CaptionEntities: req.CaptionEntities,
	}, o.Now)
	if err != nil {
		return upload.Request{}, code.Code{}, fmt.Errorf("%s: %w", strings.TrimPrefix(err.Error(), "code: "), ErrInvalid)
	}
	c = s.ApplyNewCodeDefaults(ctx, c) // the instance's default forward lock / auto-delete, like any new code
	if err := writeCode(ctx, tx, c, false); err != nil {
		return upload.Request{}, code.Code{}, wrap("approve upload", err)
	}
	if err := auditTx(ctx, tx, Audit{Actor: o.By, Action: "upload.approve", Target: string(slug),
		Detail: "request " + strconv.FormatInt(id, 10) + " from " + strconv.FormatInt(req.TelegramID, 10)}); err != nil {
		return upload.Request{}, code.Code{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return upload.Request{}, code.Code{}, wrap("approve upload", err)
	}
	return req, c, nil
}

// RejectUpload rejects a pending request: it is claimed, its file_id is
// cleared and the reason kept (one of upload.Reasons, or ""). Rejection is
// final: with no file_id there is nothing left to approve. The row stays, for
// the log.
func (s *Store) RejectUpload(ctx context.Context, id, by int64, reason string, now time.Time) (upload.Request, error) {
	reason = strings.TrimSpace(reason)
	if id <= 0 || by == 0 || now.IsZero() || !upload.ValidReason(reason) {
		return upload.Request{}, fmt.Errorf("a rejection needs a request, an admin and a reason from the fixed set: %w", ErrInvalid)
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return upload.Request{}, wrap("reject upload", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	req, err := scanUpload(tx.QueryRow(ctx, `
		update upload_requests
		   set status = 'rejected', file_id = '', reject_reason = $2, decided_by = $3, decided_at = $4
		 where id = $1 and status = 'pending'
		returning `+uploadColumns, id, reason, by, now))
	if errors.Is(err, pgx.ErrNoRows) {
		_ = tx.Rollback(ctx)
		r, _, err := s.explainUndecided(ctx, id)
		return r, err
	}
	if err != nil {
		return upload.Request{}, wrap("reject upload", err)
	}
	detail := "request " + strconv.FormatInt(id, 10) + " from " + strconv.FormatInt(req.TelegramID, 10)
	if reason != "" {
		detail += " reason " + reason
	}
	if err := auditTx(ctx, tx, Audit{Actor: by, Action: "upload.reject", Target: strconv.FormatInt(id, 10), Detail: detail}); err != nil {
		return upload.Request{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return upload.Request{}, wrap("reject upload", err)
	}
	return req, nil
}

// explainUndecided answers why a claim matched nothing: no such request
// (ErrNotFound), already decided by someone (*upload.DecidedError with the
// request as it stands), or still pending, which for an approval can only mean
// the file belongs to another token (upload.ErrWrongToken).
func (s *Store) explainUndecided(ctx context.Context, id int64) (upload.Request, code.Code, error) {
	cur, err := scanUpload(s.pool.QueryRow(ctx, `select `+uploadColumns+` from upload_requests where id = $1`, id))
	if err != nil {
		return upload.Request{}, code.Code{}, wrap("read upload", err)
	}
	if cur.Status == upload.Pending {
		return cur, code.Code{}, upload.ErrWrongToken
	}
	return cur, code.Code{}, &upload.DecidedError{Request: cur}
}

// ── bans ───────────────────────────────────────────────────────────────────

// UploaderBanned reports whether a person is barred from uploading.
func (s *Store) UploaderBanned(ctx context.Context, telegramID int64) (bool, error) {
	var banned bool
	err := s.pool.QueryRow(ctx, `select exists (select 1 from upload_bans where telegram_id = $1)`, telegramID).Scan(&banned)
	return banned, wrap("read upload ban", err)
}

// UploadBans lists the barred people, newest first (at most 1000).
func (s *Store) UploadBans(ctx context.Context) ([]upload.Ban, error) {
	rows, err := s.pool.Query(ctx, `
		select telegram_id, banned_by, reason, created_at from upload_bans
		 order by created_at desc, telegram_id limit 1000`)
	if err != nil {
		return nil, wrap("list upload bans", err)
	}
	defer rows.Close()
	out := []upload.Ban{}
	for rows.Next() {
		var b upload.Ban
		if err := rows.Scan(&b.TelegramID, &b.BannedBy, &b.Reason, &b.CreatedAt); err != nil {
			return nil, wrap("list upload bans", err)
		}
		out = append(out, b)
	}
	return out, wrap("list upload bans", rows.Err())
}

// BanUploader bars a person from uploading (and only from uploading; the bot
// still serves them). Barring someone already barred updates the reason.
// Requests of theirs that already wait are left for an admin to decide.
func (s *Store) BanUploader(ctx context.Context, telegramID, by int64, reason string) error {
	if telegramID == 0 || by == 0 {
		return fmt.Errorf("an upload ban needs a person and an admin: %w", ErrInvalid)
	}
	reason = trunc(strings.TrimSpace(reason), 200)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("ban uploader", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		insert into upload_bans (telegram_id, banned_by, reason) values ($1, $2, $3)
		on conflict (instance_id, telegram_id) do update set banned_by = excluded.banned_by, reason = excluded.reason`,
		telegramID, by, reason); err != nil {
		return wrap("ban uploader", err)
	}
	if err := auditTx(ctx, tx, Audit{Actor: by, Action: "upload.ban", Target: strconv.FormatInt(telegramID, 10), Detail: reason}); err != nil {
		return err
	}
	return wrap("ban uploader", tx.Commit(ctx))
}

// UnbanUploader lifts an upload ban. ErrNotFound when there was none.
func (s *Store) UnbanUploader(ctx context.Context, telegramID, by int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("unban uploader", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `delete from upload_bans where telegram_id = $1`, telegramID)
	if err != nil {
		return wrap("unban uploader", err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("unban uploader", ErrNotFound)
	}
	if err := auditTx(ctx, tx, Audit{Actor: by, Action: "upload.unban", Target: strconv.FormatInt(telegramID, 10)}); err != nil {
		return err
	}
	return wrap("unban uploader", tx.Commit(ctx))
}
