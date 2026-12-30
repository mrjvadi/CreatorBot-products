package admin_test

import (
	"errors"
	"testing"

	"github.com/mrjvadi/products/member/internal/admin"
)

// The rule itself is proved in kit/admins; these prove it is wired to this
// product's permissions.
func TestTheCatalogNamesEveryFlagOfThePermissionSet(t *testing.T) {
	full := admin.Full()
	for _, p := range admin.All() {
		if !full.Has(p) {
			t.Errorf("%s is in the catalog but not in Full()", p)
		}
		if (admin.Perms{}).Has(p) {
			t.Errorf("%s is held by the empty set", p)
		}
	}
	if len(admin.All()) != 5 || full.Has("nonsense") {
		t.Fatal("the catalog and the flags disagree")
	}
}

func TestAManagerCannotHandOutWhatTheyDoNotHold(t *testing.T) {
	actor := admin.Admin{TelegramID: 2, Perms: admin.Perms{Admins: true, Channels: true}}
	if err := admin.Authorize(actor, admin.Admin{TelegramID: 3}, false, &admin.Perms{Channels: true}); err != nil {
		t.Fatal(err)
	}
	if err := admin.Authorize(actor, admin.Admin{TelegramID: 3}, false, &admin.Perms{Settings: true}); !errors.Is(err, admin.ErrNotAllowed) {
		t.Fatal(err)
	}
}

func TestOnlyTheAdminsPermissionManagesAdmins(t *testing.T) {
	actor := admin.Admin{TelegramID: 2, Perms: admin.Perms{Channels: true}}
	if err := admin.Authorize(actor, admin.Admin{TelegramID: 3}, false, &admin.Perms{}); !errors.Is(err, admin.ErrNotAllowed) {
		t.Fatal(err)
	}
}
