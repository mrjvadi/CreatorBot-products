// Package viewad decides which banner a user is shown before their files.
//
// A view ad is paid per unique viewer, so the rules here are about not showing
// the same banner twice: a user sees a campaign once, and sees some banner at
// most once per cooldown. The package is pure; the bot supplies the memory
// (who has seen what) and the clock.
package viewad

import (
	"strconv"
	"strings"
	"time"
)

// Entity is one formatting span of an ad's text (bold, link, ...), in the
// units Telegram uses.
type Entity struct {
	Type   string
	Offset int
	Length int
	URL    string
}

// Button is one URL button under the ad.
type Button struct {
	Text string
	URL  string
}

// Ad is a banner the platform asks this bot to show.
type Ad struct {
	CampaignID int64
	Text       string
	Entities   []Entity
	PhotoURL   string
	Buttons    [][]Button
}

// Limits Telegram puts on what an ad may carry.
const (
	MaxCaption = 1024 // a photo's caption
	MaxText    = 4096 // a text message
	MaxButtons = 3
)

// Showable reports whether the ad can be sent as it stands. An ad that is not
// showable is skipped, never repaired: the platform signed it as it is.
func (a Ad) Showable() bool {
	if a.CampaignID <= 0 || (strings.TrimSpace(a.Text) == "" && a.PhotoURL == "") {
		return false
	}
	limit := MaxText
	if a.PhotoURL != "" {
		limit = MaxCaption
		if !strings.HasPrefix(a.PhotoURL, "https://") {
			return false
		}
	}
	if len([]rune(a.Text)) > limit {
		return false
	}
	n := 0
	for _, row := range a.Buttons {
		for _, b := range row {
			n++
			if strings.TrimSpace(b.Text) == "" || !safeURL(b.URL) {
				return false
			}
		}
	}
	return n <= MaxButtons
}

// safeURL allows only the links a banner button may open.
func safeURL(u string) bool {
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "tg://")
}

// Cooldown settings.
const (
	// SettingCooldown is the settings key of the per-user cooldown, in minutes.
	SettingCooldown = "ads.view_cooldown_min"
	// DefaultCooldown applies when the renter has not chosen one.
	DefaultCooldown = 10 * time.Minute
	// MaxCooldownMinutes is the longest cooldown a renter may set (a day).
	MaxCooldownMinutes = 1440
)

// ValidCooldownMinutes reports whether n is an allowed setting; 0 means no
// cooldown.
func ValidCooldownMinutes(n int) bool { return n >= 0 && n <= MaxCooldownMinutes }

// ParseCooldown reads the stored setting. Empty or unreadable is the default.
func ParseCooldown(raw string) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || !ValidCooldownMinutes(n) {
		return DefaultCooldown
	}
	return time.Duration(n) * time.Minute
}

// SeenKey is the memory key for "this user has been shown this campaign".
func SeenKey(campaign, user int64) string {
	return "viewad:seen:" + strconv.FormatInt(campaign, 10) + ":" + strconv.FormatInt(user, 10)
}

// CooldownKey is the memory key for "this user was shown a banner recently".
func CooldownKey(user int64) string { return "viewad:cd:" + strconv.FormatInt(user, 10) }

// SeenTTL is how long a campaign stays remembered. A campaign has no longer
// life than this on the platform; remembering past its end costs nothing.
const SeenTTL = 90 * 24 * time.Hour
