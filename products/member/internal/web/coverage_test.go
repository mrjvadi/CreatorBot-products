package web_test

import (
	"testing"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/features/featurecover"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/member/internal/settings"
)

// Every command, button, link op, job and panel route or page belongs to a
// switch or is listed here with the reason it has none.
func TestEverySurfaceHasASwitchOrAReason(t *testing.T) {
	featurecover.Check(t, settings.Features(), featurecover.Source{
		Bot: []string{"../bot"}, Code: []string{".", "../linkapi", "../../cmd/memberd"}, Web: "../../web/src", Kit: "../../../kit",
	}, featurecover.Map{
		Features: map[string][]string{
			settings.FeatureBot:            {"job:srv.Start"},
			settings.FeatureAnswerChecks:   {"op:OpMemberCheck", "op:OpMemberChannels"},
			settings.FeatureAcceptRequests: {"callback:t"},
			settings.FeatureNamedLinks:     {"op:OpMemberInvite"},
			settings.FeatureLinkPeople:     {"op:OpStays"},
			settings.FeaturePeerStats:      {"op:OpMemberStats"},
			settings.FeatureConnected: {"callback:b", "page:/bots", "route:POST /api/links", "route:PUT /api/links/{address}",
				"route:POST /api/links/{address}/connected", "route:POST /api/links/{address}/rotate"},
			settings.FeatureStats: {"callback:s", "page:/stats", "route:GET /api/stats", "route:GET /api/dashboard", "page:/"},
			settings.FeatureHelp:  {"command:help", "job:b.WatchCommands"},
			kitlang.UserFeature:   {"command:lang", "callback:lg"},
			features.EmojiLibraryKey: {"route:GET /api/emoji/search", "route:GET /api/emoji/set", "route:POST /api/emoji/sets",
				"route:POST /api/emoji/keep"},
		},
		Exempt: map[string][]string{
			"signing in to the panel and the admins: without them nothing can be switched on again": {
				"command:panel", "callback:h", "route:GET /api/me", "route:GET /api/admins", "route:POST /api/admins",
				"route:PATCH /api/admins/{id}", "route:DELETE /api/admins/{id}", "page:/admins"},
			"the switches themselves": {"route:GET /api/features", "route:PUT /api/features/{key}", "page:/features"},
			"the owner's settings, channels and wording, prepared whether a part is on or off": {
				"route:GET /api/settings", "route:PUT /api/settings", "page:/settings", "page:/texts", "route:GET /api/texts",
				"route:PUT /api/texts", "route:DELETE /api/texts/{key}", "route:GET /api/texts/{key}/history",
				"route:POST /api/texts/{key}/restore", "route:POST /api/texts/preview", "route:GET /api/channels",
				"route:GET /api/lang", "route:PUT /api/lang",
				"route:PATCH /api/channels/{id}", "page:/channels", "callback:cs", "callback:c"},
			"the channels' own state must stay current, or a lost channel would look fine": {
				"job:reg.Sweep", "job:b.Run", "callback:r", "route:POST /api/channels/{id}/recheck"},
			"seeing and removing a connection stays possible with connections off": {
				"route:GET /api/links", "route:GET /api/links/self", "route:DELETE /api/links/{address}"},
			"the emoji already kept stay visible and removable with the library off": {"route:GET /api/emoji",
				"route:DELETE /api/emoji/{id}", "route:GET /api/emoji/file/{id}", "route:GET /api/emoji/kinds"},
			"the bot's health, which the platform watches":                  {"job:stat.Run", "route:GET /api/status"},
			"forgets 30-day-old pending join requests, technical rows only": {"job:purge"},
		},
	})
}
