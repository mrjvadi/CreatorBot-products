package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/panel"
)

const reader = int64(50)

// readOnly is an admin with every permission who may change nothing.
func readOnly(r *rig) {
	p := admin.Full()
	p.ReadOnly = true
	r.addAdmin(reader, p)
}

func TestAReadOnlyAdminCannotChangeThroughAnyRoute(t *testing.T) {
	r := setup(t)
	readOnly(r)
	routes := r.h.Routes()
	if len(routes) < 60 {
		t.Fatal("routes not recorded", len(routes))
	}
	views := 0
	for _, route := range routes {
		method, path, ok := strings.Cut(route, " ")
		if !ok {
			t.Fatal("a route without a method would escape the rule:", route)
		}
		path = strings.ReplaceAll(path, "{id}", "1")
		code, out, raw := r.do(reader, method, path, map[string]any{})
		if method == http.MethodGet {
			views++
			if out["code"] == "read_only" {
				t.Error("a view was refused:", route, raw)
			}
			continue
		}
		if code != http.StatusForbidden || out["code"] != "read_only" {
			t.Errorf("%s: %d %s", route, code, raw)
		}
	}
	if views < 25 {
		t.Fatal("views", views)
	}
	r.ok(reader, "GET", "/api/users", nil)
	r.refused(reader, "GET", "/api/backup", nil, 403, "owner_only")
}

func TestOnlyAWritingManagerMakesAnAdminReadOnly(t *testing.T) {
	r := setup(t)
	r.addAdmin(2, admin.Perms{Stats: true})
	out := r.ok(owner, "PATCH", "/api/admins/2", map[string]any{"perms": map[string]any{"read_only": true}})
	p := out["admin"].(map[string]any)["perms"].(map[string]any)
	if p["read_only"] != true || p["stats"] != true {
		t.Fatal(p)
	}
	r.refused(owner, "PATCH", "/api/admins/1", map[string]any{"perms": map[string]any{"read_only": true}}, 400, "owner_fixed")
}

func TestBackupIsTheOwnersAlone(t *testing.T) {
	r := setup(t)
	r.addAdmin(2, admin.Full())
	for _, m := range []string{"GET /api/backup", "PUT /api/backup", "POST /api/backup/download"} {
		method, path, _ := strings.Cut(m, " ")
		r.refused(2, method, path, map[string]any{}, 403, "owner_only")
	}
	r.refused(owner, "POST", "/api/backup/download", nil, 409, "no_passphrase")
	r.refused(owner, "PUT", "/api/backup", map[string]any{"every_hours": 6, "passphrase": "short"}, 400, "")
	r.refused(owner, "PUT", "/api/backup", map[string]any{"every_hours": 6}, 400, "")
	out := r.ok(owner, "PUT", "/api/backup", map[string]any{"every_hours": 6, "passphrase": "a long passphrase"})
	if out["has_passphrase"] != true || out["every_hours"] != float64(6) {
		t.Fatal(out)
	}
	code, _, raw := r.do(owner, "POST", "/api/backup/download", nil)
	if code != 200 || !strings.HasPrefix(raw, "age-encryption.org/v1") {
		t.Fatal(code)
	}
	_, _, view := r.do(owner, "GET", "/api/backup", nil)
	if strings.Contains(view+r.logs.String(), "a long passphrase") {
		t.Fatal("the passphrase came back")
	}
}

// api calls the public API with a token.
func api(r *rig, h http.Handler, token, method, path, ip string, body any) (int, map[string]any) {
	r.t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("X-Forwarded-For", ip)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func token(r *rig, by int64, body map[string]any) (string, int64) {
	r.t.Helper()
	out := r.ok(by, "POST", "/api/tokens", body)
	return out["secret"].(string), int64(out["token"].(map[string]any)["id"].(float64))
}

func TestATokenIsShownOnceScopedExpiringAndRevocable(t *testing.T) {
	r := setup(t)
	h := r.h.PublicAPI()
	writer, _ := token(r, owner, map[string]any{"name": "site", "perms": []string{"users"}, "read_only": false, "days": 1})
	_, _, list := r.do(owner, "GET", "/api/tokens", nil)
	if strings.Contains(list, writer) || strings.Contains(list+r.logs.String(), writer[12:]) || !strings.Contains(list, "https://shop.example.com/api/v1") {
		t.Fatal(list)
	}
	code, out := api(r, h, writer, "GET", "/api/v1/users", "10.0.0.1", nil)
	if code != 200 || out["items"] == nil {
		t.Fatal(code, out)
	}
	if code, _ = api(r, h, writer, "GET", "/api/v1/orders", "10.0.0.1", nil); code != 403 {
		t.Fatal("outside its scope:", code)
	}
	for _, p := range []string{"/api/v1/admins", "/api/v1/tokens", "/api/v1/backup", "/api/v1/settings", "/api/admins", "/api/tokens", "/"} {
		if code, _ = api(r, h, writer, "GET", p, "10.0.0.1", nil); code != 404 {
			t.Error("reachable with a token:", p, code)
		}
	}
	// the panel itself does not take a token
	if code, _ = api(r, r.h, writer, "GET", "/api/users", "10.0.0.1", nil); code != 403 {
		t.Fatal("the panel took a token:", code)
	}
	list2 := r.ok(owner, "GET", "/api/tokens", nil)
	if list2["items"].([]any)[0].(map[string]any)["last_used_at"] == nil {
		t.Fatal("last use not recorded")
	}
	r.now = r.now.Add(25 * time.Hour)
	if code, _ = api(r, h, writer, "GET", "/api/v1/users", "10.0.0.2", nil); code != 401 {
		t.Fatal("an expired token works", code)
	}
	forever, id2 := token(r, owner, map[string]any{"name": "b", "perms": []string{"users"}})
	r.ok(owner, "DELETE", "/api/tokens/"+strconv.FormatInt(id2, 10), nil)
	if code, _ = api(r, h, forever, "GET", "/api/v1/users", "10.0.0.2", nil); code != 401 {
		t.Fatal("a revoked token works", code)
	}
}

func TestAReadOnlyTokenChangesNothingThroughAnyRoute(t *testing.T) {
	r := setup(t)
	h := r.h.PublicAPI()
	secret, _ := token(r, owner, map[string]any{"name": "r", "perms": []string{"users", "payments", "stats", "catalog", "panels", "settings"}, "read_only": true})
	out := r.ok(owner, "GET", "/api/tokens", nil)
	writes := 0
	for i, e := range out["endpoints"].([]any) {
		m := e.(map[string]any)
		method, path := m["method"].(string), "/api/v1"+strings.ReplaceAll(m["path"].(string), "{id}", "1")
		if method == http.MethodGet {
			continue
		}
		writes++
		code, body := api(r, h, secret, method, path, "10.1.0."+strconv.Itoa(i), map[string]any{})
		if code != 403 || body["code"] != "read_only" {
			t.Error(method, path, code, body)
		}
	}
	if writes < 4 {
		t.Fatal(writes)
	}
}

func TestATokenFollowsItsCreator(t *testing.T) {
	r := setup(t)
	h := r.h.PublicAPI()
	r.addAdmin(7, admin.Perms{Users: true, Admins: true})
	r.refused(7, "POST", "/api/tokens", map[string]any{"name": "x", "perms": []string{"payments"}}, 403, "cannot_grant")
	r.refused(owner, "POST", "/api/tokens", map[string]any{"name": "x", "perms": []string{"admins"}}, 403, "cannot_grant")
	secret, _ := token(r, 7, map[string]any{"name": "x", "perms": []string{"users"}})
	if _, err := r.st.ChangeAdmin(context.Background(), owner, 7, &admin.Perms{Admins: true}); err != nil {
		t.Fatal(err)
	}
	if code, _ := api(r, h, secret, "GET", "/api/v1/users", "10.0.0.1", nil); code != 403 {
		t.Fatal("kept what its creator lost", code)
	}
	if _, err := r.st.ChangeAdmin(context.Background(), owner, 7, nil); err != nil {
		t.Fatal(err)
	}
	if code, _ := api(r, h, secret, "GET", "/api/v1/users", "10.0.0.1", nil); code != 401 {
		t.Fatal("outlived its creator", code)
	}
}

func TestTheAPIIsRateLimitedPerTokenAndHarderForWrongOnes(t *testing.T) {
	r := setup(t)
	h := r.h.PublicAPI()
	secret, _ := token(r, owner, map[string]any{"name": "x", "perms": []string{"users"}})
	limited := 0
	for range 40 {
		if code, _ := api(r, h, secret, "GET", "/api/v1/users", "10.0.0.1", nil); code == 429 {
			limited++
		}
	}
	if limited != 10 {
		t.Fatal("per token: 30 then refused, got refusals:", limited)
	}
	wrong := "vpn_" + strings.Repeat("A", 43)
	codes := map[int]int{}
	for range 15 {
		code, _ := api(r, h, wrong, "GET", "/api/v1/users", "10.9.9.9", nil)
		codes[code]++
	}
	if codes[401] != 10 || codes[429] != 5 {
		t.Fatal(codes)
	}
}

func TestAChangeThroughATokenIsAuditedWithIt(t *testing.T) {
	r := setup(t)
	h := r.h.PublicAPI()
	ctx := context.Background()
	if _, _, err := r.st.EnsureUser(ctx, 900, ""); err != nil {
		t.Fatal(err)
	}
	secret, id := token(r, owner, map[string]any{"name": "x", "perms": []string{"users"}})
	if code, out := api(r, h, secret, "PUT", "/api/v1/users/900/blocked", "10.0.0.1", map[string]any{"blocked": true}); code != 200 {
		t.Fatal(code, out)
	}
	log, err := r.st.AuditLog(ctx, 5)
	if err != nil || log[0].Detail["token"] != float64(id) {
		t.Fatal(log, err)
	}
}

func TestTheReplacementAddressIsValidatedAndShownOnAServicesLink(t *testing.T) {
	r := setup(t)
	body := marzban("de-1")
	body["link_host"] = "https://cdn.example.net/x"
	r.refused(owner, "POST", "/api/panels", body, 400, "")
	body["link_host"] = "CDN.example.net"
	p := r.ok(owner, "POST", "/api/panels", body)["panel"].(map[string]any)
	if p["link_host"] != "cdn.example.net" || p["kind"] != panel.KindMarzban {
		t.Fatal(p)
	}
}

func TestTheAnnouncementNeedsTextAndAFutureEnd(t *testing.T) {
	r := setup(t)
	r.refused(owner, "PUT", "/api/announcement", map[string]any{"on": true, "text": " "}, 400, "")
	r.refused(owner, "PUT", "/api/announcement", map[string]any{"on": true, "text": "سلام", "until": r.now.Add(-time.Hour)}, 400, "")
	out := r.ok(owner, "PUT", "/api/announcement", map[string]any{"on": true, "text": "سلام", "until": r.now.Add(time.Hour)})
	if out["shown"] != true {
		t.Fatal(out)
	}
	r.refused(owner, "PUT", "/api/settings", map[string]any{"values": map[string]string{"announcement_text": "x"}}, 400, "")
}

func TestTheChecklistIsComputedFromWhatExists(t *testing.T) {
	r := setup(t)
	steps := func() map[string]any { return r.ok(owner, "GET", "/api/setup", nil)["steps"].(map[string]any) }
	for k, v := range steps() {
		if v != false {
			t.Error("done on an empty shop:", k)
		}
	}
	r.ok(owner, "PUT", "/api/settings", map[string]any{"values": map[string]string{"card_number": "6037000000000000"}})
	if s := steps(); s["payment"] != true || s["panel"] != false {
		t.Fatal(s)
	}
}

func TestMonitorNeedsStatsAndAlertsNeedUsers(t *testing.T) {
	r := setup(t)
	r.addAdmin(3, admin.Perms{Users: true})
	r.addAdmin(4, admin.Perms{Stats: true})
	r.refused(3, "GET", "/api/monitor", nil, 403, "")
	out := r.ok(4, "GET", "/api/monitor", nil)
	if out["panels"] == nil || out["alerts"] == nil {
		t.Fatal(out)
	}
}

func TestADiedBackupIsShownToTheOwner(t *testing.T) {
	r := setup(t)
	r.ok(owner, "PUT", "/api/backup", map[string]any{"every_hours": 6, "passphrase": "a long passphrase"})
	for i, want := range []string{"interrupted", "interrupted", "stopped"} {
		if ok, err := r.st.ClaimBackup(t.Context(), r.now.AddDate(0, 0, i*3), time.Minute); err != nil || !ok {
			t.Fatal(i, ok, err)
		}
		if got := r.ok(owner, "GET", "/api/backup", nil)["last_error"]; got != want {
			t.Fatal(i, got)
		}
	}
}
