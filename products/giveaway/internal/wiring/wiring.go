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
	Slug          = "giveaway"
	SubjectPrefix = "giveaway"
)

var ErrStandaloneForbidden = botwire.ErrStandaloneForbidden

var Subjects = []string{"giveaway.campaign.published", "giveaway.campaign.drawn", "kit.payments.open", "kit.membership.check"}

func Seed() catalog.Seed {
	return catalog.Seed{
		Slug: Slug, Kind: "bot", HostSlugs: []string{},
		NameFA: "قرعه\u200cکشی و مسابقه دعوت", NameEN: "Giveaway and Invite Contest",
		DescFA: "کمپین قرعه\u200cکشی با قرعه قابل ممیزی؛ شرکت رایگان، جایزه با برگزارکننده، درآمد فقط اشتراک ماهانه.", DescEN: "Auditable-draw giveaway campaigns; entry is free, the organizer provides the prize, revenue is only the monthly subscription.",
		DisclosureFA: "مسئولیت قانونی قرعه و تحویل جایزه با برگزارکننده است؛ قبل از عرضه عمومی بازبینی حقوقی حوزه فعالیت لازم است.", DisclosureEN: "Legal responsibility for the draw and prize delivery rests with the organizer; legal review for the operating jurisdiction is required before public launch.",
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
