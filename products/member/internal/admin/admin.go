// Package admin is who may change what on one member-bot instance. The
// permission set is this product's; the rule for admins changing each other
// is kit/admins'. It is pure: no database, no Telegram. The renter
// (PRODUCT_OWNER) holds every permission; other admins hold named flags.
package admin

import "github.com/mrjvadi/products/kit/admins"

// Permission names one thing an admin may do.
type Permission = admins.Permission

// The five permissions, in the order the panel shows them.
const (
	Channels Permission = "channels" // change a channel's rules, re-check it
	Bots     Permission = "bots"     // see and manage connected bots
	Stats    Permission = "stats"    // dashboard and counters
	Admins   Permission = "admins"   // add, change, remove other admins
	Settings Permission = "settings" // bot settings and bot pairing
)

// All lists every permission.
func All() []Permission { return []Permission{Channels, Bots, Stats, Admins, Settings} }

// Perms is the flag set.
type Perms struct {
	Channels, Bots, Stats, Admins, Settings bool
}

// Full is every permission.
func Full() Perms { return Perms{true, true, true, true, true} }

// Has reports whether p is set.
func (p Perms) Has(perm Permission) bool {
	switch perm {
	case Channels:
		return p.Channels
	case Bots:
		return p.Bots
	case Stats:
		return p.Stats
	case Admins:
		return p.Admins
	case Settings:
		return p.Settings
	}
	return false
}

// Flags names the set as the panel's JSON does.
func Flags(p *Perms) []admins.Flag {
	return []admins.Flag{{Key: "channels", On: &p.Channels}, {Key: "bots", On: &p.Bots}, {Key: "stats", On: &p.Stats},
		{Key: "admins", On: &p.Admins}, {Key: "settings", On: &p.Settings}}
}

// Admin is one person with permissions.
type Admin = admins.Admin[Perms]

// Refusals of Authorize.
var (
	ErrNotAllowed = admins.ErrNotAllowed
	ErrOwnerFixed = admins.ErrOwnerFixed
	ErrSelf       = admins.ErrSelf
)

// Rules is the shared rule over this product's permissions.
func Rules() admins.Rules[Perms] { return admins.Rules[Perms]{Catalog: All(), Manage: Admins} }

// Authorize decides whether actor may set target to perms (nil: remove them);
// see admins.Rules.Authorize.
func Authorize(actor, target Admin, exists bool, perms *Perms) error {
	return Rules().Authorize(actor, target, exists, perms)
}
