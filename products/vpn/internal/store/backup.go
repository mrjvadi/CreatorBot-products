package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// backupTables is the allow-list of what a backup carries, column by column: a
// column that is added later stays out until someone decides it may leave the
// database. Panel addresses and credentials, subscription links and page
// tokens, stock configs, token hashes and the passphrase are never here.
func backupTables() map[string]string {
	return map[string]string{
		"admins":            "telegram_id, is_owner, can_panels, can_catalog, can_users, can_payments, can_settings, can_admins, can_stats, read_only, added_by, created_at",
		"panels":            "id, name, kind, enabled, inbounds, created_at",
		"locations":         "id, label, sort, visible, created_at",
		"location_panels":   "location_id, panel_id",
		"categories":        "id, title, sort, visible",
		"configs":           "id, panel_id, remote_ref, title, protocol, network, security, port, enabled",
		"config_locations":  "config_id, location_id",
		"config_categories": "config_id, category_id",
		"config_hosts":      "id, config_id, inbound, sort, enabled, remark, display", // not data: it holds addresses; display keeps its kind
		"service_configs":   "service_id, config_id",
		"subs":              "id, name, enabled, created_at",
		"sub_items":         "id, sub_id, sort, config_id, inbound, host_id",
		"sub_info_lines":    "id, sub_id, sort, text, enabled",
		"service_accounts":  "service_id, panel_id, username, made, counted, last_remote", // not links: credentials
		"products":          "id, category_id, title, volume_gb, days, price_minor, currency, user_limit, visible, sort, sub_id",
		"product_locations": "product_id, location_id",
		"users":             "telegram_id, joined_at, blocked, phone, tg_username, invited_by, last_seen_at, first_name",
		"services":          "id, user_id, product_id, product_title, price_minor, currency, panel_id, location_id, remote_username, status, volume_bytes, used_bytes, expires_at, created_at, removed_at, order_id, note, is_trial, custom_gb, custom_days, sub_id",
		"orders":            "id, user_id, kind, status, amount_minor, currency, product_id, service_id, created_at, updated_at, base_minor, discount_minor, discount_code",
		"payments":          "id, order_id, method, status, amount_minor, currency, decided_by, decided_at, created_at, stars",
		"wallet_balances":   "telegram_id, currency, balance, updated_at",
		"wallet_ledger":     "id, telegram_id, currency, delta, balance_after, reason, payment_id, ref, actor, note, created_at",
		"settings":          "key, value",
		"bot_texts":         "key, value, hidden",
		"sub_page":          "brand, look, accent, background, foreground, support_url",
		"discount_codes":    "id, code, percent, amount_minor, currency, max_uses, per_user, min_order_minor, expires_at, enabled",
		"discount_uses":     "order_id, code_id, user_id, created_at, released_at",
		"trial_claims":      "id, user_id, service_id, created_at",
		"referral_rewards":  "order_id, inviter_id, invitee_id, amount_minor, currency, created_at, reversed_at, reversed_minor",
		"broadcasts":        "id, audience, body, button_title, button_url, status, created_by, created_at, finished_at",
		"posts":             "id, audience, kind, text, button_title, button_url, status, paused_at, created_by, created_at, finished_at, total, sent, failed, blocked, unknown",
		"locks":             "id, chat_id, title, url, link_source, active, position, created_at",
		"audit_log":         "id, at, actor, action, target, detail",
		"bot_user_lang":     "user_id, lang",
	}
}

// BackupExcluded says why a table is not in a backup.
func BackupExcluded() map[string]string {
	return map[string]string{
		"stock_items":          "ready configs are credentials",
		"api_tokens":           "credentials",
		"backup_config":        "holds the passphrase",
		"payment_messages":     "ids of chat messages, useless elsewhere",
		"service_actions":      "retry keys",
		"broadcast_recipients": "the send's progress",
		"broadcast_messages":   "ids of chat messages, useless elsewhere",
		"code_tries":           "a rate limit window",
		"share_alerts":         "an alert's memory",
		"bot_text_state":       "the save counter",
		"bot_text_history":     "earlier versions of the texts",
		"bot_text_failures":    "a notice for the panel",
		// the engine's tables: rebuilt at start from settings and payments;
		// revisit when the panel edits methods there
		"pay_methods":  "gateway secrets; rebuilt from the settings",
		"pay_cards":    "rebuilt from the settings",
		"pay_access":   "not edited yet",
		"pay_details":  "rebuilt from the payments rows",
		"pay_deposits": "raw bank messages",
		"pay_events":   "payment history of the engine",
	}
}

// BackupTables names what Export returns.
func BackupTables() []string {
	out := []string{}
	for t := range backupTables() {
		out = append(out, t)
	}
	return out
}

// Export writes the allow-listed columns of this instance's rows to w as one
// JSON object {"table":[rows…]}, all from one snapshot. Rows are written as
// they arrive, so memory does not grow with the size of the shop.
func (s *Store) Export(ctx context.Context, w io.Writer) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return wrap("export", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tables := backupTables()
	out := &sink{w: w}
	out.text("{")
	for i, table := range slices.Sorted(maps.Keys(tables)) {
		if i > 0 {
			out.text(",")
		}
		out.text(`"` + table + `":[`)
		if err := exportRows(ctx, tx, out, table, tables[table]); err != nil {
			return wrap("export "+table, err)
		}
		out.text("]")
	}
	out.text("}")
	if out.err != nil {
		return fmt.Errorf("export: write: %w", out.err)
	}
	return wrap("export", tx.Commit(ctx))
}

// exportQuery builds the export query for one allow-listed table. The
// allow-list is enforced here, not only where the map is built, and every
// identifier is quoted on its own, so a name outside the list or carrying
// SQL punctuation is refused instead of reaching the database.
func exportQuery(table, cols string) (string, error) {
	allowed, ok := backupTables()[table]
	if !ok || allowed != cols {
		return "", fmt.Errorf("export: table %q is not allow-listed", table)
	}
	quoted := make([]string, 0, 8)
	for _, col := range strings.Split(cols, ",") {
		quoted = append(quoted, pgx.Identifier{strings.TrimSpace(col)}.Sanitize())
	}
	return fmt.Sprintf(`select row_to_json(t)::text from (select %s from %s) t`,
		strings.Join(quoted, ", "), pgx.Identifier{table}.Sanitize()), nil
}

func exportRows(ctx context.Context, tx pgx.Tx, out *sink, table, cols string) error {
	query, err := exportQuery(table, cols)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for n := 0; rows.Next() && out.err == nil; n++ {
		if n > 0 {
			out.text(",")
		}
		out.bytes(rows.RawValues()[0]) // text is the same bytes on the wire
	}
	return rows.Err()
}

// sink keeps the first write error.
type sink struct {
	w   io.Writer
	err error
}

func (s *sink) bytes(b []byte) {
	if s.err == nil {
		_, s.err = s.w.Write(b)
	}
}

func (s *sink) text(t string) { s.bytes([]byte(t)) }

// BackupConfig is when backups are sent. The passphrase is never listed.
type BackupConfig struct {
	HasPassphrase bool
	EveryHours    int
	LastSentAt    *time.Time
	LastError     string // "", build, too_big, send
	// Unfinished counts automatic attempts that never came back (the process
	// died); at MaxUnfinished no more are made until the settings are saved.
	Unfinished int
}

// BackupConfig returns the stored choice, or the zero value.
func (s *Store) BackupConfig(ctx context.Context) (BackupConfig, error) {
	var c BackupConfig
	err := s.pool.QueryRow(ctx, `select passphrase_sealed is not null, every_hours, last_sent_at, last_error, unfinished from backup_config`).
		Scan(&c.HasPassphrase, &c.EveryHours, &c.LastSentAt, &c.LastError, &c.Unfinished)
	if errors.Is(err, pgx.ErrNoRows) {
		return BackupConfig{}, nil
	}
	return c, wrap("backup config", err)
}

// SetBackupConfig stores the interval and, when passphrase is not empty, a new
// passphrase (sealed). An interval needs a passphrase to exist.
func (s *Store) SetBackupConfig(ctx context.Context, everyHours int, passphrase string) error {
	var sealed []byte
	if passphrase != "" {
		var err error
		if sealed, err = s.box.Seal(passphrase, s.aad("backup")); err != nil {
			return fmt.Errorf("store: seal passphrase: %w", err)
		}
	}
	tag, err := s.pool.Exec(ctx, `insert into backup_config as b (every_hours, passphrase_sealed)
		select $1::int, $2::bytea where $1::int = 0 or $2::bytea is not null or exists (select 1 from backup_config where passphrase_sealed is not null)
		on conflict (instance_id) do update set every_hours = $1, passphrase_sealed = coalesce($2, b.passphrase_sealed), unfinished = 0`,
		everyHours, sealed)
	if err != nil {
		return wrap("set backup config", err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("set backup config", ErrInvalid)
	}
	return nil
}

// BackupPassphrase opens the stored passphrase; "" when none is set.
func (s *Store) BackupPassphrase(ctx context.Context) (string, error) {
	var sealed []byte
	err := s.pool.QueryRow(ctx, `select passphrase_sealed from backup_config where passphrase_sealed is not null`).Scan(&sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", wrap("backup passphrase", err)
	}
	p, err := s.box.Open(sealed, s.aad("backup"))
	if err != nil {
		return "", fmt.Errorf("store: open passphrase: %w", err)
	}
	return p, nil
}

// MaxUnfinished is how many attempts may die before automatic backups stop.
// The bot's restart policy gives up after five crashes, so it is below that.
const MaxUnfinished = 3

// ClaimBackup takes the next automatic backup if one is due at now, so one
// caller sends it. A failed one is due again after retry; one that never
// finished waits four times retry, then 96 times (a day for 15 minutes), and
// after MaxUnfinished of them nothing is claimed until the settings are saved.
func (s *Store) ClaimBackup(ctx context.Context, now time.Time, retry time.Duration) (bool, error) {
	tag, err := s.pool.Exec(ctx, `update backup_config set last_attempt_at = $1, unfinished = unfinished + 1
		where every_hours > 0 and passphrase_sealed is not null and unfinished < $3
		and (last_sent_at is null or last_sent_at <= $1::timestamptz - make_interval(hours => every_hours))
		and (last_attempt_at is null or last_attempt_at <= $1::timestamptz
			- make_interval(secs => $2::float8 * case unfinished when 0 then 1 when 1 then 4 else 96 end))`,
		now, retry.Seconds(), MaxUnfinished)
	if err != nil {
		return false, wrap("claim backup", err)
	}
	return tag.RowsAffected() == 1, nil
}

// FinishBackup records how the claimed backup went; failure is "" on success.
func (s *Store) FinishBackup(ctx context.Context, now time.Time, failure string) error {
	_, err := s.pool.Exec(ctx, `update backup_config set last_error = $2, unfinished = 0,
		last_sent_at = case when $2 = '' then $1 else last_sent_at end`, now, failure)
	return wrap("finish backup", err)
}
