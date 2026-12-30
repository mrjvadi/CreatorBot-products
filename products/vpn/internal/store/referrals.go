package store

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/referral"
)

// EnsureInvitedUser is EnsureUser for a /start that carries an invitation: the
// inviter is stored only if this call creates the row, the inviter is a
// customer of this bot and is not the new user.
func (s *Store) EnsureInvitedUser(ctx context.Context, id int64, username string, inviter int64) (User, bool, error) {
	username = strings.TrimPrefix(strings.TrimSpace(username), "@")
	if len(username) > 64 {
		username = username[:64]
	}
	var u User
	var created bool
	err := s.pool.QueryRow(ctx, `
		insert into users (telegram_id, tg_username, invited_by)
		values ($1, $2, `+referral.InviterSQL(1, 3)+`)
		on conflict (instance_id, telegram_id) do update set tg_username = case when $2 = '' then users.tg_username else $2 end
		returning telegram_id, tg_username, joined_at, blocked, phone, (xmax = 0)`, id, username, inviter).
		Scan(&u.TelegramID, &u.Username, &u.JoinedAt, &u.Blocked, &u.Phone, &created)
	return u, created, wrap("ensure invited user", err)
}

// rewardReferral pays the inviter for an order that has just been closed as
// fulfilled, inside the same transaction. Only what was really paid for a buy
// or renew counts.
func (s *Store) rewardReferral(ctx context.Context, tx pgx.Tx, orderID int64) error {
	buy := referral.Purchase{Order: orderID}
	err := tx.QueryRow(ctx, `select o.user_id, p.amount_minor, p.currency
		from orders o
		join payments p on p.instance_id = o.instance_id and p.order_id = o.id and p.status = 'approved'
		where o.id = $1 and o.status = 'fulfilled' and o.kind in ('buy', 'renew')
		order by p.id desc limit 1`, orderID).Scan(&buy.Buyer, &buy.Paid, &buy.Currency)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.Reward(ctx, tx, buy)
}
