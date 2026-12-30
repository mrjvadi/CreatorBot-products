// Package settings is the whitelist of values the owner may change. Pure: the
// panel writes and the plan reads, both through Validate, and a key that is
// not listed here cannot be stored by anyone.
package settings

import (
	"errors"
	"fmt"
	"strconv"
)

// Keys.
const (
	// KeyMaxButtons: how many ad buttons one connected bot shows at once.
	KeyMaxButtons = "buttons.max_per_bot"
	// KeyReminder: minutes before a banner is posted that the admins are
	// told; 0 switches the reminder off.
	KeyReminder = "banners.reminder_minutes"
	// KeyWindowFrom and KeyWindowTo: the daily window a new campaign starts
	// with, in minutes of the Tehran day.
	KeyWindowFrom = "banners.default_from"
	KeyWindowTo   = "banners.default_to"
)

// Defaults of the banner settings.
const (
	ReminderDefault   = 10
	WindowFromDefault = 8 * 60
	WindowToDefault   = 23 * 60
)

// Limits and default of KeyMaxButtons.
const (
	MaxButtonsDefault = 5
	MaxButtonsLimit   = 10
)

// Item is one setting as the panel shows it.
type Item struct {
	Key     string `json:"key"`
	Fa      string `json:"fa"`
	Default string `json:"default"`
	Min     int    `json:"min"`
	Max     int    `json:"max"`
}

// All lists the settings in the order the panel shows them.
func All() []Item {
	return []Item{
		{KeyMaxButtons, "بیشترین دکمهٔ تبلیغ روی هر ربات", strconv.Itoa(MaxButtonsDefault), 0, MaxButtonsLimit},
		{KeyReminder, "یادآوری چند دقیقه پیش از ارسال بنر (0 = خاموش)", strconv.Itoa(ReminderDefault), 0, 120},
		{KeyWindowFrom, "شروع بازهٔ پیش‌فرض کمپین (دقیقه از نیمه‌شب)", strconv.Itoa(WindowFromDefault), 0, 1439},
		{KeyWindowTo, "پایان بازهٔ پیش‌فرض کمپین (دقیقه از نیمه‌شب)", strconv.Itoa(WindowToDefault), 0, 1439},
	}
}

// ErrUnknownKey is a key outside the whitelist.
var ErrUnknownKey = errors.New("settings: unknown key")

// ErrBadValue is a value outside the key's range.
var ErrBadValue = errors.New("settings: the value is out of range")

// Validate accepts a listed key with a whole number in its range, or "" (back
// to the default).
func Validate(key, value string) error {
	for _, it := range All() {
		if it.Key != key {
			continue
		}
		if value == "" {
			return nil
		}
		if n, err := strconv.Atoi(value); err != nil || n < it.Min || n > it.Max {
			return fmt.Errorf("%w (%s)", ErrBadValue, key)
		}
		return nil
	}
	return fmt.Errorf("%w: %s", ErrUnknownKey, key)
}

// Set is the stored values; a missing key is its default.
type Set map[string]string

// MaxButtons is the number of buttons one bot shows.
func (s Set) MaxButtons() int {
	if n, err := strconv.Atoi(s[KeyMaxButtons]); err == nil && n >= 0 && n <= MaxButtonsLimit {
		return n
	}
	return MaxButtonsDefault
}

func (s Set) number(key string, def, lo, hi int) int {
	if n, err := strconv.Atoi(s[key]); err == nil && n >= lo && n <= hi {
		return n
	}
	return def
}

// ReminderMinutes is how long before a banner the admins are reminded.
func (s Set) ReminderMinutes() int { return s.number(KeyReminder, ReminderDefault, 0, 120) }

// DefaultWindow is the daily window a new campaign starts with, in minutes.
func (s Set) DefaultWindow() (from, to int) {
	return s.number(KeyWindowFrom, WindowFromDefault, 0, 1439), s.number(KeyWindowTo, WindowToDefault, 0, 1439)
}
