package web_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/promo/internal/texts"
)

func (r *rig) off(key string) {
	r.t.Helper()
	if err := r.w.Switches.Change(context.Background(), key, features.ValueOff); err != nil {
		r.t.Fatal(err)
	}
}

func TestAPartSwitchedOffRefusesStartingButNotStoppingOrReading(t *testing.T) {
	r := setup(t)
	id, ver := r.newAd(nil)
	out := r.ok(uAds, "POST", path("/api/ads/%d/resume", id), map[string]any{"version": ver})
	ver = out["ad"].(map[string]any)["version"].(float64)
	r.off(texts.FeatureJoinButtons)
	r.refused(uAds, "POST", "/api/ads", adBody(nil), 403, "feature_off")
	out = r.ok(uAds, "POST", path("/api/ads/%d/pause", id), map[string]any{"version": ver})
	ver = out["ad"].(map[string]any)["version"].(float64)
	r.refused(uAds, "POST", path("/api/ads/%d/resume", id), map[string]any{"version": ver}, 403, "feature_off")
	r.ok(uAds, "POST", path("/api/ads/%d/end", id), map[string]any{"version": ver})
	r.ok(uAds, "GET", "/api/ads", nil)
	r.ok(uAds, "DELETE", path("/api/ads/%d", id), nil)

	r.off(texts.FeatureChannelBtns)
	r.refused(uAds, "PUT", "/api/chats/-100/post-buttons", map[string]any{}, 403, "feature_off")
	r.off(texts.FeatureTemplates)
	r.refused(uAds, "POST", "/api/campaigns/from-template", map[string]any{}, 403, "feature_off")
	r.off(texts.FeatureStats)
	r.refused(uStats, "GET", "/api/stats", nil, 403, "feature_off")
}

func TestSwitchesAreForSettingsAdminsAndReportsForStatsAdmins(t *testing.T) {
	r := setup(t)
	r.ok(uSettings, "GET", "/api/features", nil)
	r.refused(uAds, "GET", "/api/features", nil, 403, "")
	r.refused(uAds, "PUT", "/api/features/bot", map[string]any{"value": "off"}, 403, "")
	r.ok(uStats, "GET", "/api/runs", nil)
	r.ok(uStats, "GET", "/api/archive", nil)
	r.refused(uAds, "GET", "/api/runs", nil, 403, "")
	r.refused(uAds, "GET", "/api/archive", nil, 403, "")
	r.refused(uNone, "GET", "/api/runs", nil, 403, "")
}
