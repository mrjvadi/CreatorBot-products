package web_test

import (
	"strconv"
	"testing"

	"github.com/mrjvadi/products/member/internal/admin"
)

// Every admin route, for every role and for no session at all. Only the owner
// and a holder of "admins" get in.
func TestAdminRoutesNeedTheAdminsPermission(t *testing.T) {
	r := setup(t)
	// one admin per permission other than managing admins, and one with all of them
	roles := []admin.Perms{{Channels: true}, {Bots: true}, {Stats: true}, {Settings: true},
		{Channels: true, Bots: true, Stats: true, Settings: true}}
	refused := []int64{0, 77} // no session; a real person who is no admin
	for i, p := range roles {
		r.addAdmin(int64(20+i), p)
		refused = append(refused, int64(20+i))
	}
	r.addAdmin(30, admin.Perms{Admins: true})
	routes := [][2]string{{"GET", "/api/admins"}, {"POST", "/api/admins"}, {"PATCH", "/api/admins/20"}, {"DELETE", "/api/admins/20"}}
	body := map[string]any{"perms": map[string]bool{}}
	for _, who := range refused {
		for _, rt := range routes {
			r.refused(who, rt[0], rt[1], body, 403, "")
		}
	}
	r.ok(owner, "GET", "/api/admins", nil)
	r.ok(30, "GET", "/api/admins", nil)
	// the owner keeps access whatever anybody does
	own := "/api/admins/" + strconv.FormatInt(owner, 10)
	for _, who := range []int64{owner, 30} {
		r.refused(who, "PATCH", own, body, 400, "owner_fixed")
		r.refused(who, "DELETE", own, nil, 400, "owner_fixed")
	}
	// a manager cannot strip what they do not hold
	r.refused(30, "DELETE", "/api/admins/24", nil, 403, "cannot_change")
	r.refused(30, "PATCH", "/api/admins/24", map[string]any{"perms": map[string]bool{"bots": false}}, 403, "cannot_change")
	// the last manager giving managing up does not lock the panel
	r.ok(30, "PATCH", "/api/admins/30", map[string]any{"perms": map[string]bool{"admins": false}})
	r.refused(30, "GET", "/api/admins", nil, 403, "")
	r.ok(owner, "GET", "/api/admins", nil)
}
