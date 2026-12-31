package web_test

import (
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/admin"
)

func host(extra map[string]any) map[string]any {
	h := map[string]any{"remark": "{USERNAME} cdn", "address": []string{" cdn.example.net "}, "enabled": true}
	for k, v := range extra {
		h[k] = v
	}
	return map[string]any{"inbound": "", "host": h}
}

func TestAHostIsAddedPreviewedOrderedAndRemoved(t *testing.T) {
	r := setup(t)
	r.ok(owner, "POST", "/api/panels", marzban("de-1"))
	view := r.ok(owner, "GET", "/api/configs", nil)
	first := view["configs"].([]any)[0].(map[string]any)
	if first["ref"] != "vless" || first["enabled"] != true {
		t.Fatal(first)
	}
	preview := r.ok(owner, "POST", "/api/configs/1/preview", host(map[string]any{"port": 2053}))
	if preview["address"] != "cdn.example.net" || preview["port"] != float64(2053) || !strings.Contains(preview["name"].(string), "ali_1024") {
		t.Fatal(preview)
	}
	if list := r.ok(owner, "GET", "/api/configs/1/hosts", nil)["hosts"].([]any); len(list) != 0 {
		t.Fatal("a preview was stored", list)
	}
	r.ok(owner, "POST", "/api/configs/1/hosts", host(nil))
	list := r.ok(owner, "POST", "/api/configs/1/hosts", host(map[string]any{"remark": "two"}))["hosts"].([]any)
	if len(list) != 2 || list[0].(map[string]any)["address"].([]any)[0] != "cdn.example.net" {
		t.Fatal(list)
	}
	list = r.ok(owner, "POST", "/api/configs/1/hosts/order", map[string]any{"inbound": "", "ids": []int{2, 1}})["hosts"].([]any)
	if list[0].(map[string]any)["remark"] != "two" {
		t.Fatal(list)
	}
	r.ok(owner, "PUT", "/api/configs/1/hosts/2", host(map[string]any{"remark": "renamed", "enabled": false}))
	list = r.ok(owner, "DELETE", "/api/configs/1/hosts/1", nil)["hosts"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["remark"] != "renamed" || list[0].(map[string]any)["enabled"] != false {
		t.Fatal(list)
	}
}

func TestAHostThatCannotBeUsedIsRefused(t *testing.T) {
	r := setup(t)
	r.ok(owner, "POST", "/api/panels", marzban("de-1"))
	for field, extra := range map[string]map[string]any{
		"address": {"address": []string{"https://evil.example/x"}},
		"port":    {"port": 70000},
		"sni":     {"sni": []string{"a b"}},
		"remark":  {"remark": " "},
	} {
		out := r.refused(owner, "POST", "/api/configs/1/hosts", host(extra), 400, "invalid")
		if out["field"] != field {
			t.Fatal(field, out)
		}
	}
	r.refused(owner, "POST", "/api/configs/1/hosts", map[string]any{"inbound": "nope", "host": map[string]any{}}, 400, "invalid")
	r.refused(owner, "POST", "/api/configs/99/hosts", host(nil), 404, "not_found")
	r.refused(owner, "DELETE", "/api/configs/1/hosts/99", nil, 404, "not_found")
}

func TestHostsAreForThoseWhoManagePanels(t *testing.T) {
	r := setup(t)
	r.ok(owner, "POST", "/api/panels", marzban("de-1"))
	r.addAdmin(2, admin.Perms{Catalog: true})
	r.addAdmin(3, admin.Perms{Stats: true})
	r.ok(2, "GET", "/api/configs", nil)
	r.refused(3, "GET", "/api/configs", nil, 403, "forbidden")
	for _, path := range []string{"/api/configs/1/hosts", "/api/configs/1/preview", "/api/panels/1/sync"} {
		r.refused(2, "POST", path, host(nil), 403, "forbidden")
	}
}

func TestConfigsAreAssignedInBulk(t *testing.T) {
	r := setup(t)
	r.ok(owner, "POST", "/api/panels", marzban("de-1"))
	r.ok(owner, "POST", "/api/locations", map[string]any{"label": "آلمان", "visible": true})
	r.ok(owner, "POST", "/api/categories", map[string]any{"title": "vip", "visible": true})
	r.ok(owner, "POST", "/api/configs/update", map[string]any{"ids": []int{1}, "set_locations": []int{1}, "add_categories": []int{1}, "enabled": false})
	got := r.ok(owner, "GET", "/api/configs", nil)["configs"].([]any)[0].(map[string]any)
	if got["enabled"] != false || len(got["location_ids"].([]any)) != 1 || len(got["category_ids"].([]any)) != 1 {
		t.Fatal(got)
	}
	r.refused(owner, "POST", "/api/configs/update", map[string]any{"ids": []int{1}, "set_locations": []int{42}}, 400, "invalid")
	r.refused(owner, "DELETE", "/api/categories/1", nil, 409, "conflict")
}

// LAW-BOT-VPN-09: one save makes a display host; a tampered address or port
// is forced back to 127.0.0.1:1 and its kind cannot be edited away.
func TestADisplayHostIsForcedLocalAndKeepsItsKind(t *testing.T) {
	r := setup(t)
	r.ok(owner, "POST", "/api/panels", marzban("de-1"))
	demo := map[string]any{"remark": "نمایشی | {DATA_LEFT}", "display": true, "enabled": true,
		"address": []string{"evil.example.com"}, "port": 8443, "security": "tls"}
	preview := r.ok(owner, "POST", "/api/configs/1/preview", map[string]any{"inbound": "", "host": demo})
	if preview["address"] != "127.0.0.1" || preview["port"] != float64(1) {
		t.Fatal(preview)
	}
	list := r.ok(owner, "POST", "/api/configs/1/hosts", map[string]any{"inbound": "", "host": demo})["hosts"].([]any)
	saved := list[0].(map[string]any)
	if saved["display"] != true || saved["address"].([]any)[0] != "127.0.0.1" || saved["port"] != float64(1) || saved["security"] != "" {
		t.Fatal(saved)
	}
	real := map[string]any{"remark": "now real", "display": false, "enabled": true, "address": []string{"cdn.example.net"}}
	r.refused(owner, "PUT", "/api/configs/1/hosts/1", map[string]any{"inbound": "", "host": real}, 400, "invalid")
}
