package web_test

import (
	"net/http"
	"testing"
	"time"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"

	"github.com/mrjvadi/products/kit/panelapi/panelapitest"
)

// The panel reads every list with .length and .map: a null there blanks the
// page. Each GET is walked on an empty bot and on one with a healthy channel
// (nothing missing, no tags), a banner without replies and one with.
func TestNoPanelEndpointSendsNullWhereTheTypeIsAList(t *testing.T) {
	r := bannerRig(t)
	sign := func(req *http.Request) {
		tok, err := panelv1.Sign(r.priv, panelv1.Identity{Instance: "promo", TelegramID: owner, IssuedAt: r.now, ExpiresAt: r.now.Add(time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(panelv1.HeaderIdentity, tok)
	}
	gets := []string{"/api/me", "/api/dashboard", "/api/stats?days=7", "/api/ads", "/api/channels", "/api/bots", "/api/tags",
		"/api/admins", "/api/settings", "/api/banners", "/api/campaigns", "/api/timeline", "/api/templates", "/api/chats",
		"/api/chat-tags", "/api/premium", "/api/texts"}
	panelapitest.EveryGet(t, "healthy channel only", r.h, sign, gets, promoNullable)
	bid, _ := r.newBanner("plain")
	r.newBanner("with replies", 5, 10)
	r.newAd(nil)
	r.ok(uBanners, "POST", "/api/campaigns", map[string]any{"name": "c", "banners": []int{bid}, "chats": []int{-100}})
	r.ok(uChannels, "POST", "/api/chat-tags", map[string]any{"name": "news"})
	r.ok(uBanners, "POST", "/api/templates", map[string]any{"kind": "banner", "name": "sticky", "data": map[string]any{"buttons": [][]any{}}})
	panelapitest.EveryGet(t, "filled", r.h, sign, gets, promoNullable)
}

// promoNullable lists the fields the TypeScript types declare as nullable.
var promoNullable = map[string][]string{"/api/texts": {"texts[].value", "buttons[].value"}} // null: the default
