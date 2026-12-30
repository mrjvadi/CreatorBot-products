package store

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/backup"
)

// Backup export (Lane G, P-160, bug B1).
//
// The old export read `Codes(ctx, 500)`, so an instance with more than 500
// codes got a file that silently stopped at 500. This one pages through every
// code by slug, 200 at a time, inside a single repeatable-read snapshot (the
// file is one moment in time, not a blend of what changed while it was being
// written) and writes each code as it goes, so memory does not grow with the
// catalogue.
//
// If anything fails after the first byte is written the stream is left
// unterminated, which is invalid JSON: a truncated backup can never be mistaken
// for a complete one.

const backupPage = 200

// BackupMeta is what an export needs to know about its caller.
type BackupMeta struct {
	Instance    string
	Fingerprint string // the running token's
	Now         time.Time
	By          int64
	Source      string // panel | bot
}

// BackupStats says what an export wrote.
type BackupStats struct {
	Codes int
	Items int
	Bytes int64
}

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// WriteBackup streams a complete backup of this instance to w.
func (s *Store) WriteBackup(ctx context.Context, w io.Writer, m BackupMeta) (BackupStats, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return BackupStats{}, wrap("backup", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	settings, err := backupSettings(ctx, tx)
	if err != nil {
		return BackupStats{}, err
	}
	var storageChat int64
	_, _ = fmt.Sscan(strings.TrimSpace(settings0(ctx, tx, SettingStorageChat)), &storageChat)
	admins, err := backupAdmins(ctx, tx)
	if err != nil {
		return BackupStats{}, err
	}
	folders, err := backupFolders(ctx, tx)
	if err != nil {
		return BackupStats{}, err
	}
	locks, err := backupLocks(ctx, tx)
	if err != nil {
		return BackupStats{}, err
	}
	plans, err := backupPlans(ctx, tx)
	if err != nil {
		return BackupStats{}, err
	}

	cw := &countWriter{w: w}
	enc := backup.NewEncoder(cw)
	err = enc.Begin(backup.Header{
		Instance: m.Instance, TakenAt: m.Now.UTC(), TokenFingerprint: m.Fingerprint, StorageChat: storageChat,
		Note: "Codes, items, folders, locks, plans, settings, admins, discount codes and invitations. No payments or balances. No gateway keys and no secrets are in this file. " +
			"A Telegram file_id works only with the bot token it was uploaded through; an item with a storage-channel copy survives a token change, the others must be sent again.",
	}, settings, admins, folders, locks, plans)
	if err != nil {
		return BackupStats{}, wrap("backup", err)
	}

	growth, err := backupGrowth(ctx, tx)
	if err != nil {
		return BackupStats{}, err
	}
	if err := enc.Growth(growth); err != nil {
		return BackupStats{}, wrap("backup", err)
	}

	after := ""
	for {
		page, err := backupCodes(ctx, tx, after, backupPage)
		if err != nil {
			return BackupStats{}, err
		}
		for _, c := range page {
			if err := enc.Code(c); err != nil {
				return BackupStats{}, wrap("backup", err)
			}
		}
		if len(page) < backupPage {
			break
		}
		after = page[len(page)-1].Slug
	}
	if err := enc.End(); err != nil {
		return BackupStats{}, wrap("backup", err)
	}
	codes, items := enc.Counts()
	st := BackupStats{Codes: codes, Items: items, Bytes: cw.n}
	_ = tx.Commit(ctx)

	// Best effort: a history row is not worth failing a backup that was
	// delivered in full.
	if m.By != 0 {
		src := m.Source
		if src != "bot" {
			src = "panel"
		}
		_, _ = s.pool.Exec(ctx, `insert into backup_runs (source, codes, items, bytes, created_by) values ($1,$2,$3,$4,$5)`,
			src, st.Codes, st.Items, st.Bytes, m.By)
	}
	return st, nil
}

func settings0(ctx context.Context, q pgx.Tx, key string) string {
	var v string
	_ = q.QueryRow(ctx, `select value from settings where key = $1`, key).Scan(&v)
	return v
}

func backupSettings(ctx context.Context, tx pgx.Tx) (map[string]string, error) {
	// An older binary can edit minutes after a rollback. Do not revive the
	// superseded seconds value when restore gives both rows a fresh timestamp.
	rows, err := tx.Query(ctx, `
  select s.key, s.value from settings s
  where s.key <> $1 or not exists (
   select 1 from settings legacy where legacy.key = $2 and legacy.updated_at > s.updated_at
  )
  order by s.key`, SettingDefaultAutoDelSeconds, SettingDefaultAutoDel)
	if err != nil {
		return nil, wrap("backup settings", err)
	}
	defer rows.Close()
	all := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, wrap("backup settings", err)
		}
		all[k] = v
	}
	if err := rows.Err(); err != nil {
		return nil, wrap("backup settings", err)
	}
	if err := backupTexts(ctx, tx, all); err != nil {
		return nil, wrap("backup texts", err)
	}
	return backup.FilterSettings(all), nil
}

func backupAdmins(ctx context.Context, tx pgx.Tx) ([]backup.Admin, error) {
	rows, err := tx.Query(ctx, `
		select telegram_id, is_owner, manage_codes, manage_settings, manage_admins, manage_users, broadcast, view_stats
		  from admins order by is_owner desc, created_at, telegram_id`)
	if err != nil {
		return nil, wrap("backup admins", err)
	}
	defer rows.Close()
	var out []backup.Admin
	for rows.Next() {
		var a backup.Admin
		if err := rows.Scan(&a.TelegramID, &a.Owner, &a.ManageCodes, &a.ManageSettings, &a.ManageAdmins, &a.ManageUsers, &a.Broadcast, &a.ViewStats); err != nil {
			return nil, wrap("backup admins", err)
		}
		out = append(out, a)
	}
	return out, wrap("backup admins", rows.Err())
}

func backupFolders(ctx context.Context, tx pgx.Tx) ([]backup.Folder, error) {
	rows, err := tx.Query(ctx, `select id, slug, title, coalesce(parent_id, ''), sort_order from folders order by created_at, id`)
	if err != nil {
		return nil, wrap("backup folders", err)
	}
	defer rows.Close()
	var out []backup.Folder
	for rows.Next() {
		var f backup.Folder
		if err := rows.Scan(&f.ID, &f.Slug, &f.Title, &f.ParentID, &f.SortOrder); err != nil {
			return nil, wrap("backup folders", err)
		}
		out = append(out, f)
	}
	return out, wrap("backup folders", rows.Err())
}

func backupLocks(ctx context.Context, tx pgx.Tx) ([]backup.Lock, error) {
	rows, err := tx.Query(ctx, `
		select kind, mode, coalesce(chat_id, 0), title, url, coalesce(member_cap, 0), active, join_request, request_url
		  from instance_locks order by created_at, id`)
	if err != nil {
		return nil, wrap("backup locks", err)
	}
	defer rows.Close()
	var out []backup.Lock
	for rows.Next() {
		var l backup.Lock
		if err := rows.Scan(&l.Kind, &l.Mode, &l.ChatID, &l.Title, &l.URL, &l.MemberCap, &l.Active, &l.JoinRequest, &l.RequestURL); err != nil {
			return nil, wrap("backup locks", err)
		}
		out = append(out, l)
	}
	return out, wrap("backup locks", rows.Err())
}

func backupPlans(ctx context.Context, tx pgx.Tx) ([]backup.Plan, error) {
	rows, err := tx.Query(ctx, `select id, title, price_minor, currency, case when lifetime then 0 else duration_days end, active, sort_order from sub_plans order by id`)
	if err != nil {
		return nil, wrap("backup plans", err)
	}
	defer rows.Close()
	var out []backup.Plan
	for rows.Next() {
		var p backup.Plan
		if err := rows.Scan(&p.ID, &p.Title, &p.PriceMinor, &p.Currency, &p.DurationDays, &p.Active, &p.SortOrder); err != nil {
			return nil, wrap("backup plans", err)
		}
		out = append(out, p)
	}
	return out, wrap("backup plans", rows.Err())
}

// backupCodes reads one page of codes after the given slug, with their items.
func backupCodes(ctx context.Context, tx pgx.Tx, after string, limit int) ([]backup.Code, error) {
	rows, err := tx.Query(ctx, `select `+codeColumns+` from codes where slug > $1 order by slug limit $2`, after, limit)
	if err != nil {
		return nil, wrap("backup codes", err)
	}
	var out []backup.Code
	index := map[string]int{}
	ids := []string{}
	for rows.Next() {
		c, err := scanCode(rows)
		if err != nil {
			rows.Close()
			return nil, wrap("backup codes", err)
		}
		bc := backup.Code{
			ID: string(c.ID), Slug: string(c.Slug), Title: c.Title, Folder: c.Folder, Enabled: c.Enabled,
			Locks: c.Gates.RequireMembership, PasswordHash: c.Gates.PasswordHash, Limit: c.Gates.MaxDownloadsPerUser,
			AutoDeleteSecs: int(c.Gates.AutoDeleteAfter / time.Second), Entitlement: c.Gates.Entitlement,
			ProtectContent: c.ProtectContent, MaxTotal: c.Gates.MaxTotalDeliveries, SortOrder: c.SortOrder,
			Items: []backup.Item{}, CreatedAt: c.CreatedAt,
		}
		if !c.Gates.ExpiresAt.IsZero() {
			t := c.Gates.ExpiresAt
			bc.ExpiresAt = &t
		}
		index[string(c.ID)] = len(out)
		ids = append(ids, string(c.ID))
		out = append(out, bc)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, wrap("backup codes", err)
	}
	if len(ids) == 0 {
		return out, nil
	}
	irows, err := tx.Query(ctx, `
		select code_id, position, kind, file_id, file_unique_id, token_fingerprint, caption,
		       caption_entities, caption_above,
		       coalesce(cover_file_id, ''), coalesce(cover_unique_id, ''), coalesce(cover_token_fingerprint, ''),
		       coalesce(storage_chat_id, 0), coalesce(storage_message_id, 0),
		       coalesce(ref_chat_id, 0), coalesce(ref_message_id, 0),
		       coalesce(link_url, ''), coalesce(link_text, '')
		  from code_items where code_id = any($1) order by code_id, position`, ids)
	if err != nil {
		return nil, wrap("backup items", err)
	}
	defer irows.Close()
	for irows.Next() {
		var (
			codeID   string
			it       backup.Item
			entities []byte
			cover    backup.Cover
		)
		if err := irows.Scan(&codeID, &it.Position, &it.Kind, &it.FileID, &it.FileUniqueID, &it.TokenFingerprint, &it.Caption,
			&entities, &it.CaptionAbove, &cover.FileID, &cover.FileUniqueID, &cover.TokenFingerprint,
			&it.StorageChatID, &it.StorageMessageID, &it.RefChatID, &it.RefMessageID, &it.LinkURL, &it.LinkText); err != nil {
			return nil, wrap("backup items", err)
		}
		if len(entities) > 0 {
			if err := json.Unmarshal(entities, &it.CaptionEntities); err != nil {
				return nil, fmt.Errorf("backup: caption entities of %s/%d: %w", codeID, it.Position, err)
			}
		}
		if cover.FileID != "" {
			cv := cover
			it.Cover = &cv
		}
		i := index[codeID]
		out[i].Items = append(out[i].Items, it)
	}
	if err := irows.Err(); err != nil {
		return nil, wrap("backup items", err)
	}
	return out, backupLinks(ctx, tx, out, index, ids)
}

// ── history ────────────────────────────────────────────────────────────────

// BackupRun is one backup file that was produced.
type BackupRun struct {
	ID        int64
	Source    string
	Codes     int
	Items     int
	Bytes     int64
	CreatedBy int64
	CreatedAt time.Time
}

// BackupRuns lists the newest backups first.
func (s *Store) BackupRuns(ctx context.Context, limit int) ([]BackupRun, error) {
	if limit <= 0 || limit > 200 {
		limit = 30
	}
	rows, err := s.pool.Query(ctx, `select id, source, codes, items, bytes, created_by, created_at from backup_runs order by id desc limit $1`, limit)
	if err != nil {
		return nil, wrap("list backups", err)
	}
	defer rows.Close()
	out := []BackupRun{}
	for rows.Next() {
		var r BackupRun
		if err := rows.Scan(&r.ID, &r.Source, &r.Codes, &r.Items, &r.Bytes, &r.CreatedBy, &r.CreatedAt); err != nil {
			return nil, wrap("list backups", err)
		}
		out = append(out, r)
	}
	return out, wrap("list backups", rows.Err())
}
