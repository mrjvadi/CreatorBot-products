package settings

import (
	"github.com/mrjvadi/products/kit/features"
	kitlang "github.com/mrjvadi/products/kit/lang"

	"github.com/mrjvadi/products/member/internal/lang"
)

// The switchable capabilities.
const (
	FeatureBot            = "bot"
	FeatureAnswerChecks   = "answer_checks"
	FeatureAcceptRequests = "accept_requests"
	FeatureNamedLinks     = "named_links"
	FeaturePeerStats      = "peer_stats"
	FeatureConnected      = "connected_bots"
	FeatureChannelNotices = "channel_notices"
	FeatureStats          = "stats"
	FeatureHelp           = "help"
	FeatureStrangerReply  = "stranger_reply"
	FeatureLinkPeople     = "link_people"
)

// Features is the member bot's catalogue: everything it does has a switch. The
// notices keep the setting they always had. Admins, signing in to the panel and
// keeping the channels' own state current have none (see the coverage test).
// Another bot asking for something that is off is told «feature_off», which it
// treats as "cannot check" and never as "is a member".
func Features() features.Catalogue {
	const (
		core   = "feature.group.core"
		linked = "feature.group.linked"
		notice = "feature.group.notice"
		words  = "feature.group.words"
	)
	// The kit declares these two; only their section is the product's.
	custom, library := features.Emoji(words)
	catalogue := features.Catalogue{
		{Key: FeatureBot, GroupMsg: core, Default: true},
		{Key: FeatureAnswerChecks, GroupMsg: core, Default: true, Parent: FeatureBot},
		{Key: FeatureAcceptRequests, GroupMsg: core, Default: true, Parent: FeatureAnswerChecks},
		{Key: FeatureNamedLinks, GroupMsg: linked, Default: true, Parent: FeatureBot},
		{Key: FeaturePeerStats, GroupMsg: linked, Default: true, Parent: FeatureBot},
		{Key: FeatureLinkPeople, GroupMsg: linked, Default: true, Parent: FeatureBot},
		{Key: FeatureConnected, GroupMsg: linked, Default: true},
		{Key: FeatureChannelNotices, GroupMsg: notice, Default: true,
			Backing: features.Toggle(KeyNotify)},
		{Key: FeatureStats, GroupMsg: notice, Default: true},
		{Key: FeatureHelp, GroupMsg: words, Default: true},
		{Key: FeatureStrangerReply, GroupMsg: words, Default: true},
		{Key: kitlang.UserFeature, GroupMsg: words},
		custom, library, features.OwnButtonsIn(words),
	}
	// The words are in internal/lang; a bundle that cannot be read leaves them
	// empty, which features.New refuses.
	bundle, err := lang.New(nil)
	if err != nil {
		return catalogue
	}
	return catalogue.In(bundle, kitlang.Default)
}
