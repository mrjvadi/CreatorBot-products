package xui_test

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
	"github.com/mrjvadi/products/vpn/internal/panel/xui"
)

var twoLinks = []string{"vless://id@host:443?type=tcp#a", "trojan://pw@host:8443#b"}

func subPanel(t *testing.T, sub paneltest.XUISub, cfg panel.Config) (*paneltest.XUI, *xui.Panel, string) {
	t.Helper()
	srv := paneltest.NewXUI("a", "b")
	srv.Sub = sub
	srv.Token = cfg.Token
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	cfg.Kind, cfg.BaseURL, cfg.Inbounds = panel.KindXUI, ts.URL, []string{"1"}
	if cfg.Token == "" {
		cfg.Username, cfg.Password = "a", "b"
	}
	p, err := xui.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return srv, p, ts.URL
}

func create(t *testing.T, p *xui.Panel) *panel.User {
	t.Helper()
	u, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "carol_01"})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func subID(srv *paneltest.XUI) string {
	id, _ := srv.Client("carol_01")["subId"].(string)
	return id
}

func TestTheAddressTheOwnerTypedWinsAndThePanelIsNotAsked(t *testing.T) {
	srv, p, _ := subPanel(t, paneltest.XUISub{Settings: true, Enable: true, Links: twoLinks},
		panel.Config{SubBaseURL: "https://typed.example/s/"})
	u := create(t, p)
	if u.SubURL != "https://typed.example/s/"+subID(srv) || len(u.Links) != 0 || srv.Asked() != 0 {
		t.Fatal(u.SubURL, u.Links, srv.Asked())
	}
}

func TestWithoutATypedAddressThePanelsOwnIsUsedAndRemembered(t *testing.T) {
	for name, c := range map[string]struct {
		sub   paneltest.XUISub
		token string
	}{
		"token":       {sub: paneltest.XUISub{Settings: true, Enable: true}, token: "tok-1"},
		"session":     {sub: paneltest.XUISub{Settings: true, Enable: true}},
		"older route": {sub: paneltest.XUISub{OldRoute: true, Enable: true}},
	} {
		srv, p, url := subPanel(t, c.sub, panel.Config{Token: c.token})
		u := create(t, p)
		if u.SubURL != url+"/sub/"+subID(srv) || len(u.Links) != 0 {
			t.Fatal(name, u.SubURL)
		}
		list, err := p.ListUsers(t.Context())
		if err != nil || list[0].SubURL != u.SubURL || srv.Asked() != 1 {
			t.Fatal(name, err, list, srv.Asked())
		}
	}
}

func TestASubscriptionThatIsOffGivesTheShareLinks(t *testing.T) {
	for _, asText := range []bool{false, true} {
		links := append([]string{"not a link", "<b>"}, twoLinks...)
		_, p, _ := subPanel(t, paneltest.XUISub{Settings: true, Enable: false, Links: links, LinksText: asText}, panel.Config{})
		u := create(t, p)
		if u.SubURL != "" || !slices.Equal(u.Links, twoLinks) {
			t.Fatal(asText, u.SubURL, u.Links)
		}
		if _, state := p.SubscriptionAddress(t.Context()); state != panel.SubOff {
			t.Fatal(state)
		}
	}
}

// Neither route (404), or a token that may not (403): the sale still works.
func TestAPanelThatCannotSayNeverFailsASale(t *testing.T) {
	for name, sub := range map[string]paneltest.XUISub{"missing": {}, "forbidden": {Forbidden: true}} {
		for _, token := range []string{"", "tok-2"} {
			_, p, _ := subPanel(t, sub, panel.Config{Token: token})
			u := create(t, p)
			if u.SubURL != "" || len(u.Links) != 0 {
				t.Fatal(name, token, u.SubURL, u.Links)
			}
			if _, state := p.SubscriptionAddress(t.Context()); state != panel.SubUnknown {
				t.Fatal(name, state)
			}
		}
	}
}

func TestAnAddressCustomersCouldNotUseIsRefused(t *testing.T) {
	for _, bad := range []string{"ftp://x.example/sub/", "/sub/", "https://", "https://u:p@x.example/sub/",
		"https://x.example/sub/?a=1", "https://x.example/a b/", "http://" + strings.Repeat("a", 1000) + ".example/"} {
		_, p, _ := subPanel(t, paneltest.XUISub{Settings: true, Enable: true, URI: bad}, panel.Config{})
		if u := create(t, p); u.SubURL != "" {
			t.Error("shown:", bad, u.SubURL)
		}
	}
}

func TestTheConnectionTestReportsTheSubscriptionAddress(t *testing.T) {
	for want, sub := range map[panel.SubState]paneltest.XUISub{
		panel.SubOK: {Settings: true, Enable: true}, panel.SubOff: {Settings: true}, panel.SubUnknown: {},
	} {
		_, _, url := subPanel(t, sub, panel.Config{})
		d := xui.Probe(t.Context(), panel.Config{Kind: panel.KindXUI, BaseURL: url, Username: "a", Password: "b"})
		if d.Code != xui.CodeOK || d.SubState != want || (want == panel.SubOK) != (d.SubURL == url+"/sub") {
			t.Fatal(want, d)
		}
	}
}

// Missing routes must not look like an expired session: one login is enough.
func TestAPanelWithoutTheRoutesIsNotLoggedIntoAgain(t *testing.T) {
	srv := paneltest.NewXUI("a", "b")
	gate := paneltest.NewGate(srv.Handler(), srv.IsLogin)
	ts := httptest.NewServer(gate)
	defer ts.Close()
	p, _ := xui.New(panel.Config{Kind: panel.KindXUI, BaseURL: ts.URL, Username: "a", Password: "b", Inbounds: []string{"1"}})
	create(t, p)
	if _, err := p.GetUser(t.Context(), "carol_01"); err != nil {
		t.Fatal(err)
	}
	if gate.Logins() != 1 {
		t.Fatal("logins:", gate.Logins())
	}
}

// An address by IP is no domain: the driver brings the configs along.
func TestAnAddressByIPComesWithTheShareLinks(t *testing.T) {
	_, p, _ := subPanel(t, paneltest.XUISub{Settings: true, Enable: true, Links: twoLinks},
		panel.Config{SubBaseURL: "http://203.0.113.9:2096/sub/"})
	u := create(t, p)
	if !strings.HasPrefix(u.SubURL, "http://203.0.113.9:2096/sub/") || !slices.Equal(u.Links, twoLinks) {
		t.Fatal(u.SubURL, u.Links)
	}
}

func TestWhetherThePanelGivesConfigs(t *testing.T) {
	for _, c := range []struct {
		sub  paneltest.XUISub
		want bool
	}{{paneltest.XUISub{Links: twoLinks}, true}, {paneltest.XUISub{}, false}, {paneltest.XUISub{Forbidden: true}, false}} {
		_, p, _ := subPanel(t, c.sub, panel.Config{})
		if p.ServesConfigs(t.Context()) != c.want {
			t.Fatal(c.sub, !c.want)
		}
	}
}
