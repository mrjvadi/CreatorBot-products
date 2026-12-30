package store

import (
	"context"

	"github.com/mrjvadi/products/kit/adminstore"
	"github.com/mrjvadi/products/vpn/internal/admin"
)

// adminSpec maps the VPN bot's permissions to the admins table's columns.
func adminSpec() adminstore.Spec[admin.Perms] {
	return adminstore.Spec[admin.Perms]{
		Cols: []string{"can_panels", "can_catalog", "can_users", "can_payments", "can_stats", "can_settings", "can_admins", "read_only"},
		Ptrs: func(p *admin.Perms) []any {
			return []any{&p.Panels, &p.Catalog, &p.Users, &p.Payments, &p.Stats, &p.Settings, &p.Admins, &p.ReadOnly}
		},
		Vals: func(p admin.Perms) []any {
			return []any{p.Panels, p.Catalog, p.Users, p.Payments, p.Stats, p.Settings, p.Admins, p.ReadOnly}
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
// nil, under the admin rule, in one transaction on locked rows.
func (s *Store) ChangeAdmin(ctx context.Context, actorID, targetID int64, perms *admin.Perms) (admin.Admin, error) {
	return s.admins.Change(ctx, actorID, targetID, perms)
}

// IsAdmin reports whether id is an admin of this bot.
func (s *Store) IsAdmin(ctx context.Context, id int64) (bool, error) {
	return s.admins.IsAdmin(ctx, id)
}
