package texts

import "strings"

// Wizard steps, in the words shown above the buttons.
const (
	WizMode  = "wizard.mode"
	WizWhere = "wizard.where"
	WizWhen  = "wizard.when"
)

// WizChannel asks which channel the button leads to; listed says there are
// channels to pick from.
func WizChannel(p Printer, listed bool) string {
	if listed {
		return p.T("wizard.channel")
	}
	return p.T("wizard.channel.none")
}

// names joins typed names with the language's comma.
func names(p Printer, list []string) string {
	sep := ", "
	if p.Lang.Dir == "rtl" {
		sep = "، "
	}
	return esc(strings.Join(list, sep))
}

// WizTags asks for tags, with the ones chosen so far.
func WizTags(p Printer, chosen []string) string {
	done := p.T(BtnDone)
	if len(chosen) > 0 {
		return p.T("wizard.tags.chosen", v{"done": done, "names": names(p, chosen)})
	}
	return p.T("wizard.tags", v{"done": done})
}

// NoTags is the picker when no tag exists yet.
func NoTags(p Printer) string { return p.T("wizard.tags.none", v{"all": p.T(BtnAllBots)}) }

// Summary is the last page, before anything is saved.
type Summary struct {
	// Where is already HTML (WhereAll, WhereTags).
	Title, Where, When string
	Mandatory          bool
	// LinkNote says «required» was asked for a typed link, which stays
	// optional.
	LinkNote bool
}

// Text renders the confirmation page.
func (s Summary) Text(p Printer) string {
	text := p.T("wizard.summary", v{"title": esc(s.Title), "mode": modeWord(p, s.Mandatory), "where": s.Where, "when": s.When})
	if s.LinkNote {
		text += "\n\n" + p.T("wizard.summary.link_note")
	}
	return text
}

// When presets of the wizard.
const (
	WhenAlways = "always"
	WhenDay    = "day"
	WhenNight  = "night"
	WhenFriday = "friday"
)

// WhenLabel is the preset's words, for its button and the summary.
func WhenLabel(p Printer, key string) string {
	switch key {
	case WhenDay, WhenNight, WhenFriday:
		return p.T("button.when." + key)
	}
	return p.T("button.when." + WhenAlways)
}

// WhereAll is the target line for every bot.
func WhereAll(p Printer) string { return p.T("where.all") }

// WhereTags is the target line for tags.
func WhereTags(p Printer, list []string) string { return p.T("where.tags", v{"names": names(p, list)}) }
