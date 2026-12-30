package web_test

import (
	"net/http"
	"testing"

	"github.com/mrjvadi/products/promo/internal/admin"
)

func TestOnlyAnAdminWithAValidIdentityGetsIn(t *testing.T) {
	r := setup(t)
	r.refused(0, "GET", "/api/me", nil, 403, "")
	r.refused(77, "GET", "/api/me", nil, 403, "") // signed, but no admin
	me := r.ok(owner, "GET", "/api/me", nil)
	if me["owner"] != true || me["timezone"] != "Asia/Tehran" || me["bot_username"] != "promo_bot" {
		t.Fatal(me)
	}
	if code, _ := r.do(uNone, "GET", "/api/me", nil); code != 200 {
		t.Fatal("any admin may read their own rights", code)
	}
}

// Every endpoint: the admin holding exactly its permission passes the gate,
// each of the others is refused with 403 before anything is read.
func TestEveryEndpointNeedsItsPermissionAndNoOther(t *testing.T) {
	r := setup(t)
	id, ver := r.newAd(nil)
	one := path("/api/ads/%d", id)
	body := adBody(nil)
	body["version"] = ver
	cases := []struct {
		method, path string
		body         any
		perm         admin.Permission
	}{
		{"GET", "/api/dashboard", nil, admin.Stats},
		{"GET", "/api/stats", nil, admin.Stats},
		{"GET", "/api/status", nil, admin.Stats},
		{"GET", "/api/ads", nil, admin.Ads},
		{"POST", "/api/ads", adBody(nil), admin.Ads},
		{"GET", one, nil, admin.Ads},
		{"PUT", one, body, admin.Ads},
		{"POST", one + "/pause", map[string]any{"version": 99}, admin.Ads},
		{"POST", one + "/resume", map[string]any{"version": 99}, admin.Ads},
		{"POST", one + "/end", map[string]any{"version": 99}, admin.Ads},
		{"DELETE", path("/api/ads/%d", id+1000), nil, admin.Ads},
		{"GET", "/api/channels", nil, admin.Ads},
		{"GET", "/api/bots", nil, admin.Bots},
		{"PUT", "/api/bots/aaaaaaaaaaaaaaaaaaaaaaaaaa/tags", map[string]any{"tags": []int{}}, admin.Bots},
		{"GET", "/api/tags", nil, admin.Bots},
		{"POST", "/api/tags", map[string]any{"name": "t"}, admin.Bots},
		{"PATCH", "/api/tags/9", map[string]any{"name": "t"}, admin.Bots},
		{"DELETE", "/api/tags/9", nil, admin.Bots},
		{"GET", "/api/links", nil, admin.Bots},
		{"GET", "/api/links/self", nil, admin.Bots},
		{"POST", "/api/links", map[string]any{}, admin.Bots},
		{"GET", "/api/admins", nil, admin.Admins},
		{"POST", "/api/admins", map[string]any{"telegram_id": 500, "perms": map[string]bool{}}, admin.Admins},
		{"PATCH", "/api/admins/500", map[string]any{"perms": map[string]bool{}}, admin.Admins},
		{"DELETE", "/api/admins/501", nil, admin.Admins},
		{"GET", "/api/settings", nil, admin.Settings},
		{"PUT", "/api/settings", map[string]any{"values": map[string]string{"buttons.max_per_bot": "4"}}, admin.Settings},
	}
	holder := map[admin.Permission]int64{admin.Ads: uAds, admin.Bots: uBots, admin.Stats: uStats, admin.Admins: uAdmins, admin.Settings: uSettings}
	for _, c := range cases {
		for perm, user := range holder {
			code, _ := r.do(user, c.method, c.path, c.body)
			if perm == c.perm && code == http.StatusForbidden {
				t.Errorf("%s %s: the %s holder was refused", c.method, c.path, perm)
			}
			if perm != c.perm && code != http.StatusForbidden {
				t.Errorf("%s %s: the %s holder got %d", c.method, c.path, perm, code)
			}
		}
		if code, _ := r.do(uNone, c.method, c.path, c.body); code != http.StatusForbidden {
			t.Errorf("%s %s: an admin with no rights got %d", c.method, c.path, code)
		}
		if code, _ := r.do(0, c.method, c.path, c.body); code != http.StatusForbidden {
			t.Errorf("%s %s: no identity got %d", c.method, c.path, code)
		}
	}
}

func TestTheOwnerMayDoEverything(t *testing.T) {
	r := setup(t)
	for _, p := range []string{"/api/dashboard", "/api/stats", "/api/ads", "/api/bots", "/api/tags", "/api/admins", "/api/settings", "/api/channels", "/api/links"} {
		if code, out := r.do(owner, "GET", p, nil); code != 200 {
			t.Errorf("%s: %d %v", p, code, out)
		}
	}
}
