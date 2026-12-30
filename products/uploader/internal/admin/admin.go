// Package admin is who may change what on one instance.
//
// The renter (PRODUCT_OWNER) is the owner and holds every permission. Other
// admins hold named permissions granted by someone with manage_admins.
//
// Permissions are named flags rather than a level number. "Level 2" means
// nothing to the person reading a log, and inserting a permission between two
// levels is impossible.
package admin

// Perms is what an admin may do.
type Perms struct {
	ManageCodes    bool // create, edit, delete codes and folders
	ManageSettings bool // welcome text, default gates, etc.
	ManageAdmins   bool // add and remove other admins
	ManageUsers    bool // ban, unban and message individual users
	Broadcast      bool // send to every user who has ever used the bot
	ViewStats      bool
}

// All is every permission, for the owner.
func All() Perms {
	return Perms{ManageCodes: true, ManageSettings: true, ManageAdmins: true, ManageUsers: true, Broadcast: true, ViewStats: true}
}

// Admin is one person with permissions on one instance.
type Admin struct {
	TelegramID int64
	IsOwner    bool
	Perms      Perms
}

// Can reports whether the admin holds a permission. The owner holds all of
// them regardless of what the flags say, so a misconfigured owner row cannot
// lock the renter out of their own bot.
func (a Admin) Can(p Permission) bool {
	if a.IsOwner {
		return true
	}
	switch p {
	case ManageCodes:
		return a.Perms.ManageCodes
	case ManageSettings:
		return a.Perms.ManageSettings
	case ManageAdmins:
		return a.Perms.ManageAdmins
	case ManageUsers:
		return a.Perms.ManageUsers
	case Broadcast:
		return a.Perms.Broadcast
	case ViewStats:
		return a.Perms.ViewStats
	}
	return false
}

// Permission names one thing an admin may be allowed to do.
type Permission string

const (
	ManageCodes    Permission = "manage_codes"
	ManageSettings Permission = "manage_settings"
	ManageAdmins   Permission = "manage_admins"
	ManageUsers    Permission = "manage_users"
	Broadcast      Permission = "broadcast"
	ViewStats      Permission = "view_stats"
)

// MayGrant reports whether granter can give grantee these permissions.
//
// Two rules. Only someone with ManageAdmins can grant anything. And nobody can
// grant a permission they do not themselves hold — otherwise a limited admin
// with ManageAdmins could create an unlimited one and log in as them.
func MayGrant(granter Admin, perms Perms) bool {
	if !granter.Can(ManageAdmins) {
		return false
	}
	if granter.IsOwner {
		return true
	}
	return (!perms.ManageCodes || granter.Perms.ManageCodes) &&
		(!perms.ManageSettings || granter.Perms.ManageSettings) &&
		(!perms.ManageAdmins || granter.Perms.ManageAdmins) &&
		(!perms.ManageUsers || granter.Perms.ManageUsers) &&
		(!perms.Broadcast || granter.Perms.Broadcast) &&
		(!perms.ViewStats || granter.Perms.ViewStats)
}
