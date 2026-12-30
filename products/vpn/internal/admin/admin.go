// Package admin is who may change what on one VPN-bot instance. The
// permission set is this product's; the rule for admins changing each other
// is kit/admins'. It is pure: no database, no Telegram. The renter
// (PRODUCT_OWNER) holds every permission; other admins hold named flags.
package admin

import "github.com/mrjvadi/products/kit/admins"

// Permission names one thing an admin may do.
type Permission = admins.Permission

// The permissions, in the order the panel shows them.
const (
	Panels   Permission = "panels"   // panels, their credentials, manual stock
	Catalog  Permission = "catalog"  // locations, categories, products
	Users    Permission = "users"    // customers and their services
	Payments Permission = "payments" // orders and the payments queue
	Stats    Permission = "stats"    // dashboard and the audit log
	Settings Permission = "settings" // bot settings
	Admins   Permission = "admins"   // add, change, remove other admins
)

// All lists every permission.
func All() []Permission {
	return []Permission{Panels, Catalog, Users, Payments, Stats, Settings, Admins}
}

// Perms is the flag set.
type Perms struct {
	Panels, Catalog, Users, Payments, Stats, Settings, Admins bool
	// ReadOnly restricts: the admin sees what the flags above allow and changes
	// nothing. It is not a permission, so it is outside the catalog.
	ReadOnly bool
}

// Full is every permission.
func Full() Perms {
	return Perms{Panels: true, Catalog: true, Users: true, Payments: true, Stats: true, Settings: true, Admins: true}
}

// Has reports whether p is set.
func (p Perms) Has(perm Permission) bool {
	switch perm {
	case Panels:
		return p.Panels
	case Catalog:
		return p.Catalog
	case Users:
		return p.Users
	case Payments:
		return p.Payments
	case Stats:
		return p.Stats
	case Settings:
		return p.Settings
	case Admins:
		return p.Admins
	}
	return false
}

// Admin is one person with permissions.
type Admin = admins.Admin[Perms]

// ReadOnly reports whether a may change nothing. The owner never is.
func ReadOnly(a Admin) bool { return !a.IsOwner && a.Perms.ReadOnly }

// MayWrite reports whether a may change what perm covers: every change asks
// this, every view asks Can.
func MayWrite(a Admin, perm Permission) bool { return a.Can(perm) && !ReadOnly(a) }

// Refusals of the admin-change rule.
var (
	ErrNotAllowed = admins.ErrNotAllowed
	ErrOwnerFixed = admins.ErrOwnerFixed
	ErrSelf       = admins.ErrSelf
)

// Rules is the shared rule over this product's permissions.
func Rules() admins.Rules[Perms] { return admins.Rules[Perms]{Catalog: All(), Manage: Admins} }
