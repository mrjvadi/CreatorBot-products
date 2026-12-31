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
	Slug          = "shop-support"
	SubjectPrefix = "shop"
)

var ErrStandaloneForbidden = botwire.ErrStandaloneForbidden

var Subjects = []string{"shop.order.created", "shop.order.paid", "shop.ticket.opened", "kit.payments.open", "botpay.plan.get"}

func Seed() catalog.Seed {
	return catalog.Seed{
		Slug: Slug, Kind: "bot", HostSlugs: []string{},
		NameFA: "فروشگاه و پشتیبانی", NameEN: "Shop and Support",
		DescFA: "فروشگاه تلگرامی و تیکت پشتیبانی؛ پول سفارش مستقیم به فروشنده از kit/payments، درآمد پلتفرم فقط اشتراک ماهانه.", DescEN: "Telegram shop and support tickets; order money goes directly to the seller via kit/payments, platform revenue is only the monthly subscription.",
		DisclosureFA: "", DisclosureEN: "",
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

// StarsPolicy is the owner-decision gate for Telegram Stars (XTR):
// digital goods via Stars stay disabled until the owner explicitly
// enables them. Physical goods and non-Stars methods are unaffected.
type StarsPolicy struct{ DigitalStarsAllowed bool }

func (p StarsPolicy) AllowCheckout(currency string, isDigital bool) bool {
	if isDigital && currency == "XTR" {
		return p.DigitalStarsAllowed
	}
	return true
}
