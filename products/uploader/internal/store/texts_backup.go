package store

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/backup"
)

// The texts page's rows travel in a backup's settings as one entry each,
// "bottext.v.<key>", so the file format stays the same and an older release
// simply keeps them as settings it does not read.

const textRowPrefix = "bottext.v."

type textRow struct {
	Value  *string `json:"value,omitempty"`
	Hidden bool    `json:"hidden,omitempty"`
}

// backupTexts adds the texts page's rows to all.
func backupTexts(ctx context.Context, tx pgx.Tx, all map[string]string) error {
	rows, err := tx.Query(ctx, `select key, value, hidden from bot_texts order by key`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var r textRow
		if err := rows.Scan(&key, &r.Value, &r.Hidden); err != nil {
			return err
		}
		raw, err := json.Marshal(r)
		if err != nil {
			return err
		}
		all[textRowPrefix+key] = string(raw)
	}
	return rows.Err()
}

// restoreTexts writes the texts page's rows of a backup. It runs after the
// plain settings, which may have superseded what was here.
func (r *restorer) restoreTexts(ctx context.Context, keys []string) error {
	q := `insert into bot_texts (key, value, hidden) values ($1, $2, $3) on conflict (instance_id, key) do nothing`
	if r.o.Policy == PolicyOverwrite {
		q = `insert into bot_texts (key, value, hidden) values ($1, $2, $3)
		     on conflict (instance_id, key) do update set value = excluded.value, hidden = excluded.hidden`
	}
	written := 0
	for _, k := range keys {
		key, ok := strings.CutPrefix(k, textRowPrefix)
		var row textRow
		if !ok || !backup.SettingTravels(k, r.d.Settings[k]) || json.Unmarshal([]byte(r.d.Settings[k]), &row) != nil {
			continue
		}
		tag, err := r.tx.Exec(ctx, q, key, row.Value, row.Hidden)
		if err != nil {
			return wrap("restore texts", err)
		}
		written += int(tag.RowsAffected())
	}
	if written == 0 {
		return nil
	}
	r.res.SettingsSet += written
	_, err := r.tx.Exec(ctx, `
		insert into bot_text_state (version) values (1)
		on conflict (instance_id) do update set version = bot_text_state.version + 1`)
	return wrap("restore texts", err)
}
