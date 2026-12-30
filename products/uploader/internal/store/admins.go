package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/admin"
)

// ── admins ─────────────────────────────────────────────────────────────────

// EnsureOwner makes the renter the owner if no owner exists yet.
//
// Called at startup with PRODUCT_OWNER. It is idempotent by construction: the
// partial unique index allows one owner per instance, and the insert does
// nothing when there already is one — including when the existing owner is
// someone else, which is not this bot's to change. The renter is who the
// platform says, and the platform said it once, at provisioning.
func (s *Store) EnsureOwner(ctx context.Context, telegramID int64) error {
	if telegramID == 0 {
		return fmt.Errorf("store: an owner needs a telegram id")
	}
	_, err := s.pool.Exec(ctx, `
		insert into admins (telegram_id, is_owner, manage_codes, manage_settings, manage_admins, manage_users, broadcast, view_stats)
		select $1, true, true, true, true, true, true, true
		 where not exists (select 1 from admins where is_owner)
		on conflict (instance_id, telegram_id) do update
		   set is_owner = true, manage_codes = true, manage_settings = true,
		       manage_admins = true, manage_users = true, broadcast = true, view_stats = true
		 where not exists (select 1 from admins a where a.is_owner and a.telegram_id <> excluded.telegram_id)`,
		telegramID)
	return wrap("ensure owner", err)
}

// Admin reads one admin, or ErrNotFound for anyone who is not one.
func (s *Store) Admin(ctx context.Context, telegramID int64) (admin.Admin, error) {
	var a admin.Admin
	err := s.pool.QueryRow(ctx, `
		select telegram_id, is_owner, manage_codes, manage_settings, manage_admins, manage_users, broadcast, view_stats
		  from admins where telegram_id = $1`, telegramID).
		Scan(&a.TelegramID, &a.IsOwner, &a.Perms.ManageCodes, &a.Perms.ManageSettings,
			&a.Perms.ManageAdmins, &a.Perms.ManageUsers, &a.Perms.Broadcast, &a.Perms.ViewStats)
	if err != nil {
		return admin.Admin{}, wrap("read admin", err)
	}
	return a, nil
}

// SaveAdmin adds or updates a non-owner admin. The owner's row is not
// writable this way: ownership is set once, by EnsureOwner.
func (s *Store) SaveAdmin(ctx context.Context, a admin.Admin, addedBy int64) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "admin.save", itoa(a.TelegramID), fmt.Sprintf("%+v", a.Perms))
		}
	}()
	if a.IsOwner {
		return fmt.Errorf("store: ownership is not assigned through SaveAdmin")
	}
	_, err := s.pool.Exec(ctx, `
		insert into admins (telegram_id, manage_codes, manage_settings, manage_admins, manage_users, broadcast, view_stats, added_by)
		values ($1, $2, $3, $4, $5, $6, $7, $8)
		on conflict (instance_id, telegram_id) do update
		   set manage_codes = excluded.manage_codes,
		       manage_settings = excluded.manage_settings,
		       manage_admins = excluded.manage_admins,
		       manage_users = excluded.manage_users,
		       broadcast = excluded.broadcast,
		       view_stats = excluded.view_stats
		 where not admins.is_owner`,
		a.TelegramID, a.Perms.ManageCodes, a.Perms.ManageSettings, a.Perms.ManageAdmins, a.Perms.ManageUsers,
		a.Perms.Broadcast, a.Perms.ViewStats, addedBy)
	return wrap("save admin", err)
}

// RemoveAdmin removes a non-owner admin. Removing the owner is refused by the
// WHERE, not by an error: an instance with no owner is an instance nobody can
// administer.
func (s *Store) RemoveAdmin(ctx context.Context, telegramID int64) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "admin.remove", itoa(telegramID), "")
		}
	}()
	tag, err := s.pool.Exec(ctx, `delete from admins where telegram_id = $1 and not is_owner`, telegramID)
	if err != nil {
		return wrap("remove admin", err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("remove admin", pgx.ErrNoRows)
	}
	return nil
}

// Admins lists everyone with any permission.
func (s *Store) Admins(ctx context.Context) ([]admin.Admin, error) {
	rows, err := s.pool.Query(ctx, `
		select telegram_id, is_owner, manage_codes, manage_settings, manage_admins, manage_users, broadcast, view_stats
		  from admins order by is_owner desc, created_at`)
	if err != nil {
		return nil, wrap("list admins", err)
	}
	defer rows.Close()
	var out []admin.Admin
	for rows.Next() {
		var a admin.Admin
		if err := rows.Scan(&a.TelegramID, &a.IsOwner, &a.Perms.ManageCodes, &a.Perms.ManageSettings,
			&a.Perms.ManageAdmins, &a.Perms.ManageUsers, &a.Perms.Broadcast, &a.Perms.ViewStats); err != nil {
			return nil, wrap("list admins", err)
		}
		out = append(out, a)
	}
	return out, wrap("list admins", rows.Err())
}

// ── settings ───────────────────────────────────────────────────────────────

// Setting reads one runtime setting, or "" when unset.
func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.pool.QueryRow(ctx, `select value from settings where key = $1`, key).Scan(&v)
	if err == pgx.ErrNoRows {
		return "", nil
	}
	return v, wrap("read setting", err)
}

// SetSetting writes one.
func (s *Store) SetSetting(ctx context.Context, key, value string) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "settings.set", key, "")
		}
	}()
	return s.inTx(ctx, "write setting", func(tx pgx.Tx) error { return writeSetting(ctx, tx, key, value) })
}
