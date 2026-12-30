package web_test

import (
	"context"
	"strconv"
	"testing"

	"github.com/mrjvadi/products/guardian/internal/admin"
)

// Every admin route, for every role and for no session at all. Only the owner
// and a holder of manage_admins get in.
func TestAdminRoutesNeedTheAdminsPermission(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	add := func(id int64, p admin.Perms) {
		t.Helper()
		if _, err := r.st.ChangeAdmin(ctx, ownerU, id, &p); err != nil {
			t.Fatal(err)
		}
	}
	// one admin per permission other than managing admins, and one with all of them
	roles := []admin.Perms{{ManageTargets: true}, {ManageLocks: true}, {ManageTexts: true}, {ManageUsers: true}, {ViewStats: true},
		{ManageTargets: true, ManageLocks: true, ManageTexts: true, ManageUsers: true, ViewStats: true}}
	refused := []int64{0, 77} // no session; a real person who is no admin
	for i, p := range roles {
		add(int64(20+i), p)
		refused = append(refused, int64(20+i))
	}
	add(30, admin.Perms{ManageAdmins: true})
	routes := [][2]string{{"GET", "/api/admins"}, {"PUT", "/api/admins/20"}, {"DELETE", "/api/admins/20"}}
	body := map[string]any{"perms": map[string]bool{}}
	for _, who := range refused {
		for _, rt := range routes {
			if code, _ := r.status(who, rt[0], rt[1], body); code != 403 {
				t.Errorf("%d %s %s: %d", who, rt[0], rt[1], code)
			}
		}
	}
	for _, who := range []int64{ownerU, 30} {
		if code, e := r.status(who, "GET", "/api/admins", nil); code != 200 {
			t.Error(who, code, e)
		}
	}
	// the owner keeps access whatever anybody does
	own := "/api/admins/" + strconv.FormatInt(ownerU, 10)
	for _, who := range []int64{ownerU, 30} {
		for _, m := range []string{"PUT", "DELETE"} {
			if code, e := r.status(who, m, own, body); code != 400 || e != "owner_fixed" {
				t.Error("owner changed", who, m, code, e)
			}
		}
	}
	// a manager cannot strip what they do not hold, by changing or removing
	for _, m := range []string{"PUT", "DELETE"} {
		if code, e := r.status(30, m, "/api/admins/25", body); code != 403 || e != "cannot_grant" {
			t.Error(m, code, e)
		}
	}
	// the last manager giving managing up does not lock the panel
	r.ok(30, "PUT", "/api/admins/30", body)
	r.ok(ownerU, "GET", "/api/admins", nil)
}
