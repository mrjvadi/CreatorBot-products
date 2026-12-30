package web_test

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLocationsRefuseEmojiAndFlagsAndUnknownPanels(t *testing.T) {
	r := setup(t)
	r.ok(owner, "POST", "/api/panels", marzban("de-1"))
	for _, bad := range []string{"آلمان 🇩🇪", "Germany ⚡", "", strings.Repeat("x", 65)} {
		out := r.refused(owner, "POST", "/api/locations", map[string]any{"label": bad, "visible": true, "panel_ids": []int{1}}, 400, "invalid")
		if out["field"] != "label" || !strings.Contains(out["error"].(string), "ایموجی") {
			t.Errorf("%q: %v", bad, out)
		}
	}
	r.refused(owner, "POST", "/api/locations", map[string]any{"label": "Germany", "panel_ids": []int{42}}, 400, "invalid")
	loc := r.ok(owner, "POST", "/api/locations", map[string]any{"label": "آلمان", "visible": true, "panel_ids": []int{1}})["location"].(map[string]any)
	if loc["label"] != "آلمان" || len(loc["panel_ids"].([]any)) != 1 {
		t.Fatal(loc)
	}
	r.refused(owner, "POST", "/api/locations", map[string]any{"label": "آلمان"}, 409, "conflict")
	// a panel in a location cannot be deleted from under it
	r.refused(owner, "DELETE", "/api/panels/1", nil, 409, "conflict")
	r.ok(owner, "DELETE", "/api/locations/1", nil)
	r.ok(owner, "DELETE", "/api/panels/1", nil)
}

func product(patch map[string]any) map[string]any {
	b := map[string]any{"title": "50 GB / 30 روزه", "volume_gb": 50, "days": 30, "price_minor": 1500000, "currency": "IRT",
		"user_limit": 0, "visible": true, "sort": 1, "location_ids": []int{}}
	for k, v := range patch {
		b[k] = v
	}
	return b
}

func TestProductsAreValidatedAndUnlimitedMeansNoVolume(t *testing.T) {
	r := setup(t)
	cases := []struct {
		field string
		patch map[string]any
	}{
		{"title", map[string]any{"title": " "}},
		{"volume_gb", map[string]any{"volume_gb": 0}},
		{"volume_gb", map[string]any{"volume_gb": 100001}},
		{"days", map[string]any{"days": 0}},
		{"days", map[string]any{"days": 4000}},
		{"price_minor", map[string]any{"price_minor": -5}},
		{"currency", map[string]any{"currency": "toman"}},
		{"user_limit", map[string]any{"user_limit": -1}},
	}
	for _, c := range cases {
		out := r.refused(owner, "POST", "/api/products", product(c.patch), 400, "invalid")
		if out["field"] != c.field {
			t.Errorf("%v: %v", c.patch, out)
		}
	}
	r.refused(owner, "POST", "/api/products", product(map[string]any{"location_ids": []int{9}}), 400, "invalid")
	r.refused(owner, "POST", "/api/products", product(map[string]any{"category_id": 9}), 400, "invalid")
	u := r.ok(owner, "POST", "/api/products", product(map[string]any{"volume_gb": nil}))["product"].(map[string]any)
	if u["volume_gb"] != nil || u["price_minor"].(float64) != 1500000 {
		t.Fatal(u)
	}
	got := r.ok(owner, "PUT", "/api/products/1", product(map[string]any{"volume_gb": 100, "visible": false}))["product"].(map[string]any)
	if got["volume_gb"].(float64) != 100 || got["visible"] != false {
		t.Fatal(got)
	}
}

func TestSettingsAreValidatedAsAWholeAndResetToTheDefault(t *testing.T) {
	r := setup(t)
	// V8: a pattern that cannot make a safe unique username is refused
	for _, bad := range []string{"fixedname", "VPN_{rand}", "a-{rand}"} {
		out := r.refused(owner, "PUT", "/api/settings", map[string]any{"values": map[string]string{"username_pattern": bad}}, 400, "invalid")
		if out["field"] != "username_pattern" {
			t.Errorf("%q: %v", bad, out)
		}
	}
	// one bad value changes nothing
	r.refused(owner, "PUT", "/api/settings", map[string]any{"values": map[string]string{"grace_days": "5", "reminder_days": "99"}}, 400, "invalid")
	items := r.ok(owner, "GET", "/api/settings", nil)["items"].([]any)
	for _, it := range items {
		if it.(map[string]any)["value"] != "" {
			t.Fatalf("a refused batch stored something: %v", it)
		}
	}
	r.ok(owner, "PUT", "/api/settings", map[string]any{"values": map[string]string{"grace_days": "5", "reminder_percent": "90", "username_pattern": "u{tg}_{rand}"}})
	r.refused(owner, "PUT", "/api/settings", map[string]any{"values": map[string]string{"nope": "1"}}, 400, "invalid")
	r.refused(owner, "PUT", "/api/settings", map[string]any{"values": map[string]string{}}, 400, "invalid")
	got := r.ok(owner, "PUT", "/api/settings", map[string]any{"values": map[string]string{"grace_days": ""}})["items"].([]any)
	vals := map[string]string{}
	for _, it := range got {
		m := it.(map[string]any)
		vals[m["key"].(string)] = m["value"].(string)
	}
	if vals["grace_days"] != "" || vals["reminder_percent"] != "90" || vals["username_pattern"] != "u{tg}_{rand}" {
		t.Fatalf("%v", vals)
	}
}

func TestAdminChangesFollowTheSharedRuleAndSpeakPersian(t *testing.T) {
	r := setup(t)
	r.ok(owner, "POST", "/api/admins", map[string]any{"telegram_id": 2, "perms": map[string]bool{"admins": true, "stats": true}})
	r.refused(owner, "POST", "/api/admins", map[string]any{"telegram_id": 2, "perms": map[string]bool{}}, 409, "exists")
	r.refused(owner, "POST", "/api/admins", map[string]any{"telegram_id": -4}, 400, "invalid")
	// a manager cannot hand out a right they lack
	out := r.refused(2, "POST", "/api/admins", map[string]any{"telegram_id": 3, "perms": map[string]bool{"panels": true}}, 403, "cannot_change")
	if !strings.Contains(out["error"].(string), "مدیر") {
		t.Fatal(out)
	}
	r.refused(2, "DELETE", "/api/admins/1", nil, 400, "owner_fixed")
	r.refused(owner, "DELETE", "/api/admins/1", nil, 400, "owner_fixed")
	r.ok(owner, "PATCH", "/api/admins/2", map[string]any{"perms": map[string]bool{"stats": false}})
	r.ok(owner, "DELETE", "/api/admins/2", nil)
}

// V9: every change is in the audit log with who did it, and never with a secret value.
func TestEveryChangeIsAuditedWithItsActorAndNoSecret(t *testing.T) {
	r := setup(t)
	r.ok(owner, "POST", "/api/panels", marzban("de-1"))
	r.ok(owner, "PUT", "/api/panels/1", map[string]any{"name": "de-1", "password": "N3w-Secret", "inbounds": []string{"vless"}, "enabled": true})
	r.ok(owner, "POST", "/api/categories", map[string]any{"title": "ماهانه", "visible": true})
	r.ok(owner, "POST", "/api/locations", map[string]any{"label": "آلمان", "visible": true, "panel_ids": []int{1}})
	r.ok(owner, "POST", "/api/products", product(map[string]any{"location_ids": []int{1}}))
	r.ok(owner, "PUT", "/api/settings", map[string]any{"values": map[string]string{"grace_days": "5"}})
	r.ok(owner, "POST", "/api/admins", map[string]any{"telegram_id": 2, "perms": map[string]bool{}})
	items := r.ok(owner, "GET", "/api/audit", nil)["items"].([]any)
	got := map[string]bool{}
	for _, it := range items {
		m := it.(map[string]any)
		if m["actor"].(float64) != 1 {
			t.Errorf("wrong actor: %v", m)
		}
		got[m["action"].(string)] = true
	}
	for _, want := range []string{"panel.create", "panel.update", "category.create", "location.create", "product.create", "settings.update", "admin.add"} {
		if !got[want] {
			t.Errorf("no audit line for %s", want)
		}
	}
	raw, _ := json.Marshal(items)
	for _, s := range []string{"Sup3r-Secret-pw", "N3w-Secret"} {
		if strings.Contains(string(raw), s) {
			t.Errorf("the audit log holds a secret: %s", s)
		}
	}
	// the update line says credentials changed, not to what
	if !strings.Contains(string(raw), `"credentials_changed":true`) {
		t.Error("the audit line does not say credentials changed")
	}
}
