// Package texts is what the promo bot's screens say, built from the catalogues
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

// Buttons: message keys.
const (
	BtnNewAd      = "button.new_ad"
	BtnAds        = "button.ads"
	BtnStats      = "button.stats"
	BtnPanel      = "button.panel"
	BtnHome       = "button.home"
	BtnBack       = "button.back"
	BtnCancel     = "button.cancel"
	BtnPause      = "button.pause"
	BtnResume     = "button.resume"
	BtnEnd        = "button.end"
	BtnConfirm    = "button.end_confirm"
	BtnKeep       = "button.keep"
	BtnStart      = "button.create"
	BtnAllBots    = "button.all_bots"
	BtnTags       = "button.tags"
	BtnTagOn      = "button.tag.on"
	BtnTagOff     = "button.tag.off"
	BtnDone       = "button.done_tags"
	BtnMust       = "button.must"
	BtnOptional   = "button.optional"
	BtnChannel    = "button.channel"
	BtnRefresh    = "button.refresh"
	BtnReports    = "button.reports"
	BtnReport     = "button.report"
	BtnPrev       = "button.prev"
	BtnNext       = "button.next"
	BtnPagePrev   = "button.page_prev"
	BtnPageNext   = "button.page_next"
	BtnMinutes    = "button.minutes"
	BtnLanguage   = "button.language"
	BtnBanners    = "button.banners"
	BtnAddContent = "button.add_content"
	BtnBannerList = "button.banner_list"
	BtnCampaigns  = "button.campaigns"
	BtnTimeline   = "button.timeline"
	BtnChannels   = "button.channels"
	BtnDoneAdding = "button.done_adding"
	BtnNewBanner  = "button.new_banner"
	BtnSimplePost = "button.simple_post"
	BtnReplyTo    = "button.reply_to"
	BtnAddReply   = "button.add_reply"
	BtnPrevDay    = "button.prev_day"
	BtnNextDay    = "button.next_day"
	BtnToday      = "button.today"
	// Switches of a banner: each has ".on" and ".off".
	BtnKeepLast     = "button.keep_last"
	BtnPin          = "button.pin"
	BtnDelPrev      = "button.del_prev"
	BtnPremium      = "button.premium"
	BtnPremiumCheck = "button.premium.check"
)

// Plain messages: keys without values.
const (
	Help         = "help"
	Language     = "language"
	ReportsTitle = "reports.title"
	NoReports    = "reports.empty"
	// FeatureOff answers something the owner switched off.
	FeatureOff = "error.feature_off"
	// Busy is what a failed action says to the person who pressed the button.
	Busy = "error.busy"
	// NoPermission is the toast for a button the admin may not use.
	NoPermission = "error.no_permission"
	// UpdatedButton is the toast after a join button changed, Updated after a
	// banner or a campaign did.
	UpdatedButton = "toast.updated.button"
	Updated       = "toast.updated"
	// Stale is the toast when someone else changed it first.
	Stale   = "toast.stale"
	NoPanel = "panel.off"
	Panel   = "panel"
	BadLink = "wizard.bad_link"
	Created = "wizard.created"
)

// Messages that name a button.
const (
	noAds         = "list.empty"
	wizardExpired = "wizard.expired"
	createFailed  = "wizard.create_failed"
)

// Switch is the button of a switch in its state.
func Switch(p Printer, key string, on bool) string {
	if on {
		return p.T(key + ".on")
	}
	return p.T(key + ".off")
}

// NoAds is the empty state of the list.
func NoAds(p Printer) string { return p.T(noAds, v{"new": p.T(BtnNewAd)}) }

// WizardExpired is said when a wizard button arrives after the draft is gone.
func WizardExpired(p Printer) string { return p.T(wizardExpired, v{"new": p.T(BtnNewAd)}) }

// CreateFailed is said when saving a new button did not finish.
func CreateFailed(p Printer) string { return p.T(createFailed, v{"ads": p.T(BtnAds)}) }

// Home is the main screen.
type Home struct {
	Running, Waiting int
	Bots             int
	BusUp            bool
}

// Text renders the home screen: counts and one health line.
func (h Home) Text(p Printer) string {
	return p.T("home", v{"running": h.Running, "waiting": h.Waiting, "bots": h.Bots, "health": h.health(p)})
}

func (h Home) health(p Printer) string {
	switch {
	case !h.BusUp:
		return p.T("home.health.bus_down")
	case h.Bots == 0:
		return p.T("home.health.no_bots")
	}
	return p.T("home.health.ok")
}

// AdRow is one line of the list and the data of the detail page.
type AdRow struct {
	Title     string
	State     string // draft, active, paused, ended
	Reason    string // date, joins, views, manual
	Mandatory bool
	Joins     int
	Stop      int
	Bots      int
	Shown     bool // on right now, by the schedule
}

// StateWord is the state's word and its coloured dot.
func StateWord(p Printer, state, reason string) string {
	switch state {
	case "active", "paused", "draft":
		return p.T("state." + state)
	}
	switch reason {
	case "joins", "views", "date":
		return p.T("state.ended." + reason)
	}
	return p.T("state.ended")
}

// Label is the button of the list.
func (r AdRow) Label(p Printer) string {
	state := r.State
	switch state {
	case "active", "paused", "draft":
	default:
		state = "ended"
	}
	return p.T("list.row."+state, v{"title": clip(r.Title, 40)})
}

// List is the heading of the list page.
func List(p Printer, page, pages int) string {
	if pages > 1 {
		return p.T("list.title_paged", v{"page": page, "pages": pages})
	}
	return p.T("list.title")
}

// Mode is the word for whether joining is required.
func modeWord(p Printer, mandatory bool) string {
	if mandatory {
		return p.T("mode.must")
	}
	return p.T("mode.optional")
}

// Detail is the page of one ad.
func (r AdRow) Detail(p Printer) string {
	values := v{"title": esc(r.Title), "state": StateWord(p, r.State, r.Reason), "mode": modeWord(p, r.Mandatory),
		"joins": r.Joins, "cap": r.Stop}
	key := "ad.page"
	if r.Stop > 0 {
		key = "ad.page.capped"
	}
	text := p.T(key, values)
	switch {
	case r.State != "active":
	case r.Shown:
		text += "\n" + p.T("ad.now.shown", v{"count": r.Bots})
	default:
		text += "\n" + p.T("ad.now.hidden")
	}
	return text
}

// ConfirmEnd asks before an ad is ended for good.
func ConfirmEnd(p Printer, title string) string {
	return p.T("ad.end.ask", v{"title": esc(title)})
}

// Stats is the statistics screen.
type Stats struct {
	Today, Week int
	Top         []TopAd
}

// TopAd is one ad's joins in the last week.
type TopAd struct {
	Title string
	Joins int
}

// Text renders the statistics screen.
func (s Stats) Text(p Printer) string {
	var b strings.Builder
	b.WriteString(p.T("stats", v{"today": s.Today, "week": s.Week}))
	if len(s.Top) > 0 {
		b.WriteString("\n\n<b>" + p.T("stats.top") + "</b>")
		for _, t := range s.Top {
			b.WriteString("\n" + p.T("stats.top_row", v{"title": esc(clip(t.Title, 30)), "joins": t.Joins}))
		}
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
