package settings

import (
	"strconv"

	"github.com/mrjvadi/products/kit/referral"
	"github.com/mrjvadi/products/vpn/internal/lang"
)

// Keys of the sales settings: custom plan, free trial and referral. They have
// their own screens, so they are not in All.
const (
	KeyCustomOn        = "custom_on"
	KeyCustomGBPrice   = "custom_gb_price"
	KeyCustomDayPrice  = "custom_day_price"
	KeyCustomGBMin     = "custom_gb_min"
	KeyCustomGBMax     = "custom_gb_max"
	KeyCustomDaysMin   = "custom_days_min"
	KeyCustomDaysMax   = "custom_days_max"
	KeyTrialOn         = "trial_on"
	KeyTrialMB         = "trial_mb"
	KeyTrialHours      = "trial_hours"
	KeyTrialPerUser    = "trial_per_user"
	KeyTrialLocation   = "trial_location" // 0 = the first location that can be sold from
	KeyReferralOn      = referral.KeyOn
	KeyReferralPercent = referral.KeyPercent
)

// Bounds and defaults of the sales settings.
const (
	MaxUnitPrice    = maxMoney
	MaxGB           = 100000
	MaxDays         = 3650
	MaxTrialMB      = 100 * 1024
	MaxTrialHours   = 720
	MaxTrialPerUser = 100
	MaxReferral     = referral.MaxPercent

	defaultGBMax   = 200
	defaultDaysMax = 180
)

func salesItems() []Item {
	num := func(key, fa string, def, lo, hi int64) Item {
		return Item{Key: key, Fa: fa, Default: strconv.FormatInt(def, 10), Min: lo, Max: hi, Number: true}
	}
	return []Item{
		num(KeyCustomOn, lang.M("label.sales.custom"), 0, 0, 1),
		num(KeyCustomGBPrice, lang.M("label.sales.custom_gb_price"), 0, 0, MaxUnitPrice),
		num(KeyCustomDayPrice, lang.M("label.sales.custom_day_price"), 0, 0, MaxUnitPrice),
		num(KeyCustomGBMin, lang.M("label.sales.custom_min_gb"), 1, 1, MaxGB),
		num(KeyCustomGBMax, lang.M("label.sales.custom_max_gb"), defaultGBMax, 1, MaxGB),
		num(KeyCustomDaysMin, lang.M("label.sales.custom_min_days"), 1, 1, MaxDays),
		num(KeyCustomDaysMax, lang.M("label.sales.custom_max_days"), defaultDaysMax, 1, MaxDays),
		num(KeyTrialOn, lang.M("label.sales.trial"), 0, 0, 1),
		num(KeyTrialMB, lang.M("label.sales.trial_mb"), 0, 0, MaxTrialMB),
		num(KeyTrialHours, lang.M("label.sales.trial_hours"), 0, 0, MaxTrialHours),
		num(KeyTrialPerUser, lang.M("label.sales.trial_count"), 1, 1, MaxTrialPerUser),
		num(KeyTrialLocation, lang.M("label.sales.trial_location"), 0, 0, 1<<31-1),
		num(KeyReferralOn, lang.M("label.sales.referral"), 0, 0, 1),
		num(KeyReferralPercent, lang.M("label.sales.referral_percent"), 0, 0, MaxReferral),
	}
}

// IsSales reports a key that only the sales screens may write: they check the
// values against each other, which one key at a time cannot.
func IsSales(key string) bool {
	for _, it := range salesItems() {
		if it.Key == key {
			return true
		}
	}
	return false
}

// Sales is the stored sales settings with defaults filled in. The *Enabled
// flags are the owner's switch; Custom.Active and Trial.Active say whether the
// thing is really offered.
type Sales struct {
	Custom   Custom
	Trial    Trial
	Referral Referral
}

// Custom is the plan a customer composes.
type Custom struct {
	Enabled          bool
	GBPrice          int64
	DayPrice         int64
	GBMin, GBMax     int
	DaysMin, DaysMax int
}

// Active: switched on, both prices set, and the bounds make sense.
func (c Custom) Active() bool {
	return c.Enabled && c.GBPrice > 0 && c.DayPrice > 0 && c.GBMin <= c.GBMax && c.DaysMin <= c.DaysMax
}

// Allows reports whether a size is inside the bounds.
func (c Custom) Allows(gb, days int) bool {
	return gb >= c.GBMin && gb <= c.GBMax && days >= c.DaysMin && days <= c.DaysMax
}

// Trial is the free trial.
type Trial struct {
	Enabled    bool
	MB         int
	Hours      int
	PerUser    int
	LocationID int
}

// Active: switched on with a volume and a length. A zero volume would mean an
// unlimited account on a panel, so it is never offered.
func (t Trial) Active() bool { return t.Enabled && t.MB > 0 && t.Hours > 0 }

// Referral is the invitation reward.
type Referral = referral.Settings

// ParseSales reads the stored map; a value that does not validate is its default.
func ParseSales(stored map[string]string) Sales {
	items := map[string]Item{}
	for _, it := range salesItems() {
		items[it.Key] = it
	}
	n := func(key string) int64 {
		v := stored[key]
		if v == "" || Validate(key, v) != nil {
			v = items[key].Default
		}
		x, _ := strconv.ParseInt(v, 10, 64)
		return x
	}
	return Sales{
		Custom: Custom{Enabled: n(KeyCustomOn) == 1, GBPrice: n(KeyCustomGBPrice), DayPrice: n(KeyCustomDayPrice),
			GBMin: int(n(KeyCustomGBMin)), GBMax: int(n(KeyCustomGBMax)), DaysMin: int(n(KeyCustomDaysMin)), DaysMax: int(n(KeyCustomDaysMax))},
		Trial: Trial{Enabled: n(KeyTrialOn) == 1, MB: int(n(KeyTrialMB)), Hours: int(n(KeyTrialHours)),
			PerUser: int(n(KeyTrialPerUser)), LocationID: int(n(KeyTrialLocation))},
		Referral: Referral{Enabled: n(KeyReferralOn) == 1, Percent: int(n(KeyReferralPercent))},
	}
}
