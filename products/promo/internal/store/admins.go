package store

import (
	"context"

	"github.com/mrjvadi/products/kit/adminstore"
	"github.com/mrjvadi/products/promo/internal/admin"
)

// adminSpec maps the promo bot's permissions to the admins table's columns.
func adminSpec() adminstore.Spec[admin.Perms] {
	return adminstore.Spec[admin.Perms]{
		Cols: []string{"can_ads", "can_banners", "can_channels", "can_bots", "can_stats", "can_admins", "can_settings"},
		Ptrs: func(p *admin.Perms) []any {
			return []any{&p.Ads, &p.Banners, &p.Channels, &p.Bots, &p.Stats, &p.Admins, &p.Settings}
		},
		Vals: func(p admin.Perms) []any {
			return []any{p.Ads, p.Banners, p.Channels, p.Bots, p.Stats, p.Admins, p.Settings}
		},
		Full: admin.Full(), Rules: admin.Rules(),
	}
}

// EnsureOwner makes id the owner with every permission (idempotent).
func (s *Store) EnsureOwner(ctx context.Context, id int64) error {
	return s.admins.EnsureOwner(ctx, id)
}

// Admin returns one admin or ErrNotFound.
func (s *Store) Admin(ctx context.Context, id int64) (admin.Admin, error) {
	return s.admins.Admin(ctx, id)
}

// Admins lists them, owner first.
func (s *Store) Admins(ctx context.Context) ([]admin.Admin, error) { return s.admins.List(ctx) }

// ChangeAdmin lets actor set target to perms, or remove target when perms is
// nil, under admin.Authorize, in one transaction on locked rows (see
// admins.Change). ErrNotFound: the actor is no admin (nothing is allowed), or
// a removal names no admin. admin.ErrNotAllowed, ErrOwnerFixed and ErrSelf
// are the rule's refusals.
func (s *Store) ChangeAdmin(ctx context.Context, actorID, targetID int64, perms *admin.Perms) (admin.Admin, error) {
	return s.admins.Change(ctx, actorID, targetID, perms)
}

// IsAdmin reports whether id is an admin of this bot.
func (s *Store) IsAdmin(ctx context.Context, id int64) (bool, error) {
	return s.admins.IsAdmin(ctx, id)
}

// OwnerIDs lists the owners, who are told when an ad ends by itself.
func (s *Store) OwnerIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `select telegram_id from admins where is_owner order by telegram_id`)
	if err != nil {
		return nil, wrap("owners", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, wrap("owners", err)
		}
		out = append(out, id)
	}
	return out, wrap("owners", rows.Err())
}
