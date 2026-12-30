package admin_test

import (
	"errors"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/admin"
)

func TestEveryPermissionOfTheCatalogIsKnownToPerms(t *testing.T) {
	full := admin.Full()
	for _, p := range admin.All() {
		if !full.Has(p) {
			t.Errorf("Full lacks %s", p)
		}
		if (admin.Perms{}).Has(p) {
			t.Errorf("the zero set holds %s", p)
		}
	}
	if full.Has("nonsense") {
		t.Error("an unknown permission was granted")
	}
}

func TestAManagerCannotGiveWhatTheyLack(t *testing.T) {
	mgr := admin.Admin{TelegramID: 2, Perms: admin.Perms{Admins: true, Stats: true}}
	target := admin.Admin{TelegramID: 3}
	if err := admin.Rules().Authorize(mgr, target, false, &admin.Perms{Panels: true}); !errors.Is(err, admin.ErrNotAllowed) {
		t.Fatalf("got %v", err)
	}
	if err := admin.Rules().Authorize(mgr, target, false, &admin.Perms{Stats: true}); err != nil {
		t.Fatal(err)
	}
}
