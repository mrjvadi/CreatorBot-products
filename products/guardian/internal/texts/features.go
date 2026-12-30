package texts

import (
	"github.com/mrjvadi/products/guardian/internal/lang"
	"github.com/mrjvadi/products/kit/features"
	kitlang "github.com/mrjvadi/products/kit/lang"
)

// The switchable capabilities.
const (
	FeatureBot           = "bot"
	FeatureConnected     = "connected_bots"
	FeatureMemberBot     = "member_bot"
	FeatureLinksUploader = "links_uploader"
	FeatureLinksExternal = "links_external"
	FeatureLock          = "lock"
	FeatureLockLimits    = "lock_limits"
	FeatureRobot         = "robot"
	FeatureRate          = "rate_limit"
	FeatureBans          = "user_bans"
	FeatureAds           = "ads"
	FeatureAdSightings   = "ad_sightings"
	FeatureReports       = "join_reports"
	FeatureReportView    = "report_view"
	FeatureReportShare   = "report_share"
	FeatureLockWarnings  = "lock_warnings"
	FeatureStats         = "stats"
	FeatureWelcome       = "welcome"
	FeatureHelp          = "help"
)

// Rows that remember a number while its feature is switched off.
const (
	keyAdMaxKept = "feature.ads.kept"
	keyRateKept  = "feature.rate_limit.kept"
)

// Features is the guardian's catalogue: everything it does has a switch, in the
// order the panel shows them. The robot check, the rate limit and the ad
// buttons keep the settings they always had. Admins, signing in to the panel
// and the checks that keep numbers and data honest have none (see the coverage
// test).
func Features() features.Catalogue {
	const (
		core   = "feature.group.core"
		linked = "feature.group.linked"
		entry  = "feature.group.entry"
		ads    = "feature.group.ads"
		report = "feature.group.report"
		notice = "feature.group.notice"
		words  = "feature.group.words"
	)
	// The kit declares these two; only their section is the product's.
	custom, library := features.Emoji(words)
	catalogue := features.Catalogue{
		{Key: FeatureBot, GroupMsg: core, Default: true},
		{Key: FeatureConnected, GroupMsg: linked, Default: true},
		{Key: FeatureMemberBot, GroupMsg: linked, Default: true, Parent: FeatureConnected},
		{Key: FeatureLinksUploader, GroupMsg: entry, Default: true, Parent: FeatureBot},
		{Key: FeatureLinksExternal, GroupMsg: entry, Default: true, Parent: FeatureBot},
		{Key: FeatureLock, GroupMsg: entry, Default: true},
		{Key: FeatureLockLimits, GroupMsg: entry, Default: true, Parent: FeatureLock},
		{Key: FeatureRobot, GroupMsg: entry, Parent: FeatureBot, Backing: features.Toggle(KeyRobotOn)},
		{Key: FeatureRate, GroupMsg: entry, Default: true, Parent: FeatureBot, Backing: features.Limit(KeyRatePerMin, keyRateKept)},
		{Key: FeatureBans, GroupMsg: entry, Default: true, Parent: FeatureBot},
		{Key: FeatureAds, GroupMsg: ads, Default: true, Parent: FeatureConnected, Backing: features.Limit(KeyAdMax, keyAdMaxKept)},
		{Key: FeatureAdSightings, GroupMsg: ads, Default: true, Parent: FeatureAds},
		{Key: FeatureReports, GroupMsg: report, Default: true},
		{Key: FeatureReportView, GroupMsg: report, Default: true},
		{Key: FeatureReportShare, GroupMsg: report, Default: true, Parent: FeatureReportView},
		{Key: FeatureLockWarnings, GroupMsg: notice, Default: true, Parent: FeatureLock},
		{Key: FeatureStats, GroupMsg: notice, Default: true},
		{Key: kitlang.UserFeature, GroupMsg: words},
		{Key: FeatureWelcome, GroupMsg: words, Default: true, Parent: FeatureBot},
		features.OwnButtonsIn(words),
		{Key: FeatureHelp, GroupMsg: words, Default: true, Parent: FeatureBot},
		custom, library}
	// The words are in internal/lang; a bundle that cannot be read leaves them
	// empty, which features.New refuses.
	bundle, err := lang.New(nil)
	if err != nil {
		return catalogue
	}
	return catalogue.In(bundle, kitlang.Default)
}
