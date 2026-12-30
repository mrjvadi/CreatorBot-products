package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Role is what a bot is for. The zero value is not used: a bot without a row
// is a member bot only.
type Role struct{ Member, Poster bool }

// ActionRoles is the audit action of a role change, ActionPoster of the switch.
const (
	ActionRoles  = "roles"
	ActionPoster = "poster_switch"
)

// Roles are the roles set by the operator, by bot id.
func (s *Store) Roles(ctx context.Context) (map[int64]Role, error) {
	rows, err := s.pool.Query(ctx, `select bot_id, member, poster from pool_roles`)
	if err != nil {
		return nil, fmt.Errorf("store: roles: %w", err)
	}
	defer rows.Close()
	out := map[int64]Role{}
	for rows.Next() {
		var id int64
		var r Role
		if err := rows.Scan(&id, &r.Member, &r.Poster); err != nil {
			return nil, fmt.Errorf("store: roles: %w", err)
		}
		out[id] = r
	}
	return out, rows.Err()
}

// SetRole stores a bot's roles and records who did.
func (s *Store) SetRole(ctx context.Context, actor, id int64, r Role, username string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into pool_roles (bot_id, member, poster, set_by) values ($1::bigint, $2, $3, $4)
			on conflict (bot_id) do update set member = $2, poster = $3, set_by = $4, set_at = now()`, id, r.Member, r.Poster, actor)
		if err != nil {
			return err
		}
		return line(ctx, tx, actor, ActionRoles, id, username)
	})
	if err != nil {
		return fmt.Errorf("store: set role: %w", err)
	}
	return nil
}

// PosterOn is the platform switch; on until someone turns it off.
func (s *Store) PosterOn(ctx context.Context) (bool, error) {
	var on bool
	err := s.pool.QueryRow(ctx, `select enabled from poster_settings`).Scan(&on)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return true, nil
	case err != nil:
		return false, fmt.Errorf("store: poster switch: %w", err)
	}
	return on, nil
}

// SetPosterOn stores the switch.
func (s *Store) SetPosterOn(ctx context.Context, actor int64, on bool, at time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `insert into poster_settings (one, enabled) values (true, $1)
			on conflict (one) do update set enabled = $1`, on); err != nil {
			return err
		}
		return line(ctx, tx, actor, ActionPoster, 1, fmt.Sprintf("on=%t at %s", on, at.UTC().Format(time.RFC3339)))
	})
	if err != nil {
		return fmt.Errorf("store: set poster switch: %w", err)
	}
	return nil
}
