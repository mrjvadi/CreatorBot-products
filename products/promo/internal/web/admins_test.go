package web_test

import (
	"testing"

	"github.com/mrjvadi/products/promo/internal/admin"
)

func TestSettingsAreValidatedAsAWholeAndResetWithAnEmptyValue(t *testing.T) {
	r := setup(t)
	out := r.ok(uSettings, "GET", "/api/settings", nil)
	if out["timezone"] != "Asia/Tehran" || len(out["items"].([]any)) != 4 {
		t.Fatal(out)
	}
	r.ok(uSettings, "PUT", "/api/settings", map[string]any{"values": map[string]string{"buttons.max_per_bot": "3"}})
	if v := r.ok(uSettings, "GET", "/api/settings", nil)["items"].([]any)[0].(map[string]any)["value"]; v != "3" {
		t.Fatal(v)
	}
	code, bad := r.do(uSettings, "PUT", "/api/settings", map[string]any{"values": map[string]string{"buttons.max_per_bot": "11"}})
	if code != 400 || bad["key"] != "buttons.max_per_bot" {
		t.Fatal(code, bad)
	}
	r.refused(uSettings, "PUT", "/api/settings", map[string]any{"values": map[string]string{"nope": "1"}}, 400, "invalid")
	r.ok(uSettings, "PUT", "/api/settings", map[string]any{"values": map[string]string{"buttons.max_per_bot": ""}})
	if v := r.ok(uSettings, "GET", "/api/settings", nil)["items"].([]any)[0].(map[string]any)["value"]; v != "" {
		t.Fatal(v)
	}
}

// The rule is the same as in the ممبر: nobody gives or takes more than they hold.
func TestAdminsCannotGiveOrTakeMoreThanTheyHold(t *testing.T) {
	r := setup(t)
	// uAdmins holds only "admins": it may add an admin with nothing, not with ads.
	r.ok(uAdmins, "POST", "/api/admins", map[string]any{"telegram_id": 500, "perms": map[string]bool{}})
	r.refused(uAdmins, "POST", "/api/admins", map[string]any{"telegram_id": 501, "perms": map[string]bool{"ads": true}}, 403, "cannot_change")
	r.refused(uAdmins, "POST", "/api/admins", map[string]any{"telegram_id": 500, "perms": map[string]bool{}}, 409, "exists")
	r.refused(uAdmins, "DELETE", "/api/admins/2", nil, 403, "cannot_change") // holds ads, which uAdmins does not
	r.refused(uAdmins, "DELETE", "/api/admins/5", nil, 400, "not_yourself")
	r.refused(owner, "DELETE", "/api/admins/1", nil, 400, "")
	r.refused(uAdmins, "PATCH", "/api/admins/1", map[string]any{"perms": map[string]bool{"ads": false}}, 400, "owner_fixed")
	r.ok(owner, "PATCH", "/api/admins/500", map[string]any{"perms": map[string]bool{"ads": true}})
	if a, err := r.w.Store.Admin(t.Context(), 500); err != nil || !a.Perms.Has(admin.Ads) {
		t.Fatal(a, err)
	}
	r.ok(owner, "DELETE", "/api/admins/500", nil)
	list := r.ok(owner, "GET", "/api/admins", nil)["items"].([]any)
	if len(list) != 7 || list[0].(map[string]any)["owner"] != true {
		t.Fatal(len(list))
	}
}

func TestLinkRoutesNeedTheBotsPermission(t *testing.T) {
	r := setup(t)
	r.ok(uBots, "GET", "/api/links/self", nil)
	r.refused(uAds, "GET", "/api/links/self", nil, 403, "")
	if items := r.ok(uBots, "GET", "/api/links", nil)["items"].([]any); len(items) != 1 { // the ممبر
		t.Fatal(items)
	}
}
