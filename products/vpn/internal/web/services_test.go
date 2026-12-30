package web_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"

	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/fake"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const gb = int64(1) << 30

// addPanel stores a panel of the kind (through the API, as the panel UI does)
// and gives the handler a fake to talk to under its id.
func (r *rig) addPanel(kind string) (int, *fake.Panel) {
	r.t.Helper()
	body := marzban(fmt.Sprintf("%s-%d", kind, len(r.fakes)+1))
	if kind != "marzban" {
		body = map[string]any{"name": kind + "-x", "kind": kind, "base_url": "https://h.example.com/ADMINPATH-secret/", "token": "tok-123456", "enabled": true}
	}
	out := r.ok(owner, "POST", "/api/panels", body)
	id := int(out["panel"].(map[string]any)["id"].(float64))
	f := fake.New(func() time.Time { return r.now })
	r.fakes[id] = f
	return id, f
}

type svcOpt struct {
	vol, used int64
	exp       *time.Time
	status    string
	online    *time.Time
	note      string
	tg        int64
}

func (r *rig) in(d time.Duration) *time.Time { t := r.now.Add(d); return &t }

// seedSvc makes the account on the fake panel and records the service.
func (r *rig) seedSvc(pid int, f *fake.Panel, name string, o svcOpt) store.Service {
	r.t.Helper()
	ctx := context.Background()
	if o.tg == 0 {
		o.tg = 5000
	}
	if o.status == "" {
		o.status = store.SvcActive
	}
	if _, _, err := r.st.EnsureUser(ctx, o.tg, fmt.Sprintf("cust%d", o.tg)); err != nil {
		r.t.Fatal(err)
	}
	req := panel.CreateRequest{Username: name, DataLimit: o.vol}
	if o.exp != nil {
		req.ExpiresAt = *o.exp
	}
	if _, err := f.CreateUser(ctx, req); err != nil {
		r.t.Fatal(err)
	}
	f.Use(name, o.used)
	if o.online != nil {
		f.Online(name, *o.online, "1.1.1.1")
	}
	v, _, err := r.st.CreateService(ctx, store.NewService{UserID: o.tg, ProductTitle: "پایه", Currency: "IRT", PanelID: pid, Username: name,
		Status: o.status, VolumeBytes: o.vol, ExpiresAt: o.exp, SubURL: "https://fake.example/sub/" + name, Note: o.note, OnlineAt: o.online})
	if err != nil {
		r.t.Fatal(err)
	}
	if o.used > 0 {
		if err := r.st.ApplyServiceChange(ctx, v.ID, store.ServiceChange{UsedBytes: &o.used}); err != nil {
			r.t.Fatal(err)
		}
	}
	return v
}

func names(out map[string]any) []string {
	var n []string
	for _, it := range out["items"].([]any) {
		n = append(n, it.(map[string]any)["username"].(string))
	}
	sort.Strings(n)
	return n
}

func (r *rig) list(q string) map[string]any { return r.ok(owner, "GET", "/api/services?"+q, nil) }

func (r *rig) action(id int64, body map[string]any) map[string]any {
	r.t.Helper()
	return r.ok(owner, "POST", fmt.Sprintf("/api/services/%d/action", id), body)
}

func resultOf(out map[string]any) map[string]any { return out["result"].(map[string]any) }

// seedMix makes seven services in every state the list filters on.
func (r *rig) seedMix() (int, *fake.Panel, map[string]store.Service) {
	pid, f := r.addPanel("marzban")
	m := map[string]store.Service{}
	m["a1"] = r.seedSvc(pid, f, "acct_one", svcOpt{vol: 10 * gb, used: gb, exp: r.in(30 * 24 * time.Hour), online: r.in(-time.Minute), note: "vip friend", tg: 5001})
	m["a2"] = r.seedSvc(pid, f, "acct_two", svcOpt{vol: 10 * gb, used: 9 * gb, exp: r.in(30 * 24 * time.Hour), online: r.in(-2 * time.Hour), tg: 5002})
	m["a3"] = r.seedSvc(pid, f, "acct_three", svcOpt{exp: r.in(2 * 24 * time.Hour), tg: 5003})
	m["a4"] = r.seedSvc(pid, f, "acct_four", svcOpt{vol: 5 * gb, used: gb, exp: r.in(-3 * 24 * time.Hour), status: store.SvcExpired, tg: 5004})
	m["a5"] = r.seedSvc(pid, f, "acct_five", svcOpt{vol: 5 * gb, used: 5 * gb, status: store.SvcLimited, tg: 5005})
	m["a6"] = r.seedSvc(pid, f, "acct_six", svcOpt{vol: 5 * gb, used: gb, status: store.SvcDisabled, tg: 5006})
	m["a7"] = r.seedSvc(pid, f, "acct_seven", svcOpt{vol: 5 * gb, status: store.SvcOnHold, tg: 5007})
	return pid, f, m
}

func TestTheListFiltersByEveryStateTheAdminAsksFor(t *testing.T) {
	r := setup(t)
	r.seedMix()
	want := map[string][]string{
		"":                {"acct_five", "acct_four", "acct_one", "acct_seven", "acct_six", "acct_three", "acct_two"},
		"active":          {"acct_one", "acct_three", "acct_two"},
		"expired":         {"acct_four"},
		"out_of_data":     {"acct_five"},
		"ending_soon":     {"acct_three", "acct_two"}, // two days left; 90% used
		"disabled":        {"acct_six"},
		"online":          {"acct_one"},
		"never_connected": {"acct_seven", "acct_three"},
		"on_hold":         {"acct_seven"},
	}
	for state, exp := range want {
		out := r.list("state=" + state)
		got := names(out)
		sort.Strings(exp)
		if strings.Join(got, ",") != strings.Join(exp, ",") || int(out["total"].(float64)) != len(exp) {
			t.Errorf("state %q: got %v total %v, want %v", state, got, out["total"], exp)
		}
	}
	counts := r.list("counts=1")["counts"].(map[string]any)
	if counts["all"] != 7.0 || counts["ending_soon"] != 2.0 || counts["online"] != 1.0 || counts["never_connected"] != 2.0 {
		t.Fatalf("counts %v", counts)
	}
	r.refused(owner, "GET", "/api/services?state=bogus", nil, 400, "invalid")
	r.refused(owner, "GET", "/api/services?sort=bogus", nil, 400, "invalid")
}

func TestSearchFindsByIdNameNoteAndCustomerAndSortAndPagesAreStable(t *testing.T) {
	r := setup(t)
	_, _, m := r.seedMix()
	for q, exp := range map[string]string{
		"vip":                  "acct_one",   // note
		"ACCT_TH":              "acct_three", // name, any case
		"cust5004":             "acct_four",  // the customer's @username
		"@cust5005":            "acct_five",  // with the @
		"5006":                 "acct_six",   // telegram id
		fmt.Sprint(m["a2"].ID): "acct_two",   // service id
		"%25":                  "",           // a wildcard matches nothing special
		"nothing-like-this":    "",
	} {
		got := strings.Join(names(r.list("q="+q)), ",")
		if got != exp {
			t.Errorf("q=%q: got %q, want %q", q, got, exp)
		}
	}
	// sorted by days left: the soonest end first, never-ending last
	first := r.list("sort=expiry&per=3")
	items := first["items"].([]any)
	if items[0].(map[string]any)["username"] != "acct_four" || len(items) != 3 || first["total"] != 7.0 {
		t.Fatalf("%v", first)
	}
	// pages do not overlap and cover everything
	seen := map[string]bool{}
	for p := 1; p <= 3; p++ {
		for _, n := range names(r.list(fmt.Sprintf("sort=name&per=3&page=%d", p))) {
			if seen[n] {
				t.Fatalf("%s is on two pages", n)
			}
			seen[n] = true
		}
	}
	if len(seen) != 7 {
		t.Fatal(seen)
	}
	if got := names(r.list("sort=seen&per=1")); got[0] != "acct_one" {
		t.Fatalf("most recently seen first: %v", got)
	}
}

func TestCapabilityFlagsAreShownPerPanelSoTheWebHidesWhatItCannotDo(t *testing.T) {
	r := setup(t)
	mz, _ := r.addPanel("marzban")
	hd, _ := r.addPanel("hiddify")
	out := r.list("")
	caps := map[int]map[string]any{}
	for _, p := range out["panels"].([]any) {
		pm := p.(map[string]any)
		caps[int(pm["id"].(float64))] = pm["caps"].(map[string]any)
	}
	if caps[mz]["online"] != true || caps[mz]["revoke_sub"] != true || caps[mz]["on_hold"] != true || caps[mz]["connected_ips"] != false || caps[mz]["device_limit"] != false {
		t.Fatalf("marzban %v", caps[mz])
	}
	for k, v := range caps[hd] {
		if v != false {
			t.Errorf("hiddify claims %s", k)
		}
	}
}

func TestServiceDetailHasLinkLiveNumbersIPsActivityAndAQRCode(t *testing.T) {
	r := setup(t)
	pid, f, m := r.seedMix()
	f.Online("acct_one", r.now.Add(-30*time.Second), "5.5.5.5", "6.6.6.6")
	r.action(m["a1"].ID, map[string]any{"type": "note", "note": "call me"})
	out := r.ok(owner, "GET", fmt.Sprintf("/api/services/%d", m["a1"].ID), nil)
	live := out["live"].(map[string]any)
	if out["sub_url"] != "https://fake.example/sub/acct_one" || live["ok"] != true || live["online"] != true || len(live["ips"].([]any)) != 2 {
		t.Fatalf("%v", out)
	}
	if out["panel"].(map[string]any)["id"] != float64(pid) {
		t.Fatal(out["panel"])
	}
	act := out["activity"].([]any)
	if len(act) != 1 || act[0].(map[string]any)["action"] != "service.note" {
		t.Fatalf("activity %v", act)
	}
	// the QR is a PNG of the link
	req := httptest.NewRequest("GET", fmt.Sprintf("/api/services/%d/qr", m["a1"].ID), nil)
	req.Header.Set(panelv1.HeaderIdentity, r.sign(owner))
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || !strings.HasPrefix(rec.Body.String(), "\x89PNG") {
		t.Fatalf("qr %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	// a panel that is down does not break the page: the stored numbers stay
	f.Fail(panel.ErrUnavailable)
	out = r.ok(owner, "GET", fmt.Sprintf("/api/services/%d", m["a1"].ID), nil)
	if l := out["live"].(map[string]any); l["ok"] != false || l["code"] != "panel_unavailable" {
		t.Fatalf("%v", l)
	}
	r.refused(owner, "GET", "/api/services/99999", nil, 404, "not_found")
}

func TestEnableAndDisableChangeThePanelAndOurRecordAndAreSafeToRepeat(t *testing.T) {
	r := setup(t)
	_, f, m := r.seedMix()
	id := m["a1"].ID
	res := resultOf(r.action(id, map[string]any{"type": "disable"}))
	if res["ok"] != true || res["changed"] != true {
		t.Fatal(res)
	}
	if f.Users()["acct_one"].Status != panel.StatusDisabled {
		t.Fatal("not disabled on the panel")
	}
	again := resultOf(r.action(id, map[string]any{"type": "disable"}))
	if again["changed"] != false || again["code"] != "unchanged" || f.Calls("DisableUser") != 1 {
		t.Fatalf("a second disable touched the panel: %v", again)
	}
	if st := r.action(id, map[string]any{"type": "enable"})["service"].(map[string]any)["status"]; st != "active" {
		t.Fatal(st)
	}
	if f.Users()["acct_one"].Status != panel.StatusActive {
		t.Fatal("not enabled on the panel")
	}
}

func TestAddAndReduceGBAndAddDaysMoveTheLimitOnceWhateverIsRetried(t *testing.T) {
	r := setup(t)
	_, f, m := r.seedMix()
	id := m["a2"].ID // 10 GB, 9 used, +30 days
	body := map[string]any{"type": "add_gb", "gb": 5, "key": "key-add-gb-1"}
	r.action(id, body)
	retry := resultOf(r.action(id, body))
	if retry["code"] != "unchanged" || retry["changed"] != false {
		t.Fatalf("%v", retry)
	}
	if got := f.Users()["acct_two"].DataLimit; got != 15*gb {
		t.Fatalf("the limit moved to %d, want 15 GB once", got)
	}
	v, _ := r.st.Service(context.Background(), id)
	if v.VolumeBytes != 15*gb {
		t.Fatal(v.VolumeBytes)
	}
	// a new key is a new request
	r.action(id, map[string]any{"type": "add_gb", "gb": 1, "key": "key-add-gb-2"})
	if f.Users()["acct_two"].DataLimit != 16*gb {
		t.Fatal("second key did not apply")
	}
	// reducing below a megabyte would mean unlimited: refused, nothing changed
	low := resultOf(r.action(id, map[string]any{"type": "reduce_gb", "gb": 16, "key": "key-reduce-1"}))
	if low["code"] != "too_low" || f.Users()["acct_two"].DataLimit != 16*gb {
		t.Fatalf("%v", low)
	}
	// the refused key can be used again once the request is sane
	ok := resultOf(r.action(id, map[string]any{"type": "reduce_gb", "gb": 6, "key": "key-reduce-1"}))
	if ok["ok"] != true || f.Users()["acct_two"].DataLimit != 10*gb {
		t.Fatalf("%v", ok)
	}
	// days
	before := v.ExpiresAt
	r.action(id, map[string]any{"type": "add_days", "days": 7, "key": "key-days-0001"})
	r.action(id, map[string]any{"type": "add_days", "days": 7, "key": "key-days-0001"})
	v, _ = r.st.Service(context.Background(), id)
	if d := v.ExpiresAt.Sub(*before); d != 7*24*time.Hour {
		t.Fatalf("expiry moved by %v, want 7 days once", d)
	}
	if !f.Users()["acct_two"].ExpiresAt.Equal(*v.ExpiresAt) {
		t.Fatal("panel and record disagree on the end date")
	}
	// refusals that need no panel call
	if res := resultOf(r.action(m["a3"].ID, map[string]any{"type": "add_gb", "gb": 1, "key": "key-unlimited-1"})); res["code"] != "unlimited" {
		t.Fatal(res)
	}
	if res := resultOf(r.action(m["a5"].ID, map[string]any{"type": "add_days", "days": 1, "key": "key-never-0001"})); res["code"] != "never_expires" {
		t.Fatal(res)
	}
	// input checks name the field
	for _, c := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"type": "add_gb", "gb": 0, "key": "key-0000001"}, "gb"},
		{map[string]any{"type": "add_gb", "gb": 1}, "key"},
		{map[string]any{"type": "add_days", "days": 0, "key": "key-0000001"}, "days"},
		{map[string]any{"type": "nope"}, "type"},
		{map[string]any{"type": "device_limit"}, "limit"},
	} {
		out := r.refused(owner, "POST", fmt.Sprintf("/api/services/%d/action", id), c.body, 400, "invalid")
		if out["field"] != c.field {
			t.Errorf("%v: field %v, want %s", c.body, out["field"], c.field)
		}
	}
}

func TestAFailedPanelCallChangesNothingAndGivesTheKeyBack(t *testing.T) {
	r := setup(t)
	_, f, m := r.seedMix()
	id := m["a1"].ID
	body := map[string]any{"type": "add_gb", "gb": 3, "key": "key-down-0001"}
	f.Fail(panel.ErrUnavailable)
	res := resultOf(r.action(id, body))
	if res["ok"] != false || res["code"] != "panel_unavailable" {
		t.Fatal(res)
	}
	v, _ := r.st.Service(context.Background(), id)
	if v.VolumeBytes != 10*gb {
		t.Fatal("the record moved although the panel failed")
	}
	f.Fail(nil)
	if res := resultOf(r.action(id, body)); res["ok"] != true || res["changed"] != true {
		t.Fatalf("the same key must work again after a failure: %v", res)
	}
	f.Fail(panel.ErrNotFound)
	if res := resultOf(r.action(id, map[string]any{"type": "reset_usage"})); res["code"] != "panel_missing" {
		t.Fatal(res)
	}
}

func TestResetUsageNoteDeviceLimitClearIPsAndRevokeUseTheCapabilityOfThePanel(t *testing.T) {
	r := setup(t)
	pid, f, m := r.seedMix()
	id := m["a2"].ID
	if res := resultOf(r.action(id, map[string]any{"type": "reset_usage"})); res["ok"] != true || f.Users()["acct_two"].UsedData != 0 {
		t.Fatal(res)
	}
	if v, _ := r.st.Service(context.Background(), id); v.UsedBytes != 0 {
		t.Fatal("record keeps the old usage")
	}
	r.action(id, map[string]any{"type": "note", "note": "  pays late  "})
	if v, _ := r.st.Service(context.Background(), id); v.Note != "pays late" {
		t.Fatal(v.Note)
	}
	r.refused(owner, "POST", fmt.Sprintf("/api/services/%d/action", id), map[string]any{"type": "note", "note": strings.Repeat("x", 501)}, 400, "invalid")

	f.Online("acct_two", r.now, "9.9.9.9")
	r.action(id, map[string]any{"type": "device_limit", "limit": 2})
	if f.Users()["acct_two"].DeviceLimit != 2 {
		t.Fatal("the limit is not on the panel")
	}
	if v, _ := r.st.Service(context.Background(), id); v.DeviceLimit == nil || *v.DeviceLimit != 2 {
		t.Fatal("the limit is not remembered")
	}
	r.action(id, map[string]any{"type": "clear_ips"})
	if ips, _ := f.ConnectedIPs(context.Background(), "acct_two"); len(ips) != 0 {
		t.Fatal(ips)
	}
	old := f.Users()["acct_two"].SubURL
	res := r.action(id, map[string]any{"type": "revoke_sub"})
	if f.Users()["acct_two"].SubURL == old || resultOf(res)["ok"] != true {
		t.Fatal("the link did not change")
	}
	detail := r.ok(owner, "GET", fmt.Sprintf("/api/services/%d", id), nil)
	if detail["sub_url"] == old || detail["revoked_at"] == nil {
		t.Fatalf("%v", detail)
	}
	// a panel software without the tools answers «unsupported» instead of pretending
	r.plain[pid] = true
	for _, body := range []map[string]any{{"type": "revoke_sub"}, {"type": "clear_ips"}, {"type": "device_limit", "limit": 1}} {
		if res := resultOf(r.action(id, body)); res["code"] != "unsupported" || res["ok"] != false {
			t.Fatalf("%v: %v", body, res)
		}
	}
	if lines := r.auditActions(fmt.Sprintf("service:%d", id)); len(lines) != 5 {
		t.Fatalf("a refused action must leave no audit line: %v", lines)
	}
}

func TestDeleteRemovesOurRecordAndOnlyTouchesThePanelWhenAsked(t *testing.T) {
	r := setup(t)
	_, f, m := r.seedMix()
	r.action(m["a1"].ID, map[string]any{"type": "delete"})
	if _, ok := f.Users()["acct_one"]; !ok {
		t.Fatal("the account was deleted on the panel without being asked")
	}
	r.action(m["a2"].ID, map[string]any{"type": "delete", "on_panel": true})
	if _, ok := f.Users()["acct_two"]; ok {
		t.Fatal("the account is still on the panel")
	}
	if got := len(names(r.list(""))); got != 5 {
		t.Fatalf("%d left", got)
	}
	if res := resultOf(r.action(m["a2"].ID, map[string]any{"type": "enable"})); res["code"] != "gone" {
		t.Fatal(res)
	}
	// a deleted-on-panel account is not an error the second time
	r.action(m["a3"].ID, map[string]any{"type": "delete", "on_panel": true})
	f.Fail(nil)
}

func TestMessageGoesToTheCustomerEscapedAndRenewGivesThePlan(t *testing.T) {
	r := setup(t)
	_, f, m := r.seedMix()
	r.action(m["a1"].ID, map[string]any{"type": "message", "text": "سلام <b>x</b> & دوست"})
	if got := r.said.to(5001); len(got) != 1 || got[0] != "سلام &lt;b&gt;x&lt;/b&gt; &amp; دوست" {
		t.Fatalf("%q", got)
	}
	r.refused(owner, "POST", fmt.Sprintf("/api/services/%d/action", m["a1"].ID), map[string]any{"type": "message", "text": "  "}, 400, "invalid")

	r.ok(owner, "POST", "/api/categories", map[string]any{"title": "ماهانه", "visible": true})
	pr := r.ok(owner, "POST", "/api/products", product(map[string]any{"volume_gb": 20, "days": 30}))["product"].(map[string]any)
	res := resultOf(r.action(m["a4"].ID, map[string]any{"type": "renew", "product_id": int(pr["id"].(float64)), "key": "key-renew-0001"}))
	if res["ok"] != true {
		t.Fatal(res)
	}
	acct := f.Users()["acct_four"]
	if acct.DataLimit != 20*gb || acct.UsedData != 0 || acct.Status != panel.StatusActive || !acct.ExpiresAt.Equal(r.now.AddDate(0, 0, 30)) {
		t.Fatalf("%+v", acct)
	}
	v, _ := r.st.Service(context.Background(), m["a4"].ID)
	if v.Status != "active" || v.VolumeBytes != 20*gb || v.UsedBytes != 0 {
		t.Fatalf("%+v", v)
	}
	if again := resultOf(r.action(m["a4"].ID, map[string]any{"type": "renew", "product_id": int(pr["id"].(float64)), "key": "key-renew-0001"})); again["code"] != "unchanged" {
		t.Fatal("renewed twice for one key")
	}
}

func (r *rig) auditActions(target string) []string {
	var out []string
	for _, e := range r.ok(owner, "GET", "/api/audit", nil)["items"].([]any) {
		m := e.(map[string]any)
		if m["target"] == target {
			out = append(out, m["action"].(string))
		}
	}
	return out
}

func TestEveryMutationIsAuditedWithWhoAndWhatAndNoSecret(t *testing.T) {
	r := setup(t)
	_, _, m := r.seedMix()
	id := m["a1"].ID
	r.action(id, map[string]any{"type": "disable"})
	r.action(id, map[string]any{"type": "enable"})
	r.action(id, map[string]any{"type": "add_gb", "gb": 1, "key": "key-audit-001"})
	r.action(id, map[string]any{"type": "add_gb", "gb": 1, "key": "key-audit-001"}) // a retry is not a second change
	r.action(id, map[string]any{"type": "note", "note": "n"})
	got := r.auditActions(fmt.Sprintf("service:%d", id))
	want := []string{"service.note", "service.add_gb", "service.enable", "service.disable"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("audit %v, want %v", got, want)
	}
	var first map[string]any
	for _, e := range r.ok(owner, "GET", "/api/audit", nil)["items"].([]any) {
		if e.(map[string]any)["action"] == "service.add_gb" {
			first = e.(map[string]any)
		}
	}
	d, _ := json.Marshal(first)
	if first["actor"] != float64(owner) || !strings.Contains(string(d), `"gb":1`) || strings.Contains(string(d), "fake.example") {
		t.Fatalf("%s", d)
	}
	// the customer's history shows their service's lines
	hist, err := r.st.AuditFor(context.Background(), 0, 5001, 50)
	if err != nil || len(hist) != 4 {
		t.Fatalf("%d lines, %v", len(hist), err)
	}
}

func TestAnAdminWithoutTheUsersPermissionCannotRunAnythingHere(t *testing.T) {
	r := setup(t)
	_, _, m := r.seedMix()
	r.addAdmin(8, admin.Perms{Payments: true})
	r.refused(8, "POST", fmt.Sprintf("/api/services/%d/action", m["a1"].ID), map[string]any{"type": "disable"}, 403, "forbidden")
	r.refused(8, "POST", "/api/services/bulk", map[string]any{"ids": []int64{m["a1"].ID}, "action": map[string]any{"type": "disable"}}, 403, "forbidden")
	r.refused(8, "GET", "/api/services/export", nil, 403, "forbidden")
	if st := mustService(t, r, m["a1"].ID).Status; st != "active" {
		t.Fatal(st)
	}
}

func mustService(t *testing.T, r *rig, id int64) store.Service {
	t.Helper()
	v, err := r.st.Service(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// Support sees what the customer gets: without a domain, the configs.
func TestAServiceWithoutADomainShowsItsConfigs(t *testing.T) {
	r := setup(t)
	pid, f := r.addPanel(panel.KindMarzban)
	f.SubBase, f.Links = "http://203.0.113.9/sub/", []string{"vless://id@h.example.com:443#a"}
	v := r.seedSvc(pid, f, "acct_ip", svcOpt{})
	// the link was stored by IP long ago
	if err := r.st.RecordRevoked(context.Background(), v.ID, "http://203.0.113.9/sub/acct_ip", r.now); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"", "?live=0"} {
		out := r.ok(owner, "GET", fmt.Sprintf("/api/services/%d%s", v.ID, q), nil)
		if out["sub_url"] != "" {
			t.Fatal(q, "the address by IP is shown:", out["sub_url"])
		}
		if n := len(out["configs"].([]any)); (q == "" && n != 1) || (q != "" && n != 0) {
			t.Fatal(q, out["configs"])
		}
	}
	code, _, body := r.do(owner, "GET", fmt.Sprintf("/api/services/%d/qr", v.ID), nil)
	if code != 200 || !strings.HasPrefix(body, "\x89PNG") {
		t.Fatal(code)
	}
}
