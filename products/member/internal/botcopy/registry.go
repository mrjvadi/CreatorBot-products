// Package botcopy declares every message a person receives from a member bot
// outside its admin screens, and builds the kit/bottext Book they are sent
// through. None of them has buttons.
package botcopy

import (
	kitcopy "github.com/mrjvadi/products/kit/botcopy"
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/member/internal/texts"
)

// The keys.
const (
	KeyStranger   = "stranger"
	KeyFeatureOff = "feature_off"
)

// The groups of the panel: catalogue keys.
const (
	groupVisitors = "group.visitors"
	groupNotices  = "group.notices"
	groupAdmins   = "group.admins"
)

// toastMax is what the answer to a button press can hold.
const toastMax = 200

// The words of every declaration are in internal/lang.
func declaredTexts() []bottext.Text {
	value := func(name string, max int) bottext.Var {
		return bottext.Var{Name: name, Kind: bottext.KindText, Max: max}
	}
	channel := value("channel", 128)
	notice := func(key string, vars ...bottext.Var) bottext.Text {
		return bottext.Text{Key: key, GroupMsg: groupNotices,
			Vars: append([]bottext.Var{channel}, vars...), Required: []string{channel.Name}}
	}
	return []bottext.Text{
		{Key: KeyStranger, GroupMsg: groupVisitors, Vars: kitcopy.PersonVars(), Max: toastMax},
		{Key: KeyFeatureOff, GroupMsg: groupAdmins},
		notice(kitcopy.KeyAdded),
		notice(kitcopy.KeyAddedNoRight),
		notice(kitcopy.KeyLost, value("reason", 128), value("fix", 200)),
		notice(kitcopy.KeyRecovered),
	}
}

// Registry is everything the member bot declares.
func Registry() bottext.Registry {
	screens := []bottext.Screen{}
	declared := declaredTexts()
	for _, t := range declared {
		// Only a stranger's line can carry the owner's buttons; the rest
		// are notices to the admins.
		screens = append(screens, bottext.Screen{ID: t.Key, Text: t.Key, NoKeys: t.Key != KeyStranger})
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
