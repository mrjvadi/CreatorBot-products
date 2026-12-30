package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Template is a saved set of banner or campaign settings.
type Template struct {
	ID        int32
	Kind      string // banner or campaign
	Name      string
	Data      json.RawMessage
	CreatedBy int64
	CreatedAt time.Time
}

// Templates lists them by kind then name.
func (s *Store) Templates(ctx context.Context) ([]Template, error) {
	rows, err := s.pool.Query(ctx, `select id, kind, name, data, created_by, created_at from templates order by kind, lower(name), id`)
	if err != nil {
		return nil, wrap("templates", err)
	}
	defer rows.Close()
	out := []Template{}
	for rows.Next() {
		var t Template
		if err := rows.Scan(&t.ID, &t.Kind, &t.Name, &t.Data, &t.CreatedBy, &t.CreatedAt); err != nil {
			return nil, wrap("templates", err)
		}
		out = append(out, t)
	}
	return out, wrap("templates", rows.Err())
}

// Template returns one or ErrNotFound.
func (s *Store) Template(ctx context.Context, id int32) (Template, error) {
	var t Template
	err := s.pool.QueryRow(ctx, `select id, kind, name, data, created_by, created_at from templates where id = $1`, id).
		Scan(&t.ID, &t.Kind, &t.Name, &t.Data, &t.CreatedBy, &t.CreatedAt)
	return t, wrap("template", err)
}

// CreateTemplate saves one; the same name of the same kind is ErrConflict.
func (s *Store) CreateTemplate(ctx context.Context, kind, name string, data json.RawMessage, by int64) (Template, error) {
	if kind != "banner" && kind != "campaign" {
		return Template{}, fmt.Errorf("create template: %w: kind", ErrInvalid)
	}
	var id int32
	err := s.pool.QueryRow(ctx, `insert into templates (kind, name, data, created_by) values ($1,$2,$3,$4) returning id`,
		kind, name, string(data), by).Scan(&id)
	if err != nil {
		return Template{}, wrap("create template", err)
	}
	return s.Template(ctx, id)
}

// DeleteTemplate removes one.
func (s *Store) DeleteTemplate(ctx context.Context, id int32) error {
	tag, err := s.pool.Exec(ctx, `delete from templates where id = $1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrNotFound
	}
	return wrap("delete template", err)
}
