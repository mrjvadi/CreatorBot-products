package web_test

import (
	"testing"

	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/features/featurecover"
	"github.com/mrjvadi/products/kit/lang"
)

// Every command, button, job and panel route or page belongs to a switch or is
// listed here with the reason it has none. A new one in neither fails.
func TestEverySurfaceHasASwitchOrAReason(t *testing.T) {
	featurecover.Check(t, texts.Features(), featurecover.Source{
		Bot: []string{"../bot"}, Code: []string{".", "../../cmd/guardiand"}, Web: "../../web/src", Kit: "../../../kit",
	}, featurecover.Map{
		Features: map[string][]string{
			texts.FeatureBot: {"job:b.Run"},
			texts.FeatureConnected: {"route:POST /api/links", "route:PUT /api/links/{address}",
				"route:POST /api/links/{address}/connected", "route:POST /api/links/{address}/rotate"},
			texts.FeatureMemberBot: {"route:GET /api/member/channels", "job:mb.Hub.Run"},
			texts.FeatureLinksUploader: {"route:POST /api/targets/{id}/pairing", "route:POST /api/targets/{id}/rotate",
				"route:POST /api/targets/{id}/connected"},
			texts.FeatureLinksExternal: {"route:GET /api/targets", "route:POST /api/targets", "route:PATCH /api/targets/{id}",
				"route:DELETE /api/targets/{id}", "route:GET /api/codes", "route:POST /api/codes", "route:PATCH /api/codes/{id}",
				"route:DELETE /api/codes/{id}", "page:/bots", "page:/codes", "page:/codes/new"},
			texts.FeatureLock: {"callback:ck", "route:GET /api/locks", "route:POST /api/locks", "route:PATCH /api/locks/{id}",
				"route:DELETE /api/locks/{id}", "route:POST /api/locks/{id}/check", "page:/locks"},
			texts.FeatureLockLimits:  {"route:GET /api/limits", "route:PUT /api/limits", "route:POST /api/limits/restart"},
			texts.FeatureRobot:       {"callback:rb"},
			texts.FeatureBans:        {"route:POST /api/users/{id}/ban", "route:POST /api/users/{id}/unban", "page:/users", "route:GET /api/users"},
			texts.FeatureAds:         {"job:pw.Run", "route:GET /api/promo/active", "route:PUT /api/promo/max"},
			texts.FeatureReports:     {"job:reports.Run"},
			texts.FeatureReportView:  {"command:report", "callback:rl", "callback:rp"},
			texts.FeatureReportShare: {"route:PUT /api/runs/{id}/share"},
			texts.FeatureStats:       {"route:GET /api/stats", "page:/"},
			texts.FeatureWelcome:     {"command:start"},
			texts.FeatureHelp:        {"command:help", "job:b.watchCommands"},
			lang.UserFeature:         {"command:lang", "callback:lg"},
			features.EmojiLibraryKey: {"route:GET /api/emoji/search", "route:GET /api/emoji/set", "route:POST /api/emoji/sets",
				"route:POST /api/emoji/keep"},
		},
		Exempt: map[string][]string{
			"signing in to the panel and the admins: without them nothing can be switched on again": {
				"command:panel", "route:GET /api/me", "route:GET /api/admins", "route:PUT /api/admins/{id}",
				"route:DELETE /api/admins/{id}", "page:/admins"},
			"the switches themselves": {"route:GET /api/features", "route:PUT /api/features/{key}", "page:/features"},
			"the owner's settings and wording, prepared whether a part is on or off": {
				"route:GET /api/settings", "route:PUT /api/settings", "page:/settings", "page:/texts", "route:GET /api/texts",
				"route:PUT /api/texts", "route:PUT /api/report-settings/{key}", "route:GET /api/report-settings",
				"route:DELETE /api/texts/{key}", "route:GET /api/texts/{key}/history", "route:POST /api/texts/{key}/restore",
				"route:POST /api/texts/preview", "route:GET /api/lang", "route:PUT /api/lang"},
			"reports already recorded are never lost; the owner reads them in the panel": {
				"route:GET /api/runs", "route:GET /api/runs/{id}", "route:GET /api/runs/{id}/users",
				"route:GET /api/runs/{id}/users.csv", "page:/reports"},
			"seeing and removing a connection stays possible with connections off": {
				"route:GET /api/links", "route:GET /api/links/self", "route:DELETE /api/links/{address}"},
			"the emoji already kept stay visible and removable with the library off": {"route:GET /api/emoji",
				"route:DELETE /api/emoji/{id}", "route:GET /api/emoji/file/{id}", "route:GET /api/emoji/kinds"},
			"the bot's health, which the platform watches":  {"job:stat.Run", "route:GET /api/status"},
			"a redis key of the rate counter, not a button": {"callback:rate"},
		},
	})
}
