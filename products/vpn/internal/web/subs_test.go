package web_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/fake"
)

// oneLine connects a panel and returns a sub line of its inbound.
func (r *rig) oneLine() map[string]any {
	r.t.Helper()
	p := r.ok(owner, "POST", "/api/panels", marzban("آلمان"))["panel"].(map[string]any)
	r.fakes[int(p["id"].(float64))] = fake.New(nil)
	choices := r.ok(owner, "GET", "/api/subs", nil)["choices"].([]any)
	c := choices[0].(map[string]any)
	return map[string]any{"config_id": c["config_id"], "inbound": c["inbound"], "host_id": nil}
}

func TestSubsAreSavedListedAndAttachedToProducts(t *testing.T) {
	r := setup(t)
	line := r.oneLine()
	r.ok(owner, "POST", "/api/locations", map[string]any{"label": "آلمان", "visible": true, "panel_ids": []int{1}})
	body := map[string]any{"name": "ویژه", "enabled": true, "items": []any{line}, "product_ids": []int{}}
	out := r.ok(owner, "POST", "/api/subs", body)
	subs := out["subs"].([]any)
	if len(subs) != 1 || out["on"] != true || len(subs[0].(map[string]any)["items"].([]any)) != 1 {
		t.Fatalf("subs: %v", out)
	}
	id := int(subs[0].(map[string]any)["id"].(float64))
	body["name"] = "معمولی"
	out = r.ok(owner, "PUT", fmt.Sprintf("/api/subs/%d", id), body)
	if out["subs"].([]any)[0].(map[string]any)["name"] != "معمولی" {
		t.Fatalf("not renamed: %v", out)
	}
	out = r.ok(owner, "DELETE", fmt.Sprintf("/api/subs/%d", id), nil)
	if len(out["subs"].([]any)) != 0 {
		t.Fatalf("not deleted: %v", out)
	}
}

func TestASubIsRefusedInPersian(t *testing.T) {
	r := setup(t)
	line := r.oneLine()
	bad := []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"name": " ", "items": []any{line}}, "name"},
		{map[string]any{"name": "a", "items": []any{map[string]any{"config_id": 999, "inbound": ""}}}, "items"},
		{map[string]any{"name": "a", "items": []any{line, line}}, "items"},
	}
	for _, c := range bad {
		out := r.refused(owner, "POST", "/api/subs", c.body, 400, "")
		if out["field"] != c.field || !strings.ContainsAny(out["error"].(string), "ابسشک") {
			t.Errorf("%v: %v", c.body["name"], out)
		}
	}
}

func TestSubRoutesCheckPermissions(t *testing.T) {
	r := setup(t)
	r.addAdmin(2, admin.Perms{})
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/subs"}, {"POST", "/api/subs"}, {"PUT", "/api/subs/1"}, {"DELETE", "/api/subs/1"}, {"PUT", "/api/services/1/sub"},
	} {
		r.refused(2, c.method, c.path, map[string]any{}, 403, "forbidden")
	}
}

func TestTheServicePageShowsItsSubAndAccounts(t *testing.T) {
	r := setup(t)
	line := r.oneLine()
	v := r.seedSvc(1, r.fakes[1], "u_aaaaaa", svcOpt{vol: 10 * gb})
	r.ok(owner, "POST", "/api/subs", map[string]any{"name": "ویژه", "enabled": true, "items": []any{line}, "product_ids": []int{}})
	sub := r.ok(owner, "PUT", fmt.Sprintf("/api/services/%d/sub", v.ID), map[string]any{"sub_id": 1})
	accounts := sub["accounts"].([]any)
	if sub["choice"] != float64(1) || len(accounts) != 1 {
		t.Fatalf("sub of the service: %v", sub)
	}
	detail := r.ok(owner, "GET", fmt.Sprintf("/api/services/%d", v.ID), nil)
	if detail["sub"] == nil {
		t.Fatalf("no sub on the page: %v", detail)
	}
	r.refused(owner, "DELETE", "/api/subs/1", nil, 409, "in_use")
}

// userMap is a panel's listing by username, as the sync job reads it.
func userMap(t *testing.T, p *fake.Panel) map[string]panel.User {
	t.Helper()
	list, err := p.ListUsers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]panel.User{}
	for _, u := range list {
		out[u.Username] = u
	}
	return out
}

func TestTheServicePageTotalIsTheSumOfItsAccounts(t *testing.T) {
	r := setup(t)
	first := r.oneLine()
	other := marzban("هلند")
	other["base_url"] = "https://nl1.example.com:8443/"
	p := r.ok(owner, "POST", "/api/panels", other)["panel"].(map[string]any)
	r.fakes[int(p["id"].(float64))] = fake.New(nil)
	choices := r.ok(owner, "GET", "/api/subs", nil)["choices"].([]any)
	last := choices[len(choices)-1].(map[string]any)
	second := map[string]any{"config_id": last["config_id"], "inbound": last["inbound"], "host_id": nil}
	v := r.seedSvc(1, r.fakes[1], "u_aaaaaa", svcOpt{vol: 10 * gb})
	r.ok(owner, "POST", "/api/subs", map[string]any{"name": "دو", "enabled": true, "items": []any{first, second}, "product_ids": []int{}})
	r.ok(owner, "PUT", fmt.Sprintf("/api/services/%d/sub", v.ID), map[string]any{"sub_id": 1})
	for id, used := range map[int]int64{1: 2 * gb, 2: gb} {
		for name := range r.fakes[id].Users() {
			r.fakes[id].Use(name, used)
		}
		r.keeper.Observe(t.Context(), id, userMap(t, r.fakes[id]), r.now.Add(time.Minute))
	}
	detail := r.ok(owner, "GET", fmt.Sprintf("/api/services/%d", v.ID), nil)
	accounts := detail["sub"].(map[string]any)["accounts"].([]any)
	sum := 0.0
	for _, a := range accounts {
		sum += a.(map[string]any)["used_bytes"].(float64)
	}
	total := detail["service"].(map[string]any)["used_bytes"]
	if len(accounts) != 2 || sum != float64(3*gb) || total != sum || detail["live"] != nil {
		t.Fatalf("total %v, accounts %v, live %v", total, accounts, detail["live"])
	}
}
