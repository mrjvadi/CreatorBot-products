package xui_test

import (
	"errors"
	"log/slog"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
	"github.com/mrjvadi/products/vpn/internal/panel/xui"
)

func TestXUIKeepsToTheContract(t *testing.T) {
	srv := paneltest.NewXUI("admin", "hunter2-pass")
	gate := paneltest.NewGate(srv.Handler(), srv.IsLogin)
	ts := httptest.NewServer(gate)
	defer ts.Close()
	logs := &paneltest.SyncBuffer{}
	cfg := panel.Config{Kind: panel.KindXUI, BaseURL: ts.URL, Username: "admin", Password: "hunter2-pass",
		Inbounds: []string{"1"}, SubBaseURL: "https://sub.example/sub",
		Log: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	p, err := xui.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	bad := cfg
	bad.Password = "wrong-pass"
	badPanel, err := xui.New(bad)
	if err != nil {
		t.Fatal(err)
	}
	paneltest.Contract(t, paneltest.Fixture{Panel: p, BadAuth: badPanel, Gate: gate,
		Secrets: []string{"hunter2-pass", "wrong-pass", "-secret"}, Logs: logs, ReloginOn401: true, Use: srv.Use})
}

func TestXUIAnExpiredSessionLogsInOnceAndKeepsTheClientsID(t *testing.T) {
	srv := paneltest.NewXUI("a", "b")
	gate := paneltest.NewGate(srv.Handler(), srv.IsLogin)
	ts := httptest.NewServer(gate)
	defer ts.Close()
	p, _ := xui.New(panel.Config{Kind: panel.KindXUI, BaseURL: ts.URL, Username: "a", Password: "b", Inbounds: []string{"1"}})
	if _, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "bob_02"}); err != nil {
		t.Fatal(err)
	}
	gate.FailNext(404) // the panel hides its API from a request without a session
	limit := int64(1 << 30)
	if _, err := p.UpdateUser(t.Context(), "bob_02", panel.UpdateRequest{DataLimit: &limit}); err != nil {
		t.Fatal(err)
	}
	if gate.Logins() != 2 {
		t.Fatalf("logins = %d, want 2 (first use, then the expired session)", gate.Logins())
	}
	if len(srv.Updates) != 1 || srv.Updates[0]["id"] == "" || srv.Updates[0]["email"] != "bob_02" {
		t.Fatalf("update must send the same client: %v", srv.Updates)
	}
}

func TestXUIAnInboundIDMustBeANumberAndASaleNeedsOne(t *testing.T) {
	for _, in := range [][]string{{"x"}, {"0"}} {
		if _, err := xui.New(panel.Config{BaseURL: "http://127.0.0.1:1", Inbounds: in}); !errors.Is(err, panel.ErrRejected) {
			t.Errorf("inbounds %v accepted: %v", in, err)
		}
	}
	srv := paneltest.NewXUI("a", "b")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	p, err := xui.New(panel.Config{Kind: panel.KindXUI, BaseURL: ts.URL, Username: "a", Password: "b"})
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range []panel.CreateRequest{{Username: "bob_02"}, {Username: "bob_02", Inbounds: []string{"7"}}} {
		if _, err := p.CreateUser(t.Context(), req); !errors.Is(err, panel.ErrRejected) || srv.Client("bob_02") != nil {
			t.Errorf("%v: %v", req.Inbounds, err)
		}
	}
}

func severalInbounds(t *testing.T, srv *paneltest.XUI) *xui.Panel {
	t.Helper()
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	p, err := xui.New(panel.Config{Kind: panel.KindXUI, BaseURL: ts.URL, Username: "a", Password: "b", SubBaseURL: "https://sub.example/sub"})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

var three = panel.CreateRequest{Username: "bob_02", Inbounds: []string{"1", "2", "3"}}

func TestXUIOneClientJoinsSeveralInboundsAndLeavesAllOfThem(t *testing.T) {
	srv := paneltest.NewXUI("a", "b")
	srv.Modern, srv.Count = true, 3
	p := severalInbounds(t, srv)
	if _, err := p.CreateUser(t.Context(), three); err != nil || !slices.Equal(srv.Inbounds("bob_02"), []int{1, 2, 3}) {
		t.Fatalf("err %v, inbounds %v", err, srv.Inbounds("bob_02"))
	}
	users, err := p.ListUsers(t.Context())
	if err != nil || len(users) != 1 {
		t.Fatalf("one account listed once: %v %v", users, err)
	}
	srv.Detach("bob_02", 1) // an earlier try that stopped midway
	if _, err := p.CreateUser(t.Context(), three); !errors.Is(err, panel.ErrExists) || !slices.Equal(srv.Inbounds("bob_02"), []int{1, 2, 3}) {
		t.Fatalf("not completed: %v %v", err, srv.Inbounds("bob_02"))
	}
	if err := p.DeleteUser(t.Context(), "bob_02"); err != nil || srv.Client("bob_02") != nil {
		t.Fatalf("delete: %v", err)
	}
}

func TestXUIAnAccountThatJoinsOnlySomeInboundsIsRemoved(t *testing.T) {
	srv := paneltest.NewXUI("a", "b")
	srv.Modern, srv.Count, srv.Partial = true, 3, true
	p := severalInbounds(t, srv)
	if _, err := p.CreateUser(t.Context(), three); err == nil || errors.Is(err, panel.ErrExists) {
		t.Fatalf("a half-made account was accepted: %v", err)
	}
	if srv.Client("bob_02") != nil {
		t.Fatal("the half-made account stayed on the panel")
	}
}

func TestXUIAnOlderPanelRefusesSeveralInbounds(t *testing.T) {
	srv := paneltest.NewXUI("a", "b")
	srv.Count = 3
	p := severalInbounds(t, srv)
	inv, err := p.ListConfigs(t.Context())
	if err != nil || inv.Multi || len(inv.Configs) != 3 || inv.Configs[1].Security != "reality" || inv.Configs[1].Port != 444 {
		t.Fatalf("inventory %+v %v", inv, err)
	}
	if _, err := p.CreateUser(t.Context(), three); !errors.Is(err, panel.ErrRejected) || srv.Client("bob_02") != nil {
		t.Fatalf("err %v", err)
	}
	if _, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "bob_03", Inbounds: []string{"2"}}); err != nil ||
		!slices.Equal(srv.Inbounds("bob_03"), []int{2}) {
		t.Fatalf("one inbound: %v %v", err, srv.Inbounds("bob_03"))
	}
}

func newXUI(t *testing.T, srv *paneltest.XUI, cfg panel.Config) (*xui.Panel, *paneltest.Gate) {
	t.Helper()
	gate := paneltest.NewGate(srv.Handler(), srv.IsLogin)
	ts := httptest.NewServer(gate)
	t.Cleanup(ts.Close)
	cfg.Kind, cfg.BaseURL, cfg.Inbounds = panel.KindXUI, ts.URL, []string{"1"}
	p, err := xui.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return p, gate
}

func TestXUITokenModeSendsTheBearerAndNeverLogsIn(t *testing.T) {
	srv := paneltest.NewXUI("a", "b")
	srv.Token = "api-token-xyz"
	p, gate := newXUI(t, srv, panel.Config{Token: "api-token-xyz"})
	if err := p.Health(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "tok_01"}); err != nil {
		t.Fatal(err)
	}
	if gate.Logins() != 0 {
		t.Fatalf("a token needs no login, got %d", gate.Logins())
	}
	bad, _ := newXUI(t, srv, panel.Config{Token: "wrong-token"})
	if err := bad.Health(t.Context()); err == nil || strings.Contains(err.Error(), "wrong-token") {
		t.Fatalf("a wrong token must fail without echoing it: %v", err)
	}
}

func TestXUITokenWinsOverPasswordAndPasswordIsTheFallback(t *testing.T) {
	srv := paneltest.NewXUI("a", "b")
	srv.Token = "api-token-xyz"
	both, gate := newXUI(t, srv, panel.Config{Token: "api-token-xyz", Username: "a", Password: "wrong"})
	if err := both.Health(t.Context()); err != nil || gate.Logins() != 0 {
		t.Fatalf("token must be used when set: err=%v logins=%d", err, gate.Logins())
	}
	pw, gate := newXUI(t, srv, panel.Config{Username: "a", Password: "b"})
	if err := pw.Health(t.Context()); err != nil || gate.Logins() != 1 {
		t.Fatalf("password fallback: err=%v logins=%d", err, gate.Logins())
	}
}

func TestXUIWebBasePathIsSeparateFromTheHost(t *testing.T) {
	srv := paneltest.NewXUI("a", "b")
	srv.BasePath = "/SECRETPATH"
	for _, wbp := range []string{"/SECRETPATH/", "SECRETPATH", "/SECRETPATH"} {
		p, _ := newXUI(t, srv, panel.Config{Username: "a", Password: "b", WebBasePath: wbp})
		if err := p.Health(t.Context()); err != nil {
			t.Errorf("web base path %q: %v", wbp, err)
		}
	}
	p, _ := newXUI(t, srv, panel.Config{Username: "a", Password: "b"})
	if err := p.Health(t.Context()); err == nil {
		t.Fatal("without the web base path the panel must not answer")
	}
}

func TestXUINewerPanelUsesTheClientsRoutesAndObjectSettings(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  panel.Config
	}{{"token", panel.Config{Token: "tk"}}, {"password", panel.Config{Username: "a", Password: "b"}}} {
		t.Run(tc.name, func(t *testing.T) {
			srv := paneltest.NewXUI("a", "b")
			srv.Token, srv.Modern = "tk", true
			p, _ := newXUI(t, srv, tc.cfg)
			ctx := t.Context()
			if _, err := p.CreateUser(ctx, panel.CreateRequest{Username: "new_01"}); err != nil {
				t.Fatal(err)
			}
			if _, err := p.CreateUser(ctx, panel.CreateRequest{Username: "new_01"}); !errors.Is(err, panel.ErrExists) {
				t.Fatalf("duplicate: %v", err)
			}
			limit := int64(1 << 30)
			if u, err := p.UpdateUser(ctx, "new_01", panel.UpdateRequest{DataLimit: &limit}); err != nil || u.DataLimit != limit {
				t.Fatalf("update: %v %+v", err, u)
			}
			if err := p.DisableUser(ctx, "new_01"); err != nil {
				t.Fatal(err)
			}
			if u, _ := p.GetUser(ctx, "new_01"); u.Status != panel.StatusDisabled {
				t.Fatalf("status %v", u.Status)
			}
			if err := p.DeleteUser(ctx, "new_01"); err != nil {
				t.Fatal(err)
			}
			if _, err := p.GetUser(ctx, "new_01"); !errors.Is(err, panel.ErrNotFound) {
				t.Fatalf("deleted user still there: %v", err)
			}
		})
	}
}

func TestXUIProbeNamesTheExactCause(t *testing.T) {
	ctx := t.Context()
	srv := paneltest.NewXUI("a", "b")
	srv.Token, srv.BasePath = "tk", "/SECRETPATH"
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	tls := httptest.NewTLSServer(srv.Handler())
	defer tls.Close()
	empty := paneltest.NewXUI("a", "b")
	empty.NoInbounds = true
	es := httptest.NewServer(empty.Handler())
	defer es.Close()
	closed := httptest.NewServer(srv.Handler())
	closedURL := closed.URL
	closed.Close()

	cases := []struct {
		name string
		cfg  panel.Config
		want string
	}{
		{"token ok", panel.Config{BaseURL: ts.URL, WebBasePath: "/SECRETPATH", Token: "tk"}, xui.CodeOK},
		{"password ok", panel.Config{BaseURL: ts.URL, WebBasePath: "/SECRETPATH", Username: "a", Password: "b"}, xui.CodeOK},
		{"path inside the address", panel.Config{BaseURL: ts.URL + "/SECRETPATH/", Token: "tk"}, xui.CodeOK},
		{"wrong path, token", panel.Config{BaseURL: ts.URL, WebBasePath: "/nope", Token: "tk"}, xui.CodeBadPath},
		{"wrong path, password", panel.Config{BaseURL: ts.URL, Username: "a", Password: "b"}, xui.CodeBadPath},
		{"wrong token", panel.Config{BaseURL: ts.URL, WebBasePath: "/SECRETPATH", Token: "bad"}, xui.CodeAuth},
		{"wrong password", panel.Config{BaseURL: ts.URL, WebBasePath: "/SECRETPATH", Username: "a", Password: "x"}, xui.CodeAuth},
		{"self-signed tls refused", panel.Config{BaseURL: tls.URL, WebBasePath: "/SECRETPATH", Token: "tk"}, xui.CodeTLS},
		{"self-signed tls accepted", panel.Config{BaseURL: tls.URL, WebBasePath: "/SECRETPATH", Token: "tk", InsecureTLS: true}, xui.CodeOK},
		{"https on a plain port", panel.Config{BaseURL: "https" + strings.TrimPrefix(ts.URL, "http"), WebBasePath: "/SECRETPATH", Token: "tk"}, xui.CodeTLS},
		{"nothing listens", panel.Config{BaseURL: closedURL, Token: "tk"}, xui.CodeBadAddress},
		{"not a url", panel.Config{BaseURL: "panel.example.com", Token: "tk"}, xui.CodeBadAddress},
		{"no inbound", panel.Config{BaseURL: es.URL, Token: ""}, xui.CodeNoInbounds},
	}
	empty.Token = ""
	for _, c := range cases {
		if c.name == "no inbound" {
			c.cfg.Username, c.cfg.Password = "a", "b"
		}
		d := xui.Probe(ctx, c.cfg)
		if d.Code != c.want {
			t.Errorf("%s: code %q, want %q", c.name, d.Code, c.want)
		}
	}
	d := xui.Probe(ctx, panel.Config{BaseURL: ts.URL, WebBasePath: "/SECRETPATH", Token: "tk"})
	if len(d.Inbounds) != 1 || d.Inbounds[0].ID != 1 || d.Inbounds[0].Protocol != "vless" || d.Inbounds[0].Port != 443 {
		t.Fatalf("inbounds: %+v", d.Inbounds)
	}
}
