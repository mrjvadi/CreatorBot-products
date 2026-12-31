// Package wiring declares this bot's binding to the one shared
// platformwiring/botwire adapter. Only the slug, subjects and catalog
// seed are bot-specific; every mechanism is shared. Sellable stays
// false in the seed until the owner sets prices and the P0s close.
package wiring

import (
	"context"
	"time"

	"github.com/mrjvadi/products/platformwiring/botwire"
	"github.com/mrjvadi/products/platformwiring/catalog"
	"github.com/mrjvadi/products/platformwiring/natscontract"
	"github.com/mrjvadi/products/platformwiring/nilscope"
	"github.com/mrjvadi/products/platformwiring/panelauth"
	"github.com/mrjvadi/products/platformwiring/payclient"
)

const (
	Slug          = "paid-subscription"
	SubjectPrefix = "paidsub"
)

var ErrStandaloneForbidden = botwire.ErrStandaloneForbidden

var Subjects = []string{"paidsub.subscription.activated", "paidsub.subscription.expired", "kit.payments.open", "botpay.plan.get"}

func Seed() catalog.Seed {
	return catalog.Seed{
		Slug: Slug, Kind: "bot", HostSlugs: []string{},
		NameFA: "اشتراک کانال خصوصی", NameEN: "Paid Channel Subscription",
		DescFA: "فروش اشتراک کانال/گروه خصوصی؛ پول مستقیم به صاحب کانال از kit/payments، درآمد پلتفرم فقط اجاره ماهانه ربات.", DescEN: "Sell private channel/group subscriptions; money goes directly to the channel owner via kit/payments, platform revenue is only the monthly bot rental.",
		DisclosureFA: "فقط خریداران همین ربات مدیریت می\u200cشوند؛ Bot API تلگرام فهرست کامل اعضا را نمی\u200cدهد و اعضای قبلی/خارج از ربات خودکار حذف نمی\u200cشوند.", DisclosureEN: "Only buyers of this bot are managed; the Telegram Bot API does not provide a full member list, and pre-existing or outside members are not removed automatically.",
		Plans: []catalog.PlanSeed{{Tier: "free", AdsOnFree: true}, {Tier: "pro"}, {Tier: "business"}},
	}
}

// Adapter binds one instance credential to the shared adapter.
type Adapter struct {
	Pay      payclient.Client
	Panel    panelauth.Issuer
	HostSlug string
}

func (a Adapter) host() botwire.HostAdapter {
	return botwire.HostAdapter{Slug: Slug, SubjectPrefix: SubjectPrefix,
		Subjects: Subjects, Seed: Seed(), Pay: a.Pay, Panel: a.Panel, HostSlug: a.HostSlug}
}

func (a Adapter) Identity() natscontract.Identity { return a.host().Identity() }
func (a Adapter) ValidateStartup() error          { return a.host().ValidateStartup() }
func (a Adapter) PlanTier(ctx context.Context, now time.Time) string {
	return a.host().PlanTier(ctx, now)
}
func (a Adapter) Envelope(eventID, subject, idem string, now time.Time, payload any) (natscontract.Envelope, error) {
	return a.host().Envelope(eventID, subject, idem, now, payload)
}
func (a Adapter) NilAuthorize(page string, req nilscope.Request) error {
	return a.host().NilAuthorize(page, req)
}
