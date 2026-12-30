package web_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

func (r *rig) bulk(body map[string]any) map[string]any {
	r.t.Helper()
	return r.ok(owner, "POST", "/api/services/bulk", body)
}

func ids(vs ...store.Service) []int64 {
	out := make([]int64, 0, len(vs))
	for _, v := range vs {
		out = append(out, v.ID)
	}
	return out
}

func TestBulkRunsItemByItemAndSummarisesWithOneAuditLineEach(t *testing.T) {
	r := setup(t)
	_, f, m := r.seedMix()
	sel := append(ids(m["a1"], m["a2"], m["a6"]), 99999)
	// the preview only counts; nothing moves
	pre := r.bulk(map[string]any{"ids": sel, "action": map[string]any{"type": "disable"}, "dry_run": true})
	if pre["count"] != 3.0 || len(pre["sample"].([]any)) != 3 || f.Calls("DisableUser") != 0 {
		t.Fatalf("%v", pre)
	}
	out := r.bulk(map[string]any{"ids": sel, "action": map[string]any{"type": "disable"}})
	// a6 is already disabled: skipped, not failed
	if out["total"] != 3.0 || out["done"] != 2.0 || out["skipped"] != 1.0 || out["failed"] != 0.0 {
		t.Fatalf("%v", out)
	}
	if f.Users()["acct_one"].Status != panel.StatusDisabled || f.Users()["acct_two"].Status != panel.StatusDisabled {
		t.Fatal("not disabled")
	}
	for _, v := range []store.Service{m["a1"], m["a2"]} {
		if got := r.auditActions(fmt.Sprintf("service:%d", v.ID)); len(got) != 1 || got[0] != "service.disable" {
			t.Errorf("service %d audit %v", v.ID, got)
		}
	}
	if got := r.auditActions("bulk"); len(got) != 1 {
		t.Fatalf("one summary line expected: %v", got)
	}
}

func TestBulkAddGBIsIdempotentPerKeyAndReportsFailuresPerItem(t *testing.T) {
	r := setup(t)
	_, f, m := r.seedMix()
	sel := ids(m["a1"], m["a2"], m["a3"]) // a3 is unlimited: cannot take GB
	act := map[string]any{"type": "add_gb", "gb": 2, "key": "bulk-key-0001"}
	out := r.bulk(map[string]any{"ids": sel, "action": act})
	if out["done"] != 2.0 || out["failed"] != 1.0 {
		t.Fatalf("%v", out)
	}
	items := out["items"].([]any)
	if items[2].(map[string]any)["code"] != "unlimited" {
		t.Fatalf("%v", items[2])
	}
	again := r.bulk(map[string]any{"ids": sel, "action": act})
	if again["done"] != 0.0 || again["skipped"] != 2.0 {
		t.Fatalf("a retry of the same request moved limits again: %v", again)
	}
	if f.Users()["acct_one"].DataLimit != 12*gb || f.Users()["acct_two"].DataLimit != 12*gb {
		t.Fatal("limits are not +2 GB exactly once")
	}
	// one panel down: that item fails, the rest go on
	f.Fail(panel.ErrUnavailable)
	down := r.bulk(map[string]any{"ids": ids(m["a1"], m["a2"]), "action": map[string]any{"type": "add_days", "days": 3, "key": "bulk-key-0002"}})
	if down["failed"] != 2.0 || down["done"] != 0.0 {
		t.Fatalf("%v", down)
	}
	f.Fail(nil)
	if ok := r.bulk(map[string]any{"ids": ids(m["a1"], m["a2"]), "action": map[string]any{"type": "add_days", "days": 3, "key": "bulk-key-0002"}}); ok["done"] != 2.0 {
		t.Fatalf("keys must be free again after failures: %v", ok)
	}
}

func TestBulkByFilterMessageAndDeleteAndRefusals(t *testing.T) {
	r := setup(t)
	_, f, m := r.seedMix()
	// «select everything that matches»: the ending-soon ones
	msg := r.bulk(map[string]any{"match": map[string]any{"state": "ending_soon"}, "action": map[string]any{"type": "message", "text": "تمدید کنید"}})
	if msg["done"] != 2.0 || len(r.said.to(5002)) != 1 || len(r.said.to(5003)) != 1 || len(r.said.to(5001)) != 0 {
		t.Fatalf("%v", msg)
	}
	del := r.bulk(map[string]any{"ids": ids(m["a4"], m["a5"]), "action": map[string]any{"type": "delete", "on_panel": true}})
	if del["done"] != 2.0 || len(f.Users()) != 5 {
		t.Fatalf("%v %d", del, len(f.Users()))
	}
	// refusals: nothing selected, too many, an action that is not for bulk, a bad value, a missing key
	r.refused(owner, "POST", "/api/services/bulk", map[string]any{"action": map[string]any{"type": "disable"}}, 400, "no_selection")
	r.refused(owner, "POST", "/api/services/bulk", map[string]any{"ids": []int64{99998}, "action": map[string]any{"type": "disable"}}, 400, "no_selection")
	many := make([]int64, 501)
	for i := range many {
		many[i] = int64(i + 1)
	}
	r.refused(owner, "POST", "/api/services/bulk", map[string]any{"ids": many, "action": map[string]any{"type": "disable"}}, 400, "too_many")
	r.refused(owner, "POST", "/api/services/bulk", map[string]any{"ids": ids(m["a1"]), "action": map[string]any{"type": "renew", "product_id": 1, "key": "bulk-key-0003"}}, 400, "invalid")
	r.refused(owner, "POST", "/api/services/bulk", map[string]any{"ids": ids(m["a1"]), "action": map[string]any{"type": "add_gb", "gb": 1}}, 400, "invalid")
	r.refused(owner, "POST", "/api/services/bulk", map[string]any{"ids": ids(m["a1"]), "match": map[string]any{"state": ""}, "action": map[string]any{"type": "disable"}}, 400, "no_selection")
}

const importCSV = "username,telegram_id,panel_id,volume_gb,expires_at,note\n" +
	"imp_new,7001,%d,10,2027-01-15,from the old shop\n" +
	"old_account,7002,%d,,,adopted\n" +
	"acct_one,7003,%d,5,,\n" + // already managed
	"Bad Name!,7004,%d,5,,\n" +
	"imp_dup,7005,%d,1,,\n" +
	"imp_dup,7006,%d,1,,\n" +
	"imp_vol,7007,%d,-3,,\n" +
	"imp_date,7008,%d,1,tomorrow,\n" +
	"imp_user,abc,%d,1,,\n" +
	"imp_nopanel,7009,999,1,,\n"

func (r *rig) importBody(pid int, apply bool) map[string]any {
	p := make([]any, 9)
	for i := range p {
		p[i] = pid
	}
	return map[string]any{"format": "csv", "text": fmt.Sprintf(importCSV, p...), "apply": apply}
}

func TestImportPreviewShowsWhatWillHappenAndApplyDoesExactlyThat(t *testing.T) {
	r := setup(t)
	pid, f, _ := r.seedMix()
	if _, err := f.CreateUser(context.Background(), panel.CreateRequest{Username: "old_account", DataLimit: 7 * gb}); err != nil {
		t.Fatal(err)
	}
	before := len(f.Users())
	pre := r.ok(owner, "POST", "/api/services/import", r.importBody(pid, false))
	if len(f.Users()) != before || f.Calls("ListUsers") != 1 {
		t.Fatal("a preview changed the panel, or read the panel more than once")
	}
	actions := map[string]string{}
	for _, row := range pre["rows"].([]any) {
		m := row.(map[string]any)
		actions[m["username"].(string)+fmt.Sprint(m["telegram_id"])] = m["action"].(string)
	}
	want := map[string]string{"imp_new7001": "create", "old_account7002": "adopt", "acct_one7003": "already_managed", "bad name!0": "bad_username",
		"imp_dup7005": "create", "imp_dup7006": "duplicate_in_file", "imp_vol7007": "bad_volume", "imp_date7008": "bad_date",
		"imp_user0": "bad_user", "imp_nopanel7009": "bad_panel"}
	for k, v := range want {
		if actions[k] != v {
			t.Errorf("%s: %q, want %q", k, actions[k], v)
		}
	}
	if s := pre["summary"].(map[string]any); s["create"] != 2.0 || s["adopt"] != 1.0 || s["refused"] != 7.0 {
		t.Fatalf("%v", s)
	}
	if v, err := r.st.ServiceByRemote(context.Background(), pid, "imp_new"); err == nil {
		t.Fatalf("a preview wrote a service: %+v", v)
	}

	out := r.ok(owner, "POST", "/api/services/import", r.importBody(pid, true))
	if out["applied"] != 3.0 || out["failed"] != 0.0 {
		t.Fatalf("%v", out)
	}
	created, err := r.st.ServiceByRemote(context.Background(), pid, "imp_new")
	if err != nil || created.UserID != 7001 || created.VolumeBytes != 10*gb || created.Note != "from the old shop" || created.ExpiresAt == nil || created.ExpiresAt.Format("2006-01-02") != "2027-01-15" {
		t.Fatalf("%+v %v", created, err)
	}
	if f.Users()["imp_new"].DataLimit != 10*gb {
		t.Fatal("not created on the panel with its limit")
	}
	adopted, err := r.st.ServiceByRemote(context.Background(), pid, "old_account")
	if err != nil || adopted.UserID != 7002 || adopted.VolumeBytes != 7*gb {
		t.Fatalf("%+v %v", adopted, err)
	}
	if _, err := r.st.User(context.Background(), 7002); err != nil {
		t.Fatal("the customer was not recorded", err)
	}
	// again: everything is already managed, nothing is created twice
	again := r.ok(owner, "POST", "/api/services/import", r.importBody(pid, true))
	if again["applied"] != 0.0 {
		t.Fatalf("a second apply of the same file made more services: %v", again)
	}
	if lines := r.auditActions("import"); len(lines) < 1 {
		t.Fatal("the import was not audited")
	}
}

func TestBadImportFilesAreRefusedWholeAndPanelsThatAreDownAreReported(t *testing.T) {
	r := setup(t)
	pid, f, _ := r.seedMix()
	bad := []map[string]any{
		{"format": "csv", "text": ""},
		{"format": "csv", "text": "username,telegram_id\nx,1\n"},                        // no panel_id column
		{"format": "csv", "text": "just one line"},                                      // no rows
		{"format": "json", "text": `{"not":"a list"}`},                                  // not a list
		{"format": "json", "text": `[]`},                                                // empty
		{"format": "json", "text": `[{"username":["x"],"telegram_id":1,"panel_id":1}]`}, // a list as a value
		{"format": "xml", "text": "<a/>"},
	}
	for _, b := range bad {
		r.refused(owner, "POST", "/api/services/import", b, 400, "bad_file")
	}
	r.refused(owner, "POST", "/api/services/import", map[string]any{"format": "csv", "text": "x", "surprise": 1}, 400, "bad_body")
	r.refused(owner, "POST", "/api/services/import", map[string]any{"format": "csv", "text": strings.Repeat("a", 600<<10)}, 400, "bad_body")
	var sb strings.Builder
	sb.WriteString("username,telegram_id,panel_id\n")
	for i := 0; i < 501; i++ {
		fmt.Fprintf(&sb, "u%05d,1,%d\n", i, pid)
	}
	r.refused(owner, "POST", "/api/services/import", map[string]any{"format": "csv", "text": sb.String()}, 400, "bad_file")

	// JSON works like CSV
	js := fmt.Sprintf(`[{"username":"json_one","telegram_id":8001,"panel_id":%d,"volume_gb":3}]`, pid)
	out := r.ok(owner, "POST", "/api/services/import", map[string]any{"format": "json", "text": js, "apply": true})
	if out["applied"] != 1.0 || f.Users()["json_one"].DataLimit != 3*gb {
		t.Fatalf("%v", out)
	}
	// a panel that does not answer is reported per row and nothing is written
	f.Fail(panel.ErrUnavailable)
	down := r.ok(owner, "POST", "/api/services/import", map[string]any{"format": "csv", "text": fmt.Sprintf("username,telegram_id,panel_id\nwill_fail,1,%d\n", pid), "apply": true})
	if down["applied"] != 0.0 || down["rows"].([]any)[0].(map[string]any)["action"] != "panel_unavailable" {
		t.Fatalf("%v", down)
	}
}

func TestExportIsACsvTheImportAcceptsAndSpreadsheetFormulasAreDefused(t *testing.T) {
	r := setup(t)
	_, _, m := r.seedMix()
	r.action(m["a1"].ID, map[string]any{"type": "note", "note": "=HYPERLINK(\"http://evil\")"})
	req := httptest.NewRequest("GET", "/api/services/export?state=active", nil)
	req.Header.Set(panelv1.HeaderIdentity, r.sign(owner))
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") || !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(body, "\ufeff")), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "username,telegram_id,panel_id,volume_gb,expires_at,note") {
		t.Fatalf("%q", lines)
	}
	if strings.Contains(body, "=HYPERLINK") && !strings.Contains(body, "'=HYPERLINK") {
		t.Fatal("a formula cell is not defused")
	}
	if strings.Contains(body, "fake.example") || strings.Contains(body, "sub/") {
		t.Fatal("the export leaks subscription links")
	}
	r.refused(owner, "GET", "/api/services/export?state=nope", nil, 400, "invalid")
}

func TestAdminCanGiveAServiceAndMakeItStartOnTheFirstConnectionWhereThePanelCan(t *testing.T) {
	r := setup(t)
	pid, f := r.addPanel("marzban")
	r.ok(owner, "POST", "/api/categories", map[string]any{"title": "ماهانه", "visible": true})
	loc := r.ok(owner, "POST", "/api/locations", map[string]any{"label": "آلمان", "visible": true, "panel_ids": []int{pid}})["location"].(map[string]any)
	prod := r.ok(owner, "POST", "/api/products", product(map[string]any{"volume_gb": 10, "days": 30, "location_ids": []int{int(loc["id"].(float64))}}))["product"].(map[string]any)
	if err := r.st.SetHealth(context.Background(), pid, store.HealthResult{Healthy: true, At: r.now, NextAt: r.now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.st.EnsureUser(context.Background(), 6001, "buyer"); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"product_id": prod["id"], "location_id": loc["id"], "on_hold": true, "note": "gift", "key": "grant-key-0001"}
	out := r.ok(owner, "POST", "/api/users/6001/services", body)
	svc := out["service"].(map[string]any)
	if out["created"] != true || svc["status"] != "on_hold" || svc["expires_at"] != nil || svc["note"] != "gift" || svc["user_id"] != 6001.0 {
		t.Fatalf("%v", out)
	}
	if u := f.Users()[svc["username"].(string)]; u.Status != panel.StatusOnHold || u.DataLimit != 10*gb {
		t.Fatalf("%+v", u)
	}
	// the same key is the same service
	again := r.ok(owner, "POST", "/api/users/6001/services", body)
	if again["created"] != false || again["service"].(map[string]any)["id"] != svc["id"] || len(f.Users()) != 1 {
		t.Fatalf("%v", again)
	}
	// a normal grant counts days from now
	norm := r.ok(owner, "POST", "/api/users/6001/services", map[string]any{"product_id": prod["id"], "location_id": loc["id"], "key": "grant-key-0002"})["service"].(map[string]any)
	if norm["status"] != "active" || norm["expires_at"] == nil || norm["price_minor"] != 0.0 {
		t.Fatalf("%v", norm)
	}
	// a panel that cannot do on-hold: refused, no account made
	r.plain[pid] = true
	r.fakes[pid].SetCaps(panel.Caps{})
	n := len(f.Users())
	r.refused(owner, "POST", "/api/users/6001/services", map[string]any{"product_id": prod["id"], "location_id": loc["id"], "on_hold": true, "key": "grant-key-0003"}, 409, "unsupported")
	if len(f.Users()) != n {
		t.Fatal("an account was made on a panel that cannot hold it")
	}
	// bad input
	r.refused(owner, "POST", "/api/users/6001/services", map[string]any{"product_id": prod["id"], "location_id": loc["id"]}, 400, "invalid")
	r.refused(owner, "POST", "/api/users/6001/services", map[string]any{"product_id": 0, "location_id": 1, "key": "grant-key-0004"}, 400, "invalid")
	r.refused(owner, "POST", "/api/users/6999/services", map[string]any{"product_id": prod["id"], "location_id": loc["id"], "key": "grant-key-0005"}, 404, "not_found")
}
