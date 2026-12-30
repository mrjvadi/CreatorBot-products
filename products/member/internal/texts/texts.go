// Package texts is what the member bot's screens say, built from the catalogues
// (internal/lang) in the language of a Printer. Pure: no Telegram, no database.
// Messages are HTML (parse_mode HTML); every piece a person typed (a channel
// title) is escaped here, once.
package texts

import (
	"html"
	"strings"

	kitlang "github.com/mrjvadi/products/kit/lang"
)

type (
	// Printer writes one language.
	Printer = kitlang.Printer
	v       = kitlang.V
)

// Reasons a channel is lost, as the store keeps them.
const (
	reasonRemoved       = "removed"
	reasonNotAdmin      = "not_admin"
	reasonNoInviteRight = "no_invite_right"
)

// Message keys used outside this package.
const (
	BtnAddChannel = "button.add_channel"
	BtnChannels   = "button.channels"
	BtnBots       = "button.bots"
	BtnStats      = "button.stats"
	BtnPanel      = "button.panel"
	BtnHome       = "button.home"
	BtnBack       = "button.back"
	BtnRecheck    = "button.recheck"
	BtnRefresh    = "button.refresh"
	BtnChannelURL = "button.channel_url"
	BtnPrev       = "button.prev"
	BtnNext       = "button.next"
	BtnLanguage   = "button.language"

	Help         = "help"
	Language     = "language"
	Busy         = "error.busy"
	NoPermission = "error.no_permission"
	Updated      = "toast.updated"
	NoPanel      = "panel.off"
	Panel        = "panel"
	Paused       = "home.paused"
)

// Home is the main screen.
type Home struct {
	Channels, Lost, Bots int
	BusUp                bool
}

// Text renders the home screen: counts and one health line.
func (h Home) Text(p Printer) string {
	return p.T("home", v{"channels": h.Channels, "bots": h.Bots, "health": h.health(p)})
}

func (h Home) health(p Printer) string {
	switch {
	case !h.BusUp:
		return p.T("home.health.bus_down")
	case h.Lost > 0:
		return p.T("home.health.lost", v{"count": h.Lost})
	case h.Channels == 0:
		return p.T("home.health.empty")
	}
	return p.T("home.health.ok")
}

// NoChannels is the empty state of the channel list.
func NoChannels(p Printer) string { return p.T("channels.empty", v{"add": p.T(BtnAddChannel)}) }

// ChannelRow is one line of the channel list.
type ChannelRow struct {
	Title string
	OK    bool
}

// ChannelList is the heading of page (1-based) of pages.
func ChannelList(p Printer, page, pages int) string {
	if pages > 1 {
		return p.T("channels.title_paged", v{"page": page, "pages": pages})
	}
	return p.T("channels.title")
}

// RowLabel is a channel's button label.
func RowLabel(p Printer, r ChannelRow) string {
	key := "channels.row_ok"
	if !r.OK {
		key = "channels.row_lost"
	}
	return p.T(key, v{"title": clip(r.Title, 40)})
}

// Channel is the page of one channel.
type Channel struct {
	Title          string
	Username       string
	OK             bool
	Reason         string
	AcceptRequests bool
	Joined, Left   int64
	Requested      int64
	// NoStats leaves today's numbers out.
	NoStats bool
}

// Text renders the channel page.
func (c Channel) Text(p Printer) string {
	out := p.T("channel.title", v{"title": esc(c.Title)})
	if c.Username != "" {
		out += "\n@" + esc(c.Username)
	}
	state := p.T("channel.state.ok")
	if !c.OK {
		state = p.T("channel.state.lost", v{"reason": p.T(ReasonKey(c.Reason))})
	}
	requests := p.T("channel.requests.off")
	if c.AcceptRequests {
		requests = p.T("channel.requests.on")
	}
	out += "\n\n" + state + "\n" + requests
	if !c.NoStats {
		out += "\n\n" + p.T("channel.today", v{"joined": c.Joined, "left": c.Left, "requested": c.Requested})
	}
	return out
}

// ToggleKey is the button showing the request rule; a press flips it.
func ToggleKey(accept bool) string {
	if accept {
		return "button.accept.on"
	}
	return "button.accept.off"
}

// ReasonKey says why a channel is out of reach.
func ReasonKey(reason string) string {
	switch reason {
	case reasonRemoved, reasonNotAdmin, reasonNoInviteRight:
		return "reason." + reason
	}
	return "reason.other"
}

// FixKey says what to do about a lost channel.
func FixKey(reason string) string {
	if reason == reasonRemoved {
		return "fix.removed"
	}
	return "fix.rights"
}

// Stats is the statistics screen.
type Stats struct {
	Today, Week DayTotals
	Links       []LinkTotal
}

// DayTotals are the three counters.
type DayTotals struct{ Joined, Left, Requested int64 }

// LinkTotal is the joins of one named invite link.
type LinkTotal struct {
	Name   string
	Joined int64
}

// Text renders the statistics screen.
func (s Stats) Text(p Printer) string {
	totals := func(key string, d DayTotals) string {
		return p.T(key, v{"joined": d.Joined, "left": d.Left, "requested": d.Requested})
	}
	var b strings.Builder
	b.WriteString(p.T("stats.title") + "\n\n" + totals("stats.today", s.Today) + "\n" + totals("stats.week", s.Week))
	if len(s.Links) > 0 {
		b.WriteString("\n\n" + p.T("stats.links"))
		for _, l := range s.Links {
			b.WriteString("\n" + p.T("stats.link_row", v{"name": esc(clip(l.Name, 32)), "joined": l.Joined}))
		}
	}
	return b.String()
}

// Bots is the list of connected bots.
func Bots(p Printer, usernames []string, hasPanel bool) string {
	if len(usernames) == 0 {
		if hasPanel {
			return p.T("bots.empty_panel")
		}
		return p.T("bots.empty")
	}
	var b strings.Builder
	b.WriteString(p.T("bots.title") + "\n")
	for _, u := range usernames {
		b.WriteString("\n@" + esc(u))
	}
	if hasPanel {
		b.WriteString("\n\n" + p.T("bots.panel_note"))
	}
	return b.String()
}

func esc(s string) string { return html.EscapeString(s) }

// clip shortens s to n characters, counting characters and not bytes.
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
