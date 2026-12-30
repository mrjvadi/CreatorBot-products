package web_test

import (
	"context"
	"crypto/ed25519"
	"io"
	"log/slog"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/guardian/internal/web"
	"github.com/mrjvadi/products/kit/promoplan"
)

type theAds []linkv1.PlanButton

func (a theAds) Active(_ context.Context, _ time.Time, max int) []linkv1.PlanButton {
	return a[:min(max, len(a))]
}

// withAds rebuilds the panel API with a promo bot's ads (nil: no bus).
func (r *rig) withAds(ads promoplan.Source) {
	r.t.Helper()
	h, err := web.New(web.Options{Words: newWords(r.t, r.st), Store: r.st, Key: r.priv.Public().(ed25519.PublicKey), Instance: "inst_G", BotUsername: "my_guard_bot", BotID: botID, Box: r.box,
		Messenger: r.msg, Ads: ads, Now: func() time.Time { return r.now }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		r.t.Fatal(err)
	}
	r.h = h
}

func TestThePanelListsTheAdsThatAreOnNowWithinTheCap(t *testing.T) {
	r := setup(t)
	r.withAds(theAds{{ID: 1, Title: "A"}, {ID: 2, Title: "B"}})
	got := r.ok(ownerU, "GET", "/api/promo/active", nil)
	if got["enabled"] != true || got["max"] != float64(5) || len(got["active"].([]any)) != 2 {
		t.Fatal(got)
	}
	got = r.ok(ownerU, "PUT", "/api/promo/max", map[string]any{"max": 1})
	if got["max"] != float64(1) || len(got["active"].([]any)) != 1 {
		t.Fatalf("a new cap shows at once: %v", got)
	}
}

func TestTheAdCapStaysInItsRangeAndNeedsTheTextsPermission(t *testing.T) {
	r := setup(t)
	r.withAds(theAds{})
	for _, bad := range []int{11, -1} {
		if code, _ := r.status(ownerU, "PUT", "/api/promo/max", map[string]any{"max": bad}); code != 400 {
			t.Errorf("cap %d: %d", bad, code)
		}
	}
	r.ok(ownerU, "PUT", "/api/admins/7", map[string]any{"perms": map[string]bool{"targets": true}})
	if code, _ := r.status(7, "PUT", "/api/promo/max", map[string]any{"max": 3}); code != 403 {
		t.Fatalf("the cap is a setting: %d", code)
	}
	r.ok(7, "GET", "/api/promo/active", nil) // pairing admins may look
	r.ok(ownerU, "PUT", "/api/admins/8", map[string]any{"perms": map[string]bool{"users": true}})
	if code, _ := r.status(8, "GET", "/api/promo/active", nil); code != 403 {
		t.Fatalf("%d", code)
	}
}

func TestWithoutABusThePanelSaysAdsAreOff(t *testing.T) {
	r := setup(t)
	r.withAds(nil)
	got := r.ok(ownerU, "GET", "/api/promo/active", nil)
	if got["enabled"] != false || len(got["active"].([]any)) != 0 {
		t.Fatal(got)
	}
}
