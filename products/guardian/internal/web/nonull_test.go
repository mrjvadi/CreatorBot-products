package web_test

import (
	"net/http"
	"testing"
	"time"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"

	"github.com/mrjvadi/products/kit/panelapi/panelapitest"
)

// The panel reads every list with .length and .map: a null there blanks the
// page. Each GET is walked on an empty guardian and on one with a target, a
// code, a lock and a user.
func TestNoPanelEndpointSendsNullWhereTheTypeIsAList(t *testing.T) {
	r := setup(t)
	r.withAds(theAds{})
	sign := func(req *http.Request) {
		tok, err := panelv1.Sign(r.priv, panelv1.Identity{Instance: "inst_G", TelegramID: ownerU, IssuedAt: r.now, ExpiresAt: r.now.Add(time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(panelv1.HeaderIdentity, tok)
	}
	gets := []string{"/api/me", "/api/stats", "/api/status", "/api/targets", "/api/codes", "/api/locks", "/api/texts", "/api/settings", "/api/users",
		"/api/admins", "/api/promo/active", "/api/features"}
	nullable := map[string][]string{"/api/texts": {"texts[].value", "buttons[].value"}} // null: the default
	panelapitest.EveryGet(t, "empty", r.h, sign, gets, nullable)
	out := r.ok(ownerU, "POST", "/api/targets", map[string]any{"kind": "uploader", "label": "Files", "bot_username": "@Files_Up_Bot", "instance": "inst-up-1"})
	tid := int64(out["target"].(map[string]any)["id"].(float64))
	r.ok(ownerU, "POST", "/api/codes", map[string]any{"target_id": tid, "items": []map[string]string{{"slug": "film-1", "title": "Film"}}})
	r.ok(ownerU, "POST", "/api/locks", map[string]any{"ref": "https://t.me/pubchan"})
	r.ok(ownerU, "PUT", "/api/admins/7", map[string]any{"perms": map[string]bool{"targets": true}})
	panelapitest.EveryGet(t, "filled", r.h, sign, gets, nullable)
}
