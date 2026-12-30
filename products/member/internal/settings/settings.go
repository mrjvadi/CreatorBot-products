// Package settings is the whitelist of switches the owner may change. Pure:
// the bot reads, the panel writes, both through Validate, and a key that is
// not listed here cannot be stored by anyone.
package settings

import (
	"errors"
	"fmt"
)

// Keys.
const (
	// KeyNotify: tell the people who run the bot when a channel is lost or recovered.
	KeyNotify = "notify.channel_state"
	// KeyAutoLink: the link source a newly added channel starts with: on, the
	// bot makes its join link (products/kit/joinlink "bot"); off, the admin
	// gives it ("own").
	KeyAutoLink = "channels.auto_invite_link"
)

// Item is one switch.
type Item struct {
	Key     string `json:"key"`
	Default bool   `json:"default"`
	Fa      string `json:"fa"`
}

// All lists the switches in the order the panel shows them.
func All() []Item {
	return []Item{
		{KeyNotify, true, "اعلان در ربات هنگام قطع یا برگشتن دسترسی کانال"},
		{KeyAutoLink, true, "در کانال‌های تازه، لینک ورود را ربات بسازد"},
	}
}

// ErrUnknownKey is a key outside the whitelist.
var ErrUnknownKey = errors.New("settings: unknown key")

// ErrBadValue is a value that is not "0" or "1".
var ErrBadValue = errors.New("settings: the value must be 0 or 1")

// Validate accepts a listed key with "0", "1" or "" (back to the default).
func Validate(key, value string) error {
	for _, it := range All() {
		if it.Key != key {
			continue
		}
		if value != "" && value != "0" && value != "1" {
			return fmt.Errorf("%w (%s)", ErrBadValue, key)
		}
		return nil
	}
	return fmt.Errorf("%w: %s", ErrUnknownKey, key)
}

// Set is the stored values, key to "0" or "1"; a missing key is its default.
type Set map[string]string

// On reports whether the switch is on.
func (s Set) On(key string) bool {
	switch s[key] {
	case "1":
		return true
	case "0":
		return false
	}
	for _, it := range All() {
		if it.Key == key {
			return it.Default
		}
	}
	return false
}
