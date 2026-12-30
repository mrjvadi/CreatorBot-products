// Package admin is who may change what on one guardian instance. The renter
// (PRODUCT_OWNER) holds every permission; other admins hold named flags. The
// rule for admins changing each other is kit/admins'.
package admin

import "github.com/mrjvadi/products/kit/admins"

// Permission names one thing an admin may do.
type Permission = admins.Permission

const (
	ManageTargets Permission = "manage_targets" // uploaders, pairing keys, link builder
	ManageLocks   Permission = "manage_locks"   // forced-join channels
	ManageTexts   Permission = "manage_texts"   // texts and settings
	ManageUsers   Permission = "manage_users"   // ban / unban
	ManageAdmins  Permission = "manage_admins"
	ViewStats     Permission = "view_stats"
)

// All lists every permission, in the order the panel shows them.
func All() []Permission {
	return []Permission{ManageTargets, ManageLocks, ManageTexts, ManageUsers, ManageAdmins, ViewStats}
}

// Perms is the flag set.
type Perms struct {
	ManageTargets, ManageLocks, ManageTexts, ManageUsers, ManageAdmins, ViewStats bool
}

// Full is every permission.
func Full() Perms { return Perms{true, true, true, true, true, true} }

// Has reports whether p is set.
func (p Perms) Has(perm Permission) bool {
	switch perm {
	case ManageTargets:
		return p.ManageTargets
	case ManageLocks:
		return p.ManageLocks
	case ManageTexts:
		return p.ManageTexts
	case ManageUsers:
		return p.ManageUsers
	case ManageAdmins:
		return p.ManageAdmins
	case ViewStats:
		return p.ViewStats
	}
	return false
}

// Flags names the set as the panel's JSON does.
func Flags(p *Perms) []admins.Flag {
	return []admins.Flag{{Key: "targets", On: &p.ManageTargets}, {Key: "locks", On: &p.ManageLocks},
		{Key: "texts", On: &p.ManageTexts}, {Key: "users", On: &p.ManageUsers},
		{Key: "admins", On: &p.ManageAdmins}, {Key: "stats", On: &p.ViewStats}}
}

// Admin is one person with permissions.
type Admin = admins.Admin[Perms]

// Rules is the shared rule over this product's permissions.
func Rules() admins.Rules[Perms] { return admins.Rules[Perms]{Catalog: All(), Manage: ManageAdmins} }
