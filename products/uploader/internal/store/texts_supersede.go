package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/texts"
)

// A message or button label can be written in two places: a setting (the bot's
// own editor, the delivery page) and the texts page's tables, which win while
// they hold a row. So a write of the setting has to take the newer words over:
// it drops the page's row and the marker that hid the setting.

// writeSetting sets one setting in tx and supersedes the texts page when the
// value of a text really changed.
func writeSetting(ctx context.Context, tx pgx.Tx, key, value string) error {
	var old string
	err := tx.QueryRow(ctx, `select value from settings where key = $1`, key).Scan(&old)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into settings (key, value) values ($1, $2)
		on conflict (instance_id, key) do update set value = excluded.value, updated_at = now()`, key, value); err != nil {
		return err
	}
	if old == value {
		return nil
	}
	return supersedeText(ctx, tx, key)
}

// supersedeText drops what the texts page holds for a setting's text.
func supersedeText(ctx context.Context, tx pgx.Tx, setting string) error {
	key, ok := texts.BotKey(setting)
	if !ok {
		return nil
	}
	if _, err := tx.Exec(ctx, `delete from settings where key = $1`, texts.OwnPrefix+key); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `delete from bot_texts where key = $1`, key); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		insert into bot_text_state (version) values (1)
		on conflict (instance_id) do update set version = bot_text_state.version + 1`)
	return err
}

// inTx runs fn in one transaction.
func (s *Store) inTx(ctx context.Context, what string, fn func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap(what, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return wrap(what, err)
	}
	return wrap(what, tx.Commit(ctx))
}

// AuditTexts records a change made on the texts page.
func (s *Store) AuditTexts(ctx context.Context, actor int64, action, key string) {
	s.auditCtx(ctx, actor, action, key, "")
}
