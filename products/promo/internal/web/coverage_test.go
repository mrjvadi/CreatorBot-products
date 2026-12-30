package web_test

import (
	"testing"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/features/featurecover"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// Every command, button, job and panel route or page belongs to a switch or is
// listed here with the reason it has none. A new one in neither fails.
func TestEverySurfaceHasASwitchOrAReason(t *testing.T) {
	featurecover.Check(t, texts.Features(), featurecover.Source{
		Bot: []string{"../bot"}, Code: []string{".", "../linkapi", "../../cmd/promod"}, Web: "../../web/src", Kit: "../../../kit",
	}, featurecover.Map{
		Features: map[string][]string{
			texts.FeatureBot: {"command:start", "job:b.Run"},
			texts.FeatureConnected: {"job:srv.Start", "route:POST /api/links", "route:PUT /api/links/{address}",
				"route:POST /api/links/{address}/connected", "route:POST /api/links/{address}/rotate"},
			texts.FeatureJoinButtons: {"op:OpPromoPlan", "callback:n", "page:/ads", "page:/ads/new", "route:POST /api/ads",
				"route:PUT /api/ads/{id}", "route:POST /api/ads/{id}/resume", "callback:r"},
			texts.FeatureJoinCounting: {"job:attr.Run"},
			texts.FeatureBotTags:      {"route:POST /api/tags", "route:PATCH /api/tags/{id}", "route:PUT /api/bots/{address}/tags"},
			// job:switches.On is the planner: it asks for the switch first.
			texts.FeatureBanners: {"job:switches.On", "job:exec.Run", "page:/banners", "page:/campaigns", "page:/campaigns/new",
				"page:/timeline", "page:/chat-tags", "route:POST /api/banners", "route:PUT /api/banners/{id}", "route:POST /api/campaigns",
				"route:POST /api/banners/compose", "route:PUT /api/banners/{id}/content",
				"route:PUT /api/campaigns/{id}", "route:POST /api/campaigns/{id}/resume", "route:POST /api/chat-tags",
				"route:PATCH /api/chat-tags/{id}", "route:PUT /api/chats/{id}/tags"},
			texts.FeatureChannelBtns: {"route:PUT /api/chats/{id}/post-buttons"},
			texts.FeaturePremium:     {"route:POST /api/premium/check"},
			texts.FeatureHelper: {"route:POST /api/helper/check", "route:POST /api/helper/banners/{id}/send",
				"route:POST /api/helper/banners/{id}/publish"},
			texts.FeatureTemplates: {"page:/templates", "route:POST /api/templates", "route:POST /api/banners/{id}/from-template",
				"route:POST /api/campaigns/from-template"},
			texts.FeatureReportView:  {"command:report", "callback:rl", "callback:rp"},
			texts.FeatureReportShare: {"route:PUT /api/runs/{id}/share"},
			texts.FeatureAdPeople:    {"op:OpSeen"},
			texts.FeatureStats:       {"callback:s", "page:/stats", "route:GET /api/stats"},
			texts.FeatureHelp:        {"command:help", "job:b.WatchCommands"},
			kitlang.UserFeature:      {"command:lang", "callback:lg"},
			features.EmojiLibraryKey: {"route:GET /api/emoji/search", "route:GET /api/emoji/set", "route:POST /api/emoji/sets",
				"route:POST /api/emoji/keep"},
		},
		Exempt: map[string][]string{
			"signing in to the panel and the admins: without them nothing can be switched on again": {
				"command:panel", "route:GET /api/me", "route:GET /api/admins", "route:POST /api/admins",
				"route:PATCH /api/admins/{id}", "route:DELETE /api/admins/{id}", "page:/admins"},
			"the switches themselves":               {"route:GET /api/features", "route:PUT /api/features/{key}", "page:/features"},
			"the menu and leaving a half-made form": {"callback:h", "command:cancel", "page:/", "route:GET /api/dashboard"},
			"pausing and ending stop something, so they are always possible": {"callback:p", "callback:e", "callback:E",
				"route:POST /api/ads/{id}/pause", "route:POST /api/ads/{id}/end", "route:POST /api/campaigns/{id}/pause",
				"route:POST /api/campaigns/{id}/end"},
			"seeing what exists stays possible with a part off": {"callback:l", "callback:a",
				"route:GET /api/ads", "route:GET /api/ads/{id}", "route:GET /api/banners", "route:GET /api/banners/{id}", "route:GET /api/banners/{id}/file",
				"route:GET /api/campaigns", "route:GET /api/campaigns/{id}", "route:GET /api/templates", "route:GET /api/tags",
				"route:GET /api/chat-tags", "route:GET /api/chats", "route:GET /api/channels", "route:GET /api/bots",
				"route:GET /api/links", "route:GET /api/links/self", "route:GET /api/premium", "route:GET /api/timeline",
				"route:GET /api/helper", "route:GET /api/helper/posts",
				"page:/bots", "page:/channels"},
			"removing what exists stays possible with a part off; details are kept": {"route:DELETE /api/ads/{id}",
				"route:DELETE /api/banners/{id}", "route:DELETE /api/campaigns/{id}", "route:DELETE /api/templates/{id}",
				"route:DELETE /api/tags/{id}", "route:DELETE /api/chat-tags/{id}", "route:DELETE /api/links/{address}",
				"route:DELETE /api/helper/posts/{chat}/{message}"},
			"the owner's settings and wording, prepared whether a part is on or off": {
				"route:GET /api/settings", "route:PUT /api/settings", "route:GET /api/lang", "route:PUT /api/lang", "page:/settings", "page:/texts", "route:GET /api/texts",
				"route:PUT /api/texts", "route:DELETE /api/texts/{key}", "route:GET /api/texts/{key}/history",
				"route:POST /api/texts/{key}/restore", "route:POST /api/texts/preview", "route:GET /api/report-settings",
				"route:PUT /api/report-settings/{key}"},
			"reports already recorded are never lost; the owner reads them in the panel": {"route:GET /api/runs",
				"route:GET /api/runs/{id}", "route:GET /api/runs/{id}/users", "route:GET /api/runs/{id}/users.csv",
				"route:GET /api/archive", "page:/reports"},
			"written in the kit but not served: promo's limits belong to its ads and campaigns": {
				"route:GET /api/limits", "route:PUT /api/limits", "route:POST /api/limits/restart"},
			"checking that a channel is still reachable keeps reports and notices true": {
				"job:reg.Sweep", "route:POST /api/chats/{id}/recheck", "job:poster.RefreshCounts"},
			"the emoji already kept stay visible and removable with the library off": {"route:GET /api/emoji",
				"route:DELETE /api/emoji/{id}", "route:GET /api/emoji/file/{id}", "route:GET /api/emoji/kinds"},
			"the bot's health, which the platform watches": {"job:stat.Run", "route:GET /api/status"},
		},
	})
}
