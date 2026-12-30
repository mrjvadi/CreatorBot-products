package web

import (
	"testing"

	"github.com/mrjvadi/products/kit/payments/payhttp"
	"github.com/mrjvadi/products/uploader/internal/admin"
)

func TestPaymentPageRightsFollowTheUploadersRights(t *testing.T) {
	users := admin.Admin{Perms: admin.Perms{ManageUsers: true}}
	settings := admin.Admin{Perms: admin.Perms{ManageSettings: true}}
	codes := admin.Admin{Perms: admin.Perms{ManageCodes: true, ViewStats: true}}
	for name, c := range map[string]struct {
		who                  admin.Admin
		view, review, manage bool
	}{
		"users":    {users, true, true, false},
		"settings": {settings, true, false, true},
		"codes":    {codes, false, false, false},
	} {
		got := [3]bool{payAllows(c.who, payhttp.View), payAllows(c.who, payhttp.Review), payAllows(c.who, payhttp.Manage)}
		if want := [3]bool{c.view, c.review, c.manage}; got != want {
			t.Errorf("%s: %v want %v", name, got, want)
		}
	}
}
