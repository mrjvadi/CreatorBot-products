// Package texts holds the keys of the guardian's settings: the switches and
// numbers the owner may change (Validate), the keys of its messages and buttons,
// and the wording older releases shipped with. The words in force are
// internal/botcopy's. Pure: no Telegram, no database.
package texts

import (
	"errors"
	"fmt"
	"maps"
	"strconv"
)

// Kind decides how a value is validated and edited.
type Kind string

// The kinds of a setting.
const (
	KindToggle Kind = "toggle"
	KindNumber Kind = "number"
)

// GroupChecks is the group of the settings in the panel.
const GroupChecks = "checks"

// Keys. The text and button keys are also the settings rows older releases
// read and write.
const (
	KeyWelcome     = "text.welcome"
	KeyHelp        = "text.help"
	KeyJoin        = "text.join"
	KeyCannotCheck = "text.cannot_verify"
	KeyRobot       = "text.robot"
	KeyReady       = "text.ready"
	KeyBanned      = "text.banned"
	KeyRate        = "text.rate"
	KeyUnknown     = "text.unknown"
	KeyUnavailable = "text.unavailable"
	KeyTryLater    = "text.try_later"
	KeyFeatureOff  = "text.feature_off"
	KeyPaused      = "text.paused"
	KeyLanguage    = "text.language"
	KeyJoinMissing = "text.join_missing"

	KeyBtnJoined   = "btn.joined"
	KeyBtnRobot    = "btn.robot"
	KeyBtnGet      = "btn.get"
	KeyBtnJoinDef  = "btn.join_default"
	KeyBtnRetry    = "btn.retry"
	KeyBtnLanguage = "btn.language"

	KeyRobotOn    = "check.robot"
	KeyRatePerMin = "check.rate_per_minute"
	KeyTicketMin  = "check.ticket_minutes"
	KeyAdMax      = "check.ad_buttons"
)

// Item is one editable setting.
type Item struct {
	Key     string
	Group   string
	Kind    Kind
	Default string
	Max     int // the largest number
	Min     int
	Fa      string
	En      string
}

var all = []Item{
	{KeyRobotOn, GroupChecks, KindToggle, "0", 0, 0, "تأیید «ربات نیستم»", "Robot check"},
	{KeyRatePerMin, GroupChecks, KindNumber, "6", 120, 0, "سقف درخواست در دقیقه برای هر کاربر (0 یعنی بدون سقف)", "Requests per minute per user (0 = no limit)"},
	{KeyTicketMin, GroupChecks, KindNumber, "10", 60, 1, "مدت اعتبار بلیت به دقیقه", "Ticket lifetime in minutes"},
	{KeyAdMax, GroupChecks, KindNumber, "5", 10, 0, "حداکثر دکمهٔ تبلیغ", "Most ad buttons shown at once"},
}

// oldDefaults are the words older releases sent when the owner had written none.
// A stored row equal to one says nothing of its own.
var oldDefaults = map[string]string{
	KeyWelcome:     "👋 سلام! من ربات محافظ این کانالم. لینکی را که از کانال می‌آید باز کنید؛ بعد از چند بررسی کوتاه به فایل‌تان می‌رسید.",
	KeyHelp:        "❓ این ربات قبل از رساندن شما به فایل، چند بررسی کوتاه انجام می‌دهد: عضویت در کانال‌ها و در صورت نیاز تأیید ربات نبودن. لینک را از کانال باز کنید.",
	KeyJoin:        "🔒 برای ادامه اول در کانال‌های زیر عضو شوید، بعد «عضو شدم» را بزنید.",
	KeyCannotCheck: "⚠️ الان نمی‌توانم عضویت شما را بررسی کنم. کمی بعد دوباره امتحان کنید.",
	KeyRobot:       "🤖 برای ادامه تأیید کنید که ربات نیستید.",
	KeyReady:       "✅ {title} آماده است. برای دریافت دکمهٔ زیر را بزنید.",
	KeyBanned:      "🚫 دسترسی شما به این ربات بسته شده است.",
	KeyRate:        "⌛ درخواست‌های شما زیاد بود. کمی صبر کنید و دوباره امتحان کنید.",
	KeyUnknown:     "⚠️ این لینک معتبر نیست یا حذف شده است.",
	KeyUnavailable: "⚠️ این مورد فعلاً در دسترس نیست. کمی بعد دوباره امتحان کنید.",
	KeyTryLater:    "⚠️ مشکلی پیش آمد و کاری انجام نشد. کمی بعد دوباره امتحان کنید.",
	KeyBtnJoined:   "✅ عضو شدم",
	KeyBtnRobot:    "✅ من ربات نیستم",
	KeyBtnGet:      "📥 دریافت فایل",
	KeyBtnJoinDef:  "🔗 عضویت در کانال",
	KeyBtnRetry:    "🔄 تلاش دوباره",
}

// OldDefaults is the wording of earlier releases, by key: every key that had a
// text or label of its own in the settings table.
func OldDefaults() map[string]string { return maps.Clone(oldDefaults) }

// All returns the editable settings in display order.
func All() []Item { return append([]Item(nil), all...) }

// Find returns the item for a key.
func Find(key string) (Item, bool) {
	for _, it := range all {
		if it.Key == key {
			return it, true
		}
	}
	return Item{}, false
}

// ErrUnknownKey is a key that may not be written.
var ErrUnknownKey = errors.New("texts: unknown key")

// ErrInvalid is a value that is refused; the message names why.
var ErrInvalid = errors.New("texts: invalid value")

func (it Item) check(v string) error {
	switch it.Kind {
	case KindToggle:
		if v != "0" && v != "1" {
			return fmt.Errorf("%w: must be 0 or 1", ErrInvalid)
		}
	case KindNumber:
		n, err := strconv.Atoi(v)
		if err != nil || n < it.Min || n > it.Max {
			return fmt.Errorf("%w: a number from %d to %d", ErrInvalid, it.Min, it.Max)
		}
	}
	return nil
}

// Validate checks a value for a key. An empty value is always allowed: it
// means "back to the default".
func Validate(key, value string) error {
	it, ok := Find(key)
	if !ok {
		return ErrUnknownKey
	}
	if value == "" {
		return nil
	}
	return it.check(value)
}

// Set is the stored overrides with defaults behind them.
type Set map[string]string

// Get returns the stored value or the default.
func (s Set) Get(key string) string {
	if v, ok := s[key]; ok && v != "" {
		return v
	}
	it, _ := Find(key)
	return it.Default
}

// On reports a toggle.
func (s Set) On(key string) bool { return s.Get(key) == "1" }

// Int reads a number.
func (s Set) Int(key string) int { n, _ := strconv.Atoi(s.Get(key)); return n }
