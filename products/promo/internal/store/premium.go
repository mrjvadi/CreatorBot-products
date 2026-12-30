package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Premium is what the last premium check found out about this bot.
type Premium struct {
	// Checked is false when no check ever ran.
	Checked   bool
	Capable   bool
	Chat      int64
	CheckedAt time.Time
}

// PremiumState returns the result of the last check.
func (s *Store) PremiumState(ctx context.Context) (Premium, error) {
	var p Premium
	err := s.pool.QueryRow(ctx, `select capable, chat_id, checked_at from bot_premium`).Scan(&p.Capable, &p.Chat, &p.CheckedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Premium{}, nil
	}
	p.Checked = err == nil
	return p, wrap("premium state", err)
}

// PremiumCapable reports whether the last check found the bot able to post
// custom emoji in channels; false when it never ran.
func (s *Store) PremiumCapable(ctx context.Context) (bool, error) {
	p, err := s.PremiumState(ctx)
	return p.Checked && p.Capable, err
}

// SavePremium records the outcome of a check made in chat at at.
func (s *Store) SavePremium(ctx context.Context, capable bool, chat int64, at time.Time) error {
	_, err := s.pool.Exec(ctx, `insert into bot_premium (capable, chat_id, checked_at) values ($1, $2, $3)
		on conflict (instance_id) do update set capable = $1, chat_id = $2, checked_at = $3`, capable, chat, at)
	return wrap("save premium", err)
}
