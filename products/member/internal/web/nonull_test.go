package web_test

import (
	"net/http"
	"testing"
	"time"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"

	"github.com/mrjvadi/products/kit/panelapi/panelapitest"
	"github.com/mrjvadi/products/member/internal/admin"
)

// The panel reads every list with .length and .map: a null there blanks the
// page. Each GET is walked on an empty bot and on one with a healthy channel
// and a lost one.
func TestNoPanelEndpointSendsNullWhereTheTypeIsAList(t *testing.T) {
	r := setup(t)
	sign := func(req *http.Request) {
		tok, err := panelv1.Sign(r.priv, panelv1.Identity{Instance: inst, TelegramID: owner, IssuedAt: r.now, ExpiresAt: r.now.Add(time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(panelv1.HeaderIdentity, tok)
	}
	gets := []string{"/api/me", "/api/status", "/api/dashboard", "/api/stats?days=7", "/api/channels", "/api/admins", "/api/settings", "/api/texts", "/api/features"}
	nullable := map[string][]string{"/api/channels": {"items[].lost_at"}, "/api/texts": {"texts[].value", "buttons[].value"}}
	panelapitest.EveryGet(t, "empty", r.h, sign, gets, nullable)
	r.addChannel(-100, true)
	r.addChannel(-101, false)
	r.addAdmin(5, admin.Perms{})
	panelapitest.EveryGet(t, "filled", r.h, sign, gets, nullable)
}
