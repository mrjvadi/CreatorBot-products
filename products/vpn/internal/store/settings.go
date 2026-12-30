package store

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Settings returns every stored setting.
func (s *Store) Settings(ctx context.Context) (map[string]string, error) {
	rows, err := s.pool.Query(ctx, `select key, value from settings`)
	if err != nil {
		return nil, wrap("settings", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, wrap("settings", err)
		}
		out[k] = v
	}
	return out, wrap("settings", rows.Err())
}

// SetSetting stores a value; an empty value deletes the key (back to default).
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	if value == "" {
		_, err := s.pool.Exec(ctx, `delete from settings where key = $1`, key)
		return wrap("set setting", err)
	}
	_, err := s.pool.Exec(ctx, `insert into settings (key, value) values ($1, $2)
		on conflict (instance_id, key) do update set value = $2, updated_at = now()`, key, value)
	return wrap("set setting", err)
}

// SetSettings writes several values together: all of them or none.
func (s *Store) SetSettings(ctx context.Context, values map[string]string) error {
	return s.inTx(ctx, "set settings", func(tx pgx.Tx) error {
		for key, value := range values {
			var err error
			if value == "" {
				_, err = tx.Exec(ctx, `delete from settings where key = $1`, key)
			} else {
				_, err = tx.Exec(ctx, `insert into settings (key, value) values ($1, $2)
					on conflict (instance_id, key) do update set value = $2, updated_at = now()`, key, value)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// AuditEntry is one line of the audit log.
type AuditEntry struct {
	ID     int64          `json:"id"`
	At     string         `json:"at"`
	Actor  int64          `json:"actor"`
	Action string         `json:"action"`
	Target string         `json:"target"`
	Detail map[string]any `json:"detail"`
}

// Audit appends one entry: who did what to what. The log only grows (the app
// role has no update or delete on it). detail must never hold a secret.
func (s *Store) Audit(ctx context.Context, actor int64, action, target string, detail map[string]any) error {
	return wrap("audit", auditTx(ctx, s.pool, actor, action, target, detail))
}

// auditTx writes the line on a pool or inside a transaction.
func auditTx(ctx context.Context, q interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, actor int64, action, target string, detail map[string]any) error {
	if detail == nil {
		detail = map[string]any{}
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `insert into audit_log (actor, action, target, detail) values ($1, $2, $3, $4)`,
		actor, action, target, raw)
	return err
}

const auditSelect = `select id, to_char(at at time zone 'utc', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), actor, action, target, detail from audit_log`

// AuditLog returns the newest entries first.
func (s *Store) AuditLog(ctx context.Context, limit int) ([]AuditEntry, error) {
	rows, err := s.pool.Query(ctx, auditSelect+` order by id desc limit $1`, limit)
	if err != nil {
		return nil, wrap("audit log", err)
	}
	defer rows.Close()
	return scanAudit(rows)
}

func scanAudit(rows pgx.Rows) ([]AuditEntry, error) {
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var raw []byte
		if err := rows.Scan(&e.ID, &e.At, &e.Actor, &e.Action, &e.Target, &raw); err != nil {
			return nil, wrap("audit log", err)
		}
		if err := json.Unmarshal(raw, &e.Detail); err != nil || e.Detail == nil {
			e.Detail = map[string]any{}
		}
		out = append(out, e)
	}
	return out, wrap("audit log", rows.Err())
}
