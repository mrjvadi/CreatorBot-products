package texts

import (
	"github.com/mrjvadi/products/kit/features"
	kitlang "github.com/mrjvadi/products/kit/lang"

	"github.com/mrjvadi/products/promo/internal/lang"
)

// The switchable capabilities.
const (
	FeatureBot           = "bot"
	FeatureConnected     = "connected_bots"
	FeatureJoinButtons   = "join_buttons"
	FeatureJoinCounting  = "join_counting"
	FeatureBotTags       = "bot_tags"
	FeatureBanners       = "banners"
	FeatureReplies       = "banner_replies"
	FeatureKeepLast      = "keep_last"
	FeatureChannelBtns   = "channel_buttons"
	FeatureReminders     = "reminders"
	FeaturePremium       = "premium_emoji"
	FeatureHelper        = "helper_posting"
	FeatureTemplates     = "templates"
	FeatureLimits        = "limits"
	FeatureChannelNotice = "channel_notices"
	FeatureReports       = "join_reports"
	FeatureAdPeople      = "ad_people"
	FeatureReportView    = "report_view"
	FeatureReportShare   = "report_share"
	FeatureStats         = "stats"
	FeatureHelp          = "help"
)

// Features is the promo bot's catalogue: everything it does has a switch, in
// the order the panel shows them. Admins, signing in to the panel and the
// checks that keep numbers and data honest have none (see the coverage test).
// The words are in internal/lang.
func Features() features.Catalogue {
	const (
		core    = "feature.group.core"
		buttons = "feature.group.buttons"
		banners = "feature.group.banners"
		report  = "feature.group.report"
		notice  = "feature.group.notice"
	)
	// The kit declares these two; only their section is the product's.
	custom, library := features.Emoji(notice)
	catalogue := features.Catalogue{
		{Key: FeatureBot, GroupMsg: core, Default: true},
		{Key: FeatureConnected, GroupMsg: core, Default: true},
		{Key: FeatureJoinButtons, GroupMsg: buttons, Default: true, Parent: FeatureBot},
		{Key: FeatureJoinCounting, GroupMsg: buttons, Default: true, Parent: FeatureJoinButtons},
		{Key: FeatureBotTags, GroupMsg: buttons, Default: true, Parent: FeatureJoinButtons},
		{Key: FeatureBanners, GroupMsg: banners, Default: true, Parent: FeatureBot},
		{Key: FeatureReplies, GroupMsg: banners, Default: true, Parent: FeatureBanners},
		{Key: FeatureKeepLast, GroupMsg: banners, Default: true, Parent: FeatureBanners},
		{Key: FeatureChannelBtns, GroupMsg: banners, Default: true, Parent: FeatureBanners},
		{Key: FeatureReminders, GroupMsg: banners, Default: true, Parent: FeatureBanners},
		{Key: FeaturePremium, GroupMsg: banners, Default: true, Parent: FeatureBanners},
		{Key: FeatureHelper, GroupMsg: banners, Default: true, Parent: FeatureBanners},
		{Key: FeatureTemplates, GroupMsg: banners, Default: true, Parent: FeatureBanners},
		{Key: FeatureLimits, GroupMsg: core, Default: true, Parent: FeatureBot},
		{Key: FeatureChannelNotice, GroupMsg: notice, Default: true},
		{Key: FeatureReports, GroupMsg: report, Default: true, Parent: FeatureBot},
		{Key: FeatureAdPeople, GroupMsg: report, Default: true, Parent: FeatureReports},
		{Key: FeatureReportView, GroupMsg: report, Default: true},
		{Key: FeatureReportShare, GroupMsg: report, Default: true, Parent: FeatureReportView},
		{Key: FeatureStats, GroupMsg: notice, Default: true},
		{Key: FeatureHelp, GroupMsg: notice, Default: true},
		{Key: kitlang.UserFeature, GroupMsg: notice},
		custom, library, features.OwnButtonsIn(notice),
	}
	// A bundle that cannot be read leaves the words empty, which features.New
	// refuses.
	bundle, err := lang.New(nil)
	if err != nil {
		return catalogue
	}
	return catalogue.In(bundle, kitlang.Default)
}
