package botwire

// HostAdapter is the one shared wiring adapter for group A bots and the
// anonymous-inbox module: shared payclient entitlement (kit/payments +
// botpay, fail-closed), versioned NATS contract v1 with per-instance
// identity/ACL, creator catalog seed, panel auth and scoped Nil. Each
// bot only declares its slug, subject prefix, subjects and seed; the
// mechanism lives here once. No per-bot payment implementation, no
// escrow/commission, the owner is never a money intermediary. A module
// seed (anonymous inbox) refuses to start without an allowed host bot,
// so it can never be sold or run standalone.

import (
	"context"
	"errors"
	"time"

	"github.com/mrjvadi/products/platformwiring/catalog"
	"github.com/mrjvadi/products/platformwiring/natscontract"
	"github.com/mrjvadi/products/platformwiring/nilscope"
	"github.com/mrjvadi/products/platformwiring/panelauth"
	"github.com/mrjvadi/products/platformwiring/payclient"
)

var ErrStandaloneForbidden = errors.New("botwire: module must run inside a host bot")

// HostAdapter binds one instance credential to the shared wiring.
type HostAdapter struct {
	Slug          string
	SubjectPrefix string
	Subjects      []string
	Seed          catalog.Seed
	Pay           payclient.Client
	Panel         panelauth.Issuer
	HostSlug      string // required for module kind; must be an allowed host
}

func (a HostAdapter) Identity() natscontract.Identity {
	return natscontract.Identity{InstanceID: a.Pay.Cred.InstanceID, Product: a.SubjectPrefix}
}

// ValidateStartup fails closed: credential, seed, ACL for every subject,
// panel secret, and (for modules) an allowed host bot.
func (a HostAdapter) ValidateStartup() error {
	if err := a.Pay.Cred.Validate(); err != nil {
		return err
	}
	if a.Pay.Cred.Product != a.Slug {
		return payclient.ErrInstanceMismatch
	}
	if err := a.Seed.Validate(); err != nil {
		return err
	}
	if a.Seed.Slug != a.Slug {
		return catalog.ErrInvalidSeed
	}
	if a.Seed.Kind == "module" {
		ok := false
		for _, h := range a.Seed.HostSlugs {
			if h == a.HostSlug {
				ok = true
			}
		}
		if !ok {
			return ErrStandaloneForbidden
		}
	}
	if len(a.Panel.Secret) < 32 {
		return panelauth.ErrUnauthorized
	}
	for _, s := range a.Subjects {
		if !natscontract.CanPublish(a.Identity(), s) {
			return natscontract.ErrDenied
		}
	}
	return nil
}

// PlanTier is the fail-closed botpay entitlement read (paid = paid caps).
func (a HostAdapter) PlanTier(ctx context.Context, now time.Time) string {
	return a.Pay.PlanOrFree(ctx, now).Tier
}

// Envelope builds a v1 NATS envelope bound to this instance.
func (a HostAdapter) Envelope(eventID, subject, idem string, now time.Time, payload any) (natscontract.Envelope, error) {
	return natscontract.NewEnvelope(a.Identity(), eventID, subject, idem, now, payload)
}

// NilAuthorize is the scoped Nil guard for this bot/page.
func (a HostAdapter) NilAuthorize(page string, req nilscope.Request) error {
	req.Scope = nilscope.Scope{InstanceID: a.Pay.Cred.InstanceID, Product: a.Slug, Page: page}
	return nilscope.Authorize(req)
}
