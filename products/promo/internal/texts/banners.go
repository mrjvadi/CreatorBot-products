package texts

import (
	"strings"
	"time"
)

// Plain lines of the banner screens: message keys.
const (
	PremiumPickAsk   = "premium.pick"
	PremiumNoChannel = "premium.no_channel"
	PremiumBadChan   = "premium.bad_channel"
	PremiumFailed    = "premium.failed"
	// PremiumNotCapable is the answer to turning premium on for a bot that cannot.
	PremiumNotCapable = "premium.on_but_incapable"
	LifetimeTooLong   = "banner.lifetime_too_long"
	ContentMenu       = "content.menu"
	AskMain           = "content.ask_main"
	AskSimple         = "content.ask_simple"
	AskReply          = "content.ask_reply"
	AskDuration       = "content.ask_duration"
	PickBanner        = "content.pick_banner"
	NotContent        = "content.not_content"
	AlbumNotYet       = "content.album"
	BannerListTitle   = "banners.list.title"
	CampaignsTitle    = "campaigns.title"
	NoCampaigns       = "campaigns.empty"
	NoChannels        = "channels.empty"
	ChannelsTitle     = "channels.title"
)

// NoBanners is the empty state of the banner list.
func NoBanners(p Printer) string { return p.T("banners.empty", v{"add": p.T(BtnAddContent)}) }

// ContentStale is said when an add-content button arrives after the flow is
// gone.
func ContentStale(p Printer) string { return p.T("content.expired", v{"add": p.T(BtnAddContent)}) }

// BadMinutes asks for the minutes again.
func BadMinutes(p Printer, max int) string { return p.T("content.bad_minutes", v{"max": max}) }

// TooManyReplies says a banner is full.
func TooManyReplies(p Printer, max int) string {
	return p.T("content.too_many_replies", v{"count": max})
}

// Mode is how a banner stays and shows its replies, as the bot shows it.
type Mode struct {
	LifetimeMinutes int  // 0: for the whole cycle
	Repeat          bool // replies repeat
	Every, Delete   int  // minutes of the repeat period and of «حذف ریپلی»
	Premium         bool // banner asks for premium text
	PremiumState    int  // see the Premium* constants
	HasEmoji        bool // the source post has custom emoji
	CheckedAt       time.Time
}

// The premium states of a bot.
const (
	PremiumUnknown = iota // never checked
	PremiumYes            // can post custom emoji
	PremiumNo             // cannot
)

// LifetimeLabel is the button that changes how long the banner stays.
func LifetimeLabel(p Printer, minutes int) string {
	if minutes == 0 {
		return p.T("button.lifetime.cycle")
	}
	return p.T("button.lifetime.minutes", v{"count": minutes})
}

// RepliesLabel is the button that changes how replies come.
func RepliesLabel(p Printer, m Mode) string {
	if !m.Repeat {
		return p.T("button.replies.sequential")
	}
	return p.T("button.replies.repeat", v{"count": m.Every})
}

// DeleteRepliesLabel is the button of «حذف ریپلی بعد از M دقیقه».
func DeleteRepliesLabel(p Printer, minutes int) string {
	if minutes == 0 {
		return p.T("button.delete_reply.next")
	}
	return p.T("button.delete_reply.after", v{"count": minutes})
}

// ModeLines are the summary lines under a banner's page.
func ModeLines(p Printer, m Mode) string {
	lines := []string{LifetimeLabel(p, m.LifetimeMinutes), RepliesLabel(p, m)}
	if m.Repeat {
		lines = append(lines, DeleteRepliesLabel(p, m.Delete))
	}
	return strings.Join(append(lines, PremiumStatus(p, m)), "\n")
}

// PremiumStatus says plainly what premium text can do for this banner now.
func PremiumStatus(p Printer, m Mode) string {
	key := "off"
	switch {
	case m.PremiumState == PremiumUnknown:
		return p.T("premium.status.unknown", v{"check": p.T(BtnPremiumCheck)})
	case m.PremiumState == PremiumNo && m.Premium:
		key = "no_on"
	case m.PremiumState == PremiumNo:
		key = "no"
	case m.Premium && !m.HasEmoji:
		key = "no_emoji"
	case m.Premium:
		key = "kept"
	}
	return p.T("premium.status." + key)
}

// PremiumResult is what is said after a check.
func PremiumResult(p Printer, capable bool) string {
	if capable {
		return p.T("premium.result.yes")
	}
	return p.T("premium.result.no")
}

// BannersHome is the banner menu's heading.
func BannersHome(p Printer, banners, running, channels, lost int) string {
	t := p.T("banners.home", v{"banners": banners, "running": running, "channels": channels})
	if lost > 0 {
		t += "\n" + p.T("banners.home.lost", v{"count": lost})
	}
	return t
}

// BannerRow is one banner on the list and on its page.
type BannerRow struct {
	Name                     string
	Replies                  []int // minutes of each
	KeepAsLast, Pin, DelPrev bool
	Mode                     Mode
}

// Label is the list button.
func (r BannerRow) Label(p Printer) string {
	if len(r.Replies) > 0 {
		return p.T("banners.row.replies", v{"name": clip(r.Name, 32), "count": len(r.Replies)})
	}
	return p.T("banners.row", v{"name": clip(r.Name, 32)})
}

// Detail is the page of one banner.
func (r BannerRow) Detail(p Printer) string {
	replies := make([]string, 0, len(r.Replies))
	for i, m := range r.Replies {
		replies = append(replies, p.T("banner.page.reply_line", v{"index": i + 1, "count": m}))
	}
	if len(replies) == 0 {
		replies = append(replies, p.T("banner.page.no_replies"))
	}
	options := strings.Join([]string{Switch(p, BtnKeepLast, r.KeepAsLast), Switch(p, BtnPin, r.Pin),
		Switch(p, BtnDelPrev, r.DelPrev), ModeLines(p, r.Mode)}, "\n")
	return p.T("banner.page", v{"name": esc(clip(r.Name, 60)), "replies": strings.Join(replies, "\n"), "options": options})
}

// BannerAdded is what is said after the main post was saved.
func BannerAdded(p Printer, name string) string {
	return p.T("banner.saved.ask_replies", v{"name": esc(clip(name, 40)), "done": p.T(BtnDoneAdding)})
}

// BannerName names a banner whose post has no words.
func BannerName(p Printer, number int) string {
	return p.T("banner.name_fallback", v{"number": number})
}

// ReplyAdded is what is said after a reply was saved.
func ReplyAdded(p Printer, n, minutes int) string {
	return p.T("reply.saved", v{"index": n, "count": minutes, "done": p.T(BtnDoneAdding)})
}

// CampaignRow is one campaign on the list and on its page.
type CampaignRow struct {
	Name     string
	State    string // draft, running, paused, ended
	Reason   string
	Banners  int
	Channels int
	Interval int // minutes
}

func (r CampaignRow) stateKey() string {
	switch r.State {
	case "running", "paused", "draft":
		return r.State
	}
	return "ended"
}

// Label is the list button.
func (r CampaignRow) Label(p Printer) string {
	return p.T("campaigns.row."+r.stateKey(), v{"name": clip(r.Name, 36)})
}

// Detail is the page of one campaign.
func (r CampaignRow) Detail(p Printer) string {
	return p.T("campaign.page", v{"name": esc(clip(r.Name, 60)), "state": p.T("campaign.state." + r.stateKey()),
		"banners": r.Banners, "channels": r.Channels, "interval": r.Interval})
}

// ChannelLine is one channel of the channel list.
func ChannelLine(p Printer, title string, ok bool, missing []string) string {
	if ok {
		return p.T("channels.line.ok", v{"title": esc(clip(title, 40))})
	}
	why := p.T("channels.line.no_reason")
	if len(missing) > 0 {
		why = p.T(ReasonKey(missing[0]))
	}
	return p.T("channels.line.lost", v{"title": esc(clip(title, 40)), "reason": why})
}

// TimelineLine is one send of the day.
type TimelineLine struct {
	At, End         time.Time
	Banner, Channel string
	State           string
	Projected       bool
}

// DayLabel names the day offset days from today.
func DayLabel(p Printer, offset int, day time.Time) string {
	switch offset {
	case 0:
		return p.T("day.today")
	case 1:
		return p.T("day.tomorrow")
	case -1:
		return p.T("day.yesterday")
	}
	return p.Date(day)
}

// Timeline renders a day: heading, then the sends in order.
func Timeline(p Printer, dayLabel string, lines []TimelineLine, more int) string {
	if len(lines) == 0 {
		return p.T("timeline.empty", v{"day": dayLabel})
	}
	var b strings.Builder
	b.WriteString(p.T("timeline.title", v{"day": dayLabel}) + "\n")
	for _, l := range lines {
		state := "planned"
		switch l.State {
		case "live", "failed":
			state = l.State
		case "done", "cut":
			state = "done"
		}
		b.WriteString("\n" + p.T("timeline.line."+state, v{"time": p.Time(l.At), "banner": esc(clip(l.Banner, 24)),
			"channel": esc(clip(l.Channel, 24))}))
	}
	if more > 0 {
		b.WriteString("\n" + p.T("timeline.more", v{"count": more}))
	}
	return b.String()
}
