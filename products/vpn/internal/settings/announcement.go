package settings

import (
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/vpn/internal/lang"
)

// Keys of the announcement banner. It has its own screen, so it is not in All.
const (
	KeyAnnouncementOn    = "announcement_on"
	KeyAnnouncementText  = "announcement_text"
	KeyAnnouncementUntil = "announcement_until" // unix seconds; 0 = no end
)

func announcementItems() []Item {
	return []Item{
		{Key: KeyAnnouncementOn, Fa: lang.M("label.announcement.show"), Default: "0", Max: 1, Number: true},
		{Key: KeyAnnouncementText, Fa: lang.M("label.announcement.text"), Text: true},
		{Key: KeyAnnouncementUntil, Fa: lang.M("label.announcement.until"), Default: "0", Max: 1 << 40, Number: true},
	}
}

// IsAnnouncement reports a key only the announcement screen writes.
func IsAnnouncement(key string) bool {
	for _, it := range announcementItems() {
		if it.Key == key {
			return true
		}
	}
	return false
}

// Announcement is the banner of the bot's main menu and the subscription page.
type Announcement struct {
	On    bool
	Text  string
	Until time.Time // zero = no end
}

// Shown is the text to show at now: "" when off, empty or over.
func (a Announcement) Shown(now time.Time) string {
	if !a.On || (!a.Until.IsZero() && !now.Before(a.Until)) {
		return ""
	}
	return strings.TrimSpace(a.Text)
}

// ParseAnnouncement reads the stored map; an invalid value is its default.
func ParseAnnouncement(stored map[string]string) Announcement {
	get := func(key string) string {
		if Validate(key, stored[key]) != nil {
			return ""
		}
		return stored[key]
	}
	a := Announcement{On: get(KeyAnnouncementOn) == "1", Text: get(KeyAnnouncementText)}
	if n, err := strconv.ParseInt(get(KeyAnnouncementUntil), 10, 64); err == nil && n > 0 {
		a.Until = time.Unix(n, 0).UTC()
	}
	return a
}
