// Package settings is the whitelist of values the owner may change, with
// their bounds and defaults. Pure: the bot reads, the panel writes, both
// through Validate, and a key that is not listed here cannot be stored.
package settings

import (
	"errors"
	"fmt"
	"strconv"
	"unicode"
	"unicode/utf8"

	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/naming"
)

// Keys.
const (
	KeyUsernamePattern  = "username_pattern" // how new panel usernames look
	KeyReminderDays     = "reminder_days"    // warn this many days before expiry
	KeyReminderPercent  = "reminder_percent" // warn at this percent of the volume used
	KeyGraceDays        = "grace_days"       // remove an expired service after this many days
	KeyCardNumber       = "card_number"      // card-to-card: where to pay (empty = card payment off)
	KeyCardHolder       = "card_holder"      // card-to-card: the name on the card
	KeyStarsRate        = "stars_rate"       // minor units of the price per Telegram Star (0 = Stars off)
	KeyMinTopup         = "min_topup"        // smallest wallet top-up, in minor units
	KeyExtraGBPrice     = "extra_gb_price"   // price of one extra GB, minor units (0 = not sold)
	KeyExtraDayPrice    = "extra_day_price"  // price of one extra day, minor units (0 = not sold)
	KeyMoveFee          = "move_fee"         // fee for changing a service's location, minor units
	KeyWelcomeText      = "welcome_text"     // the first message of /start
	KeySupportText      = "support_text"     // what «پشتیبانی» shows
	KeyFAQText          = "faq_text"         // what «راهنما» shows
	KeyShareIPLimit     = "share_ip_limit"   // alert above this many addresses on one service (0 = off)
	maxMoney            = 1_000_000_000_000
	defaultPattern      = "vpn_" + naming.TokenRand
	defaultReminderDays = 3
	defaultReminderPct  = 85
	defaultGraceDays    = 3
)

// Item is one setting: how the panel shows it and what it may hold.
type Item struct {
	Key     string `json:"key"`
	Fa      string `json:"fa"`
	Default string `json:"default"`
	Min     int64  `json:"min,omitempty"` // numbers only
	Max     int64  `json:"max,omitempty"`
	Number  bool   `json:"number"`
	Text    bool   `json:"text,omitempty"` // free text shown to customers
}

// All lists the settings in the order the panel shows them.
func All() []Item {
	return []Item{
		{Key: KeyShareIPLimit, Fa: lang.M("label.setting.share_alert"), Default: "0", Min: 0, Max: 100, Number: true},
		{Key: KeyUsernamePattern, Fa: lang.M("label.setting.username_pattern"), Default: defaultPattern},
		{Key: KeyReminderDays, Fa: lang.M("label.setting.remind_days"), Default: strconv.Itoa(defaultReminderDays), Min: 1, Max: 30, Number: true},
		{Key: KeyReminderPercent, Fa: lang.M("label.setting.remind_percent"), Default: strconv.Itoa(defaultReminderPct), Min: 50, Max: 99, Number: true},
		{Key: KeyGraceDays, Fa: lang.M("label.setting.grace_days"), Default: strconv.Itoa(defaultGraceDays), Min: 0, Max: 90, Number: true},
		{Key: KeyCardNumber, Fa: lang.M("label.setting.card_number"), Text: true},
		{Key: KeyCardHolder, Fa: lang.M("label.setting.card_holder"), Text: true},
		{Key: KeyStarsRate, Fa: lang.M("label.setting.star_rate"), Default: "0", Min: 0, Max: maxMoney, Number: true},
		{Key: KeyMinTopup, Fa: lang.M("label.setting.min_topup"), Default: "0", Min: 0, Max: maxMoney, Number: true},
		{Key: KeyExtraGBPrice, Fa: lang.M("label.setting.gb_price"), Default: "0", Min: 0, Max: maxMoney, Number: true},
		{Key: KeyExtraDayPrice, Fa: lang.M("label.setting.day_price"), Default: "0", Min: 0, Max: maxMoney, Number: true},
		{Key: KeyMoveFee, Fa: lang.M("label.setting.move_fee"), Default: "0", Min: 0, Max: maxMoney, Number: true},
		{Key: KeyWelcomeText, Fa: lang.M("label.setting.welcome"), Text: true},
		{Key: KeySupportText, Fa: lang.M("label.setting.support"), Text: true},
		{Key: KeyFAQText, Fa: lang.M("label.setting.faq"), Text: true},
	}
}

// IsBotText reports a setting whose words are edited on the texts page now; the
// bot still reads what was stored before.
func IsBotText(key string) bool {
	return key == KeyWelcomeText || key == KeySupportText || key == KeyFAQText
}

// Errors of Validate.
var (
	ErrUnknownKey = errors.New("settings: unknown key")
	ErrBadValue   = errors.New("settings: the value is not valid for this key")
)

// Validate accepts a listed key with an in-bounds value, or "" (back to the default).
func Validate(key, value string) error {
	for _, it := range append(append(All(), salesItems()...), announcementItems()...) {
		if it.Key != key {
			continue
		}
		if value == "" {
			return nil
		}
		if it.Number {
			if n, err := strconv.ParseInt(value, 10, 64); err != nil || n < it.Min || n > it.Max {
				return fmt.Errorf("%w (%s)", ErrBadValue, key)
			}
			return nil
		}
		if it.Text {
			if !plainText(value) {
				return fmt.Errorf("%w (%s)", ErrBadValue, key)
			}
			return nil
		}
		if naming.CheckPattern(value) != nil {
			return fmt.Errorf("%w (%s)", ErrBadValue, key)
		}
		return nil
	}
	return fmt.Errorf("%w: %s", ErrUnknownKey, key)
}

// plainText accepts what fits the store (200 characters) without control
// characters other than a line break.
func plainText(s string) bool {
	if utf8.RuneCountInString(s) > 200 {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' {
			return false
		}
	}
	return true
}

// Values is the stored settings with defaults filled in.
type Values struct {
	UsernamePattern string
	ReminderDays    int
	ReminderPercent int
	GraceDays       int
	CardNumber      string
	CardHolder      string
	StarsRate       int64
	MinTopup        int64
	ExtraGBPrice    int64
	ExtraDayPrice   int64
	MoveFee         int64
	WelcomeText     string
	SupportText     string
	FAQText         string
	Sales           Sales
	ShareIPLimit    int
	Announcement    Announcement
}

// Parse reads the stored map. A stored value that no longer validates falls
// back to its default: a bad row never stops a sale.
func Parse(stored map[string]string) Values {
	num := func(key string, def int) int {
		if Validate(key, stored[key]) != nil || stored[key] == "" {
			return def
		}
		n, _ := strconv.Atoi(stored[key])
		return n
	}
	v := Values{
		UsernamePattern: defaultPattern,
		ReminderDays:    num(KeyReminderDays, defaultReminderDays),
		ReminderPercent: num(KeyReminderPercent, defaultReminderPct),
		GraceDays:       num(KeyGraceDays, defaultGraceDays),
		Sales:           ParseSales(stored),
		ShareIPLimit:    num(KeyShareIPLimit, 0),
		Announcement:    ParseAnnouncement(stored),
	}
	money := func(key string) int64 {
		if Validate(key, stored[key]) != nil || stored[key] == "" {
			return 0
		}
		n, _ := strconv.ParseInt(stored[key], 10, 64)
		return n
	}
	text := func(key string) string {
		if Validate(key, stored[key]) != nil {
			return ""
		}
		return stored[key]
	}
	v.CardNumber, v.CardHolder = text(KeyCardNumber), text(KeyCardHolder)
	v.StarsRate, v.MinTopup, v.ExtraGBPrice, v.ExtraDayPrice, v.MoveFee =
		money(KeyStarsRate), money(KeyMinTopup), money(KeyExtraGBPrice), money(KeyExtraDayPrice), money(KeyMoveFee)
	v.WelcomeText, v.SupportText, v.FAQText = text(KeyWelcomeText), text(KeySupportText), text(KeyFAQText)
	if p := stored[KeyUsernamePattern]; p != "" && naming.CheckPattern(p) == nil {
		v.UsernamePattern = p
	}
	return v
}
