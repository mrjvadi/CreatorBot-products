// Package botcopy declares every message a person receives from a promo bot
// outside its admin screens, and builds the kit/bottext Book they are sent
// through. None of them has buttons; a banner's own words and buttons are
// written per banner, not here.
package botcopy

import (
	"time"

	kitcopy "github.com/mrjvadi/products/kit/botcopy"
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/promo/internal/texts"
)

// The keys.
const (
	KeyStranger     = "stranger"
	KeyPaused       = "paused"
	keyReminder     = "banner.reminder"
	keySendFailed   = "banner.send_failed"
	keyUncertain    = "banner.uncertain"
	keyEndedByJoins = "ad.ended_by_joins"
	keyEndedByViews = "ad.ended_by_views"
	keyPostsValid   = "report.posts_valid_until"
	keyAdValid      = "report.ad_valid_until"
)

// The groups of the panel: catalogue keys.
const (
	groupVisitors = "group.visitors"
	groupChannels = "group.channels"
	groupBanners  = "group.banners"
)

const (
	// titleMax keeps a long banner or channel name from filling a notice.
	titleMax = 40
	// toastMax is what the answer to a button press can hold.
	toastMax = 200
)

// The words of every declaration are in internal/lang.
func declaredTexts() []bottext.Text {
	text := func(name string, max int) bottext.Var {
		return bottext.Var{Name: name, Kind: bottext.KindText, Max: max}
	}
	number := func(name string) bottext.Var { return bottext.Var{Name: name, Kind: bottext.KindNumber} }
	date := func(name string) bottext.Var { return bottext.Var{Name: name, Kind: bottext.KindDate} }
	// declare names the value the text cannot do without first.
	declare := func(group, key string, need bottext.Var, vars ...bottext.Var) bottext.Text {
		return bottext.Text{Key: key, GroupMsg: group, Vars: append([]bottext.Var{need}, vars...), Required: []string{need.Name}}
	}
	channel := text("channel", 128)
	short := text("channel", titleMax)
	banner := text("banner", titleMax)
	ad := text("ad", 128)
	return []bottext.Text{
		{Key: KeyStranger, GroupMsg: groupVisitors, Vars: kitcopy.PersonVars(), Max: toastMax},
		{Key: KeyPaused, GroupMsg: groupVisitors},
		declare(groupChannels, kitcopy.KeyAdded, channel),
		declare(groupChannels, kitcopy.KeyAddedNoRight, channel),
		declare(groupChannels, kitcopy.KeyLost, channel, text("reason", 128), text("fix", 200)),
		declare(groupChannels, kitcopy.KeyRecovered, channel),
		declare(groupBanners, keyReminder, banner, short, date("at"), number("minutes")),
		declare(groupBanners, keySendFailed, banner, short),
		declare(groupBanners, keyUncertain, banner, short),
		declare(groupBanners, keyEndedByJoins, ad, number("joins")),
		declare(groupBanners, keyEndedByViews, ad),
		declare(groupChannels, keyPostsValid, channel, date("time")),
		declare(groupBanners, keyAdValid, ad, date("time")),
	}
}

// Registry is everything the promo bot declares.
func Registry() bottext.Registry {
	declared := declaredTexts()
	screens := make([]bottext.Screen, 0, len(declared))
	for _, t := range declared {
		// Only what a stranger reads can carry the owner's buttons; the rest
		// are notices to the admins.
		screens = append(screens, bottext.Screen{ID: t.Key, Text: t.Key, NoKeys: t.Key != KeyStranger && t.Key != KeyPaused})
	}
	return bottext.Registry{Texts: declared, Screens: screens, Start: KeyStranger, Globals: kitcopy.Globals()}
}

// Channels says the registry's four notices (kit/channels.Texts) as
// references a Notifier sends.
type Channels struct{ kitcopy.ChannelRefs }

// Lost is said when a channel goes out of reach; the reason and what to do are
// written in the reader's language.
func (Channels) Lost(title, reason string) string {
	return kitcopy.Ref(kitcopy.KeyLost, bottext.Values{"channel": title,
		"reason": kitcopy.Msg(texts.ReasonKey(reason)), "fix": kitcopy.Msg(texts.FixKey(reason))})
}

// Reminder tells the admins a banner is about to be posted.
func Reminder(banner, channel string, at time.Time, minutes int) string {
	return kitcopy.Ref(keyReminder, bottext.Values{"banner": banner, "channel": channel, "at": kitcopy.Clock(at),
		"minutes": kitcopy.Num(minutes)})
}

// SendFailed tells the admins a banner could not be posted at all.
func SendFailed(banner, channel string) string {
	return kitcopy.Ref(keySendFailed, bottext.Values{"banner": banner, "channel": channel})
}

// Uncertain tells the admins a banner may not have been posted.
func Uncertain(banner, channel string) string {
	return kitcopy.Ref(keyUncertain, bottext.Values{"banner": banner, "channel": channel})
}

// PostsValid tells the admins until when a lost channel's figures are good.
func PostsValid(channel string, until time.Time) string {
	return kitcopy.Ref(keyPostsValid, bottext.Values{"channel": channel, "time": kitcopy.DateTime(until)})
}

// AdValid tells the owners until when an ad's joins were counted.
func AdValid(ad string, until time.Time) string {
	return kitcopy.Ref(keyAdValid, bottext.Values{"ad": ad, "time": kitcopy.DateTime(until)})
}

// EndedByJoins tells an owner an ad reached its join cap.
func EndedByJoins(title string, joins int) string {
	return kitcopy.Ref(keyEndedByJoins, bottext.Values{"ad": title, "joins": kitcopy.Num(joins)})
}

// EndedByViews tells an owner an ad reached its cap of viewers.
func EndedByViews(title string) string {
	return kitcopy.Ref(keyEndedByViews, bottext.Values{"ad": title})
}
