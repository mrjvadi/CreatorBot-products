package web_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
)

func (r *rig) audit() string {
	r.t.Helper()
	b, _ := json.Marshal(r.ok(owner, "GET", "/api/audit", nil))
	return string(b)
}

// secrets are the values that must never leave the server (V7).
var secrets = []string{"Sup3r-Secret-pw", "tok-123456", "ADMINPATH-secret"}

// everything the server ever said or wrote: every reply, the audit log, the log lines.
func (r *rig) assertNoSecretAnywhere(replies ...string) {
	r.t.Helper()
	audit, _ := json.Marshal(r.ok(owner, "GET", "/api/audit", nil))
	panels, _ := json.Marshal(r.ok(owner, "GET", "/api/panels", nil))
	all := append([]string{string(audit), string(panels), r.logs.String()}, replies...)
	for _, s := range secrets {
		for i, text := range all {
			if strings.Contains(text, s) {
				r.t.Errorf("the secret %q appears in output #%d: %.200s", s, i, text)
			}
		}
	}
}

// V7: write-only secrets.
func TestPanelSecretsAreWriteOnlyInEveryReplyTheAuditAndTheLog(t *testing.T) {
	r := setup(t)
	body := marzban("de-1")
	body["token"] = "tok-123456"
	_, _, created := r.do(owner, "POST", "/api/panels", body)
	hid := map[string]any{"name": "hid", "kind": "hiddify", "base_url": "https://h.example.com/ADMINPATH-secret/",
		"token": "tok-123456", "enabled": true}
	_, _, created2 := r.do(owner, "POST", "/api/panels", hid)
	pw := "Sup3r-Secret-pw"
	_, _, updated := r.do(owner, "PUT", "/api/panels/1", map[string]any{"name": "de-1b", "password": pw, "inbounds": []string{"vless"}, "enabled": true})
	// the failing paths too: a refused body must not echo what was sent
	_, _, refused := r.do(owner, "POST", "/api/panels", map[string]any{"name": "x", "kind": "marzban", "base_url": "ftp://" + pw, "password": pw})
	r.assertNoSecretAnywhere(created, created2, updated, refused)

	p := r.ok(owner, "GET", "/api/panels", nil)["items"].([]any)[0].(map[string]any)
	if p["host"] != "de1.example.com:8443" || p["has_credentials"] != true {
		t.Fatalf("%v", p)
	}
	for _, forbidden := range []string{"password", "token", "username", "base_url", "config"} {
		if _, has := p[forbidden]; has {
			t.Errorf("the panel view has a %q field", forbidden)
		}
	}
	hp := r.ok(owner, "GET", "/api/panels", nil)["items"].([]any)[1].(map[string]any)
	if hp["host"] != "h.example.com" {
		t.Fatalf("the secret proxy path leaked into the host: %v", hp["host"])
	}
}

func TestAPanelIsValidatedLikeItsDriverWillReadItInPersian(t *testing.T) {
	r := setup(t)
	cases := []struct {
		name  string
		patch map[string]any
		field string
	}{
		{"unknown kind", map[string]any{"kind": "v2board"}, "kind"},
		{"no name", map[string]any{"name": "  "}, "name"},
		{"bad address", map[string]any{"base_url": "de1.example.com"}, "base_url"},
		{"no credentials", map[string]any{"username": "", "password": ""}, "username"},
		{"bad subscription address", map[string]any{"sub_base_url": "javascript:alert(1)"}, "sub_base_url"},
		{"manual with an address", map[string]any{"kind": "manual"}, "base_url"},
	}
	for _, c := range cases {
		body := marzban("de-1")
		for k, v := range c.patch {
			body[k] = v
		}
		out := r.refused(owner, "POST", "/api/panels", body, 400, "invalid")
		if out["field"] != c.field || out["error"] == "" {
			t.Errorf("%s: %v", c.name, out)
		}
	}
	// hiddify wants a key, xui wants a login
	r.refused(owner, "POST", "/api/panels", map[string]any{"name": "h", "kind": "hiddify", "base_url": "https://h.example.com/p"}, 400, "invalid")
	r.refused(owner, "POST", "/api/panels", map[string]any{"name": "x", "kind": "xui", "base_url": "https://x.example.com", "inbounds": []string{"1"}}, 400, "invalid")
	if ps := r.ok(owner, "GET", "/api/panels", nil)["items"].([]any); len(ps) != 0 {
		t.Fatalf("a refused panel was stored: %v", ps)
	}
	// the duplicate name
	r.ok(owner, "POST", "/api/panels", marzban("de-1"))
	r.refused(owner, "POST", "/api/panels", marzban("de-1"), 409, "conflict")
}

func TestAnUpdateWithoutSecretsKeepsTheStoredOnesAndOneWithThemReplacesOnlyThose(t *testing.T) {
	r := setup(t)
	r.ok(owner, "POST", "/api/panels", marzban("de-1"))
	r.ok(owner, "PUT", "/api/panels/1", map[string]any{"name": "de-1b", "inbounds": []string{"vless", "trojan"}, "enabled": false})
	cfg, err := r.st.PanelConfig(context.Background(), 1)
	// an edit of the panel leaves what it sells to the configs page
	if err != nil || cfg.Password != "Sup3r-Secret-pw" || cfg.Username != "admin" || slices.Contains(cfg.Inbounds, "trojan") {
		t.Fatalf("%v %v", cfg, err)
	}
	r.ok(owner, "PUT", "/api/panels/1", map[string]any{"name": "de-1b", "username": "root", "inbounds": []string{"vless"}, "enabled": true})
	cfg, _ = r.st.PanelConfig(context.Background(), 1)
	if cfg.Username != "root" || cfg.Password != "Sup3r-Secret-pw" {
		t.Fatalf("%v", cfg)
	}
	// clearing a required credential is refused: the result would not work
	empty := ""
	r.refused(owner, "PUT", "/api/panels/1", map[string]any{"name": "de-1b", "username": empty, "password": empty, "inbounds": []string{"vless"}}, 400, "invalid")
	r.refused(owner, "PUT", "/api/panels/99", map[string]any{"name": "x"}, 404, "not_found")
}

func TestManualStockIsPastedOnePerLineAndCountedWithoutShowingTheConfigs(t *testing.T) {
	r := setup(t)
	r.ok(owner, "POST", "/api/panels", map[string]any{"name": "stock", "kind": "manual", "enabled": true})
	out := r.ok(owner, "POST", "/api/panels/1/stock", map[string]any{"text": "vless://aaa-111@h:443\r\nvless://bbb-222@h:443\n\nvless://aaa-111@h:443\n"})
	if out["added"].(float64) != 2 || out["duplicates"].(float64) != 1 || out["skipped"].(float64) != 2 {
		t.Fatal(out)
	}
	_, _, raw := r.do(owner, "GET", "/api/panels", nil)
	p := r.ok(owner, "GET", "/api/panels", nil)["items"].([]any)[0].(map[string]any)
	stock := p["stock"].(map[string]any)
	if stock["free"].(float64) != 2 || stock["held"].(float64) != 0 || p["has_credentials"] != false {
		t.Fatal(p)
	}
	if strings.Contains(raw, "aaa-111") {
		t.Fatal("a stock config is shown in the panel list")
	}
	r.ok(owner, "POST", "/api/panels", marzban("remote"))
	r.refused(owner, "POST", "/api/panels/2/stock", map[string]any{"text": "vless://x"}, 400, "invalid")
	r.refused(owner, "POST", "/api/panels/99/stock", map[string]any{"text": "vless://x"}, 404, "not_found")
}

func TestAPermissionsOfAnotherAdminDecideWhoMayTouchPanels(t *testing.T) {
	r := setup(t)
	r.addAdmin(2, admin.Perms{Catalog: true})
	r.refused(2, "GET", "/api/panels", nil, 403, "forbidden")
	r.ok(2, "GET", "/api/locations", nil)
	r.addAdmin(3, admin.Perms{Panels: true})
	r.ok(3, "POST", "/api/panels", marzban("de-1"))
	r.refused(3, "GET", "/api/locations", nil, 403, "forbidden")
}

// xuiFake is a 3x-ui behind a secret web path with an API token.
func xuiFake(t *testing.T) (*paneltest.XUI, string) {
	t.Helper()
	srv := paneltest.NewXUI("adm", "pw-9876")
	srv.Token, srv.BasePath = "xui-token-ABCDEF", "/WEBPATH-secret"
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts.URL
}

func connect(r *rig, body map[string]any) map[string]any {
	r.t.Helper()
	return r.ok(owner, "POST", "/api/panels/test", body)
}

func TestTestConnectionNamesTheExactCauseInPersianAndListsInbounds(t *testing.T) {
	r := setup(t)
	_, url := xuiFake(t)
	closed := httptest.NewServer(nil)
	closedURL := closed.URL
	closed.Close()
	tlsSrv := httptest.NewTLSServer(http.NotFoundHandler())
	defer tlsSrv.Close()
	base := func(over map[string]any) map[string]any {
		b := map[string]any{"kind": "xui", "base_url": url, "web_base_path": "/WEBPATH-secret/", "token": "xui-token-ABCDEF"}
		for k, v := range over {
			b[k] = v
		}
		return b
	}
	cases := []struct {
		name string
		body map[string]any
		want string
	}{
		{"ok with a token", base(nil), "ok"},
		{"ok with a password", base(map[string]any{"token": "", "username": "adm", "password": "pw-9876"}), "ok"},
		{"wrong path", base(map[string]any{"web_base_path": "/nope"}), "bad_path"},
		{"missing path", base(map[string]any{"web_base_path": ""}), "bad_path"},
		{"wrong token", base(map[string]any{"token": "bad-token"}), "auth"},
		{"wrong password", base(map[string]any{"token": "", "username": "adm", "password": "x"}), "auth"},
		{"nothing typed", base(map[string]any{"token": ""}), "no_credentials"},
		{"closed port", base(map[string]any{"base_url": closedURL}), "bad_address"},
		{"not a url", base(map[string]any{"base_url": "panel.example.com"}), "bad_address"},
		{"bad certificate", base(map[string]any{"base_url": tlsSrv.URL}), "tls"},
	}
	for _, c := range cases {
		out := connect(r, c.body)
		if out["code"] != c.want || out["message"] == "" || out["inbounds"] == nil {
			t.Errorf("%s: %v, want code %s", c.name, out, c.want)
		}
	}
	ok := connect(r, base(nil))
	in := ok["inbounds"].([]any)[0].(map[string]any)
	if in["id"].(float64) != 1 || in["protocol"] != "vless" {
		t.Fatalf("%v", ok)
	}
	// the subscription address the panel reports comes with the answer
	if ok["sub_state"] != "unknown" || ok["sub_url"] != nil {
		t.Fatalf("a panel without the route: %v", ok)
	}
	with, _ := xuiFake(t)
	with.Sub = paneltest.XUISub{Settings: true, Enable: true}
	withSrv := httptest.NewServer(with.Handler())
	t.Cleanup(withSrv.Close)
	got := connect(r, base(map[string]any{"base_url": withSrv.URL}))
	if got["sub_state"] != "ok" || got["sub_url"] != withSrv.URL+"/sub" {
		t.Fatalf("%v", got)
	}
	// a panel with no inbound
	empty := paneltest.NewXUI("a", "b")
	empty.NoInbounds = true
	es := httptest.NewServer(empty.Handler())
	defer es.Close()
	if out := connect(r, map[string]any{"kind": "xui", "base_url": es.URL, "username": "a", "password": "b"}); out["code"] != "no_inbounds" {
		t.Fatalf("%v", out)
	}
	r.assertNoSecretAnywhere()
}

func TestTestConnectionUsesTheSavedSecretsAndTheTypedOnesOverThem(t *testing.T) {
	r := setup(t)
	_, url := xuiFake(t)
	saved := r.ok(owner, "POST", "/api/panels", map[string]any{"name": "x", "kind": "xui", "base_url": url, "web_base_path": "/WEBPATH-secret",
		"token": "xui-token-ABCDEF", "inbounds": []string{"1"}, "enabled": true})["panel"].(map[string]any)
	id := saved["id"]
	if out := connect(r, map[string]any{"panel_id": id}); out["code"] != "ok" {
		t.Fatalf("saved secrets not used: %v", out)
	}
	if out := connect(r, map[string]any{"panel_id": id, "token": "wrong"}); out["code"] != "auth" {
		t.Fatalf("typed token must win: %v", out)
	}
	if out := connect(r, map[string]any{"panel_id": id, "web_base_path": "/other"}); out["code"] != "bad_path" {
		t.Fatalf("typed path must win: %v", out)
	}
	r.refused(owner, "POST", "/api/panels/test", map[string]any{"panel_id": 99}, 404, "not_found")
}

func TestTheTokenAndWebPathAreWriteOnlyAndStoredSealed(t *testing.T) {
	r := setup(t)
	_, url := xuiFake(t)
	_, _, created := r.do(owner, "POST", "/api/panels", map[string]any{"name": "x", "kind": "xui", "base_url": url,
		"web_base_path": "/WEBPATH-secret", "token": "xui-token-ABCDEF", "inbounds": []string{"1"}, "sub_base_url": "https://sub.example:2096/sub", "insecure_tls": true, "enabled": true})
	_, _, tested := r.do(owner, "POST", "/api/panels/test", map[string]any{"kind": "xui", "base_url": url, "web_base_path": "/WEBPATH-secret", "token": "xui-token-ABCDEF"})
	_, _, listed := r.do(owner, "GET", "/api/panels", nil)
	for name, text := range map[string]string{"create": created, "test": tested, "list": listed, "audit": r.audit(), "log": r.logs.String()} {
		for _, s := range []string{"xui-token-ABCDEF", "WEBPATH-secret"} {
			if strings.Contains(text, s) {
				t.Errorf("%q leaked into the %s: %.200s", s, name, text)
			}
		}
	}
	cfg, err := r.st.PanelConfig(context.Background(), 1)
	if err != nil || cfg.Token != "xui-token-ABCDEF" || cfg.WebBasePath != "/WEBPATH-secret" || cfg.SubBaseURL != "https://sub.example:2096/sub" || !cfg.InsecureTLS {
		t.Fatalf("%v %v", cfg, err)
	}
	// an update without them keeps them; a token alone is enough for 3x-ui
	r.ok(owner, "PUT", "/api/panels/1", map[string]any{"name": "x2", "inbounds": []string{"1"}, "enabled": true, "insecure_tls": true, "sub_base_url": "https://sub.example:2096/sub"})
	cfg, _ = r.st.PanelConfig(context.Background(), 1)
	if cfg.Token != "xui-token-ABCDEF" || cfg.WebBasePath != "/WEBPATH-secret" {
		t.Fatalf("an update dropped the stored secrets: %v", cfg)
	}
	r.refused(owner, "POST", "/api/panels", map[string]any{"name": "y", "kind": "xui", "base_url": url, "web_base_path": "https://evil/x", "token": "t", "inbounds": []string{"1"}}, 400, "invalid")
}

func TestTestConnectionIsAdminOnlyAndAudited(t *testing.T) {
	r := setup(t)
	r.addAdmin(2, admin.Perms{Catalog: true})
	r.refused(2, "POST", "/api/panels/test", map[string]any{"kind": "xui", "base_url": "http://127.0.0.1:1"}, 403, "forbidden")
	connect(r, map[string]any{"kind": "xui", "base_url": "http://127.0.0.1:1", "token": "t"})
	if !strings.Contains(r.audit(), "panel.test") {
		t.Fatal("the test was not audited")
	}
}
