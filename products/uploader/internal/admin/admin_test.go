package admin

import "testing"

func TestTheOwnerCanDoEverythingRegardlessOfFlags(t *testing.T) {
	// A misconfigured owner row must not lock the renter out of their bot.
	owner := Admin{TelegramID: 1, IsOwner: true, Perms: Perms{}}
	for _, p := range []Permission{ManageCodes, ManageSettings, ManageAdmins, Broadcast, ViewStats} {
		if !owner.Can(p) {
			t.Errorf("the owner must hold %s", p)
		}
	}
}

func TestAnAdminHoldsOnlyWhatWasGranted(t *testing.T) {
	a := Admin{TelegramID: 2, Perms: Perms{ManageCodes: true}}
	if !a.Can(ManageCodes) {
		t.Error("granted")
	}
	if a.Can(ManageAdmins) || a.Can(Broadcast) {
		t.Error("not granted")
	}
	if a.Can(Permission("delete_everything")) {
		t.Error("an unknown permission is never held")
	}
}

func TestNobodyGrantsWhatTheyDoNotHold(t *testing.T) {
	// Otherwise a limited admin with manage_admins creates an unlimited one
	// and logs in as them.
	limited := Admin{TelegramID: 2, Perms: Perms{ManageAdmins: true, ManageCodes: true}}
	if MayGrant(limited, Perms{ManageCodes: true}) != true {
		t.Error("may grant what they hold")
	}
	if MayGrant(limited, Perms{Broadcast: true}) {
		t.Error("must not grant broadcast without holding it")
	}
	if MayGrant(limited, Perms{ManageCodes: true, ManageSettings: true}) {
		t.Error("one held and one not: refused as a whole")
	}
	noAdmins := Admin{TelegramID: 3, Perms: All()}
	noAdmins.Perms.ManageAdmins = false
	if MayGrant(noAdmins, Perms{ViewStats: true}) {
		t.Error("without manage_admins nothing can be granted, however much else is held")
	}
	if !MayGrant(Admin{IsOwner: true}, All()) {
		t.Error("the owner grants anything")
	}
}
