package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/pgstore"
)

// Declaration is the screens and buttons the bot last said it has; "" before it
// has said.
func (s *Store) Declaration(ctx context.Context) (string, error) {
	var d string
	err := s.pool.QueryRow(ctx, `select declaration from bot_declaration`).Scan(&d)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return d, pgstore.Wrap("read the declaration", err)
}

// Declare keeps the bot's declaration.
func (s *Store) Declare(ctx context.Context, declaration string) error {
	_, err := s.pool.Exec(ctx, `insert into bot_declaration (declaration) values ($1)
		on conflict (instance_id) do update set declaration = excluded.declaration, updated_at = now()`, declaration)
	return pgstore.Wrap("keep the declaration", err)
}
