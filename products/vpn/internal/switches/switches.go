// Package switches is the VPN bot's capabilities that can be turned on and off
// (kit/features).
package switches

import (
	"log/slog"

	"github.com/mrjvadi/products/kit/features"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/referral"
	"github.com/mrjvadi/products/vpn/internal/lang"
)

// Discounts is the switch of discount codes; it is on until the owner chooses.
func Discounts() features.Feature {
	return features.Feature{Key: "discounts", Group: lang.Own.FA("feature.group.sales"), GroupMsg: "feature.group.sales", Fa: lang.Own.FA("feature.discounts"),
		Default: true, HelpFa: lang.Own.FA("feature.discounts.help")}
}

// Subs are the sub groups of hosts; on until the owner switches it off. With no
// sub made, nothing changes.
func Subs() features.Feature {
	return features.Feature{Key: "subs", Group: lang.Own.FA("feature.group.sales"), GroupMsg: "feature.group.sales",
		Fa: lang.Own.FA("feature.subs"), HelpFa: lang.Own.FA("feature.subs.help"), Default: true}
}

// SubsInfo are the display lines inside subs; off, they are left out.
func SubsInfo() features.Feature {
	return features.Feature{Key: "subs_info", Group: lang.Own.FA("feature.group.sales"), GroupMsg: "feature.group.sales",
		Fa: lang.Own.FA("feature.subs_info"), HelpFa: lang.Own.FA("feature.subs_info.help"), Default: true}
}

// Broadcast is the message to many customers; on until the owner turns it off.
const Broadcast = "broadcast"

// SubPage is the public subscription page on the bot's own address. On until
// the owner switches it off; it also needs the server to serve public pages.
const SubPage = "sub_page"

// SubPageConfigs lists the configs themselves on that page, next to the link.
const SubPageConfigs = "sub_page_configs"

// WebApp is the customer web app (a Telegram Mini App) on the bot's public
// address. On until the owner switches it off; it also needs the server to
// give the bot a public address.
const WebApp = "web_app"

// Forced join: off until the owner switches it on. ForceJoinAll is its scope,
// the whole bot or only buying and the trial.
const (
	ForceJoin    = "force_join"
	ForceJoinAll = "force_join_all"
)

// Catalogue is every switch, in the order a panel shows them.
func Catalogue() features.Catalogue {
	custom := features.CustomEmoji(lang.Own.FA("feature.group.users"))
	ownButtons := features.OwnButtons(lang.Own.FA("feature.group.users"))
	custom.GroupMsg, ownButtons.GroupMsg = "feature.group.users", "feature.group.users"
	shop := features.Catalogue{
		Discounts(),
		Subs(),
		SubsInfo(),
		{Key: "referral", Group: lang.Own.FA("feature.group.sales"), GroupMsg: "feature.group.sales", Fa: lang.Own.FA("feature.referral"),
			HelpFa:  lang.Own.FA("feature.referral.help"),
			Backing: features.Toggle(referral.KeyOn)},
		{Key: Broadcast, Group: lang.Own.FA("feature.group.users"), GroupMsg: "feature.group.users", Fa: lang.Own.FA("feature.broadcast"), Default: true,
			HelpFa: lang.Own.FA("feature.broadcast.help")},
		{Key: SubPage, Group: lang.Own.FA("feature.group.sales"), GroupMsg: "feature.group.sales", Fa: lang.Own.FA("feature.sub_page"), Default: true,
			HelpFa: lang.Own.FA("feature.sub_page.help")},
		{Key: SubPageConfigs, Group: lang.Own.FA("feature.group.sales"), GroupMsg: "feature.group.sales", Parent: SubPage, Default: true,
			Fa: lang.Own.FA("feature.sub_page_configs"), HelpFa: lang.Own.FA("feature.sub_page_configs.help")},
		{Key: WebApp, Group: lang.Own.FA("feature.group.users"), GroupMsg: "feature.group.users", Fa: lang.Own.FA("feature.web_app"),
			HelpFa: lang.Own.FA("feature.web_app.help"), Default: true},
		{Key: ForceJoin, Group: lang.Own.FA("feature.group.join"), GroupMsg: "feature.group.join", Fa: lang.Own.FA("feature.force_join"), HelpFa: lang.Own.FA("feature.force_join.help")},
		{Key: ForceJoinAll, Group: lang.Own.FA("feature.group.join"), GroupMsg: "feature.group.join", Parent: ForceJoin, Default: true,
			Fa: lang.Own.FA("feature.force_join_all"), HelpFa: lang.Own.FA("feature.force_join_all.help")},
		{Key: kitlang.UserFeature, Group: lang.Own.FA("feature.group.users"), GroupMsg: "feature.group.users",
			Fa: lang.Own.FA("feature.user_language"), HelpFa: lang.Own.FA("feature.user_language.help")},
		custom, ownButtons,
	}
	return append(shop, payments.Features(lang.Pay(), lang.Own.FA("feature.group.payments"))...)
}

// New builds the service over the settings table; log may be nil.
func New(s features.Store, log *slog.Logger) (*features.Service, error) {
	return features.New(Catalogue(), s, log)
}
