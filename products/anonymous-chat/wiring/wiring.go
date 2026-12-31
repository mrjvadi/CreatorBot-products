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
	Slug          = "anonymous-chat"
	SubjectPrefix = "anoninbox"
)

var ErrStandaloneForbidden = botwire.ErrStandaloneForbidden

var Subjects = []string{"anoninbox.message.received", "anoninbox.report.filed", "kit.payments.open", "botpay.plan.get"}

func Seed() catalog.Seed {
	return catalog.Seed{
		Slug: Slug, Kind: "module", HostSlugs: []string{"channel-post", "shop-support"},
		NameFA: "صندوق پیام ناشناس (ماژول داخل ربات میزبان)", NameEN: "Anonymous Inbox (module inside a host bot)",
		DescFA: "فقط قابلیت داخل ربات کانال/پشتیبانی؛ چت مستقل فروخته نمی\u200cشود.", DescEN: "Only a feature inside a channel/support bot; no standalone chat is sold.",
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
