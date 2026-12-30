package web_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/admin"
)

func TestTheSalesScreensAreRefusedToAdminsWithoutThePermission(t *testing.T) {
	r := setup(t)
	r.addAdmin(2, admin.Perms{})            // nothing
	r.addAdmin(3, admin.Perms{Stats: true}) // may only look at numbers
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/discounts"}, {"POST", "/api/discounts"}, {"PUT", "/api/discounts/1"}, {"DELETE", "/api/discounts/1"},
		{"GET", "/api/plan-templates"}, {"POST", "/api/plan-templates/import"},
		{"GET", "/api/sales/custom"}, {"PUT", "/api/sales/custom"}, {"GET", "/api/sales/trial"}, {"PUT", "/api/sales/trial"},
		{"GET", "/api/sales/referral"}, {"PUT", "/api/sales/referral"}, {"GET", "/api/sales/referral/totals"},
	} {
		for _, user := range []int64{2, 3} {
			r.refused(user, c.method, c.path, map[string]any{}, 403, "forbidden")
		}
		r.refused(99, c.method, c.path, map[string]any{}, 403, "") // no admin at all
	}
}

func audits(r *rig, action string) int {
	r.t.Helper()
	log, err := r.st.AuditLog(context.Background(), 200)
	if err != nil {
		r.t.Fatal(err)
	}
	n := 0
	for _, e := range log {
		if e.Action == action {
			n++
		}
	}
	return n
}

func TestDiscountCodesAreManagedAndAUsedOneStays(t *testing.T) {
	r := setup(t)
	out := r.ok(owner, "POST", "/api/discounts", map[string]any{"code": "spring", "percent": 20, "enabled": true})
	d := out["discount"].(map[string]any)
	if d["code"] != "SPRING" || d["per_user"] != float64(1) || d["used"] != float64(0) {
		t.Fatal(d)
	}
	r.refused(owner, "POST", "/api/discounts", map[string]any{"code": "Spring", "percent": 5}, 409, "conflict")
	r.refused(owner, "POST", "/api/discounts", map[string]any{"code": "both", "percent": 5, "amount_minor": 9}, 400, "invalid")
	r.refused(owner, "POST", "/api/discounts", map[string]any{"code": "cash", "amount_minor": 9}, 400, "invalid")
	r.ok(owner, "PUT", "/api/discounts/1", map[string]any{"code": "spring", "percent": 30, "enabled": false})
	if items := r.ok(owner, "GET", "/api/discounts", nil)["items"].([]any); len(items) != 1 {
		t.Fatal(items)
	}
	r.ok(owner, "DELETE", "/api/discounts/1", nil)
	if audits(r, "discount.create") != 1 || audits(r, "discount.update") != 1 || audits(r, "discount.delete") != 1 {
		t.Fatal("one audit line per change")
	}
}

func TestImportingTheSameTemplatesTwiceSkipsThemAndSaysSo(t *testing.T) {
	r := setup(t)
	if n := len(r.ok(owner, "GET", "/api/plan-templates", nil)["items"].([]any)); n != 9 {
		t.Fatal(n)
	}
	body := map[string]any{"gb": []int{1, 10, 200}, "price_per_gb_minor": 500, "currency": "IRT"}
	out := r.ok(owner, "POST", "/api/plan-templates/import", body)
	if len(out["created"].([]any)) != 3 || len(out["skipped"].([]any)) != 0 {
		t.Fatal(out)
	}
	out = r.ok(owner, "POST", "/api/plan-templates/import", body)
	if len(out["created"].([]any)) != 0 || len(out["skipped"].([]any)) != 3 {
		t.Fatal(out)
	}
	items := r.ok(owner, "GET", "/api/products", nil)["items"].([]any)
	if len(items) != 3 || items[1].(map[string]any)["price_minor"] != float64(5000) || items[1].(map[string]any)["days"] != float64(30) {
		t.Fatal(items)
	}
	r.refused(owner, "POST", "/api/plan-templates/import", map[string]any{"gb": []int{3}, "price_per_gb_minor": 1, "currency": "IRT"}, 400, "invalid")
	if audits(r, "product.import") != 2 {
		t.Fatal("audit")
	}
}

func TestTrialCustomAndReferralSettingsAreSavedTogetherAndChecked(t *testing.T) {
	r := setup(t)
	custom := map[string]any{"enabled": true, "gb_price_minor": 100, "day_price_minor": 0, "gb_min": 1, "gb_max": 10, "days_min": 1, "days_max": 30}
	if out := r.ok(owner, "PUT", "/api/sales/custom", custom); out["active"] != false {
		t.Fatal("on without both prices", out)
	}
	custom["day_price_minor"] = 5
	if out := r.ok(owner, "PUT", "/api/sales/custom", custom); out["active"] != true {
		t.Fatal(out)
	}
	custom["gb_min"] = 20
	r.refused(owner, "PUT", "/api/sales/custom", custom, 400, "invalid")
	if out := r.ok(owner, "GET", "/api/sales/custom", nil); out["gb_min"] != float64(1) {
		t.Fatal("a refused write changed something", out)
	}
	trial := map[string]any{"enabled": true, "mb": 0, "hours": 1, "per_user": 1, "location_id": 0}
	r.refused(owner, "PUT", "/api/sales/trial", trial, 400, "invalid")
	trial["mb"] = 100
	trial["location_id"] = 999
	r.refused(owner, "PUT", "/api/sales/trial", trial, 404, "not_found")
	trial["location_id"] = 0
	r.ok(owner, "PUT", "/api/sales/trial", trial)
	r.refused(owner, "PUT", "/api/sales/referral", map[string]any{"enabled": true, "percent": 51}, 400, "invalid")
	r.ok(owner, "PUT", "/api/sales/referral", map[string]any{"enabled": true, "percent": 50})
}

func TestReferralTotalsFilterByABigId(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	const big = int64(3_000_000_123)
	r.customer(big, "boss")
	if _, _, err := r.st.EnsureInvitedUser(ctx, big+1, "kid", big); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"", "?user=" + strconv.FormatInt(big, 10), "?before=" + strconv.FormatInt(big+1, 10)} {
		items := r.ok(owner, "GET", "/api/sales/referral/totals"+q, nil)["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["invited"] != float64(1) {
			t.Fatal(q, items)
		}
	}
	_, _, raw := r.do(owner, "GET", "/api/sales/referral/totals?user=1", nil)
	if !strings.Contains(raw, `"items":[]`) {
		t.Fatal(raw)
	}
}
