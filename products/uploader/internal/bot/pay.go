package bot

import (
	"context"
	"fmt"
	"html"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/gate"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// Lane P: selling paid access with the renter's own gateways. The bot side is
// thin: it renders and routes; payment.Service decides. Files: pay.go (this:
// wiring, evidence, paywall), user_pay.go (buy flow), cmd_pay.go (admin).

var payService atomic.Pointer[payment.Service]

// SetPayments wires the payment service (cmd/uploaderd, tests). Without it the
// bot has no paywall: a code that names an entitlement then answers the old
// "not active for you" text and nobody can buy it.
func SetPayments(s *payment.Service) { payService.Store(s) }

func paySvc() *payment.Service { return payService.Load() }

type payStore interface {
	HasEntitlement(ctx context.Context, user, planID int64, now time.Time) (bool, error)
	UserDeliveryTotal(ctx context.Context, user int64) (int, error)
	Plans(ctx context.Context, onlyActive bool) ([]pay.Plan, error)
	Plan(ctx context.Context, id int64) (pay.Plan, error)
	UserSubscriptions(ctx context.Context, user int64, now time.Time) ([]store.Subscription, error)
	SetEntitlement(ctx context.Context, codeID, ent string) error
	SetAllEntitlements(ctx context.Context, ent string) (int, error)
	Payments(ctx context.Context, f store.PaymentFilter) ([]store.Payment, error)
	Subscribers(ctx context.Context, activeOnly bool, now time.Time, limit int) ([]store.Subscription, error)
	RevokeSubscription(ctx context.Context, user, planID int64) error
	CreatePlan(ctx context.Context, p pay.Plan) (pay.Plan, error)
	UpdatePlan(ctx context.Context, p pay.Plan) (pay.Plan, error)
	DeletePlan(ctx context.Context, id int64) error
}

func (b *Bot) pays() (payStore, bool) { return storeAs[payStore](b) }

// paywallState is the pending paywall of a slug.
func paywallState(slug string) pendingState {
	return pendingState{kind: pendingPaywall, slug: code.Slug(slug)}
}

// pendingPaywall remembers which code a user was trying to open while they
// pick a plan; it never consumes a message (the next text is a normal one).
var pendingPaywall = RegisterPending("pay_paywall", func(context.Context, *Bot, *tg.Message, pendingState) bool { return false })

func init() {
	RegisterEvidenceProvider(EvidenceProvider{Name: "pay", Order: 20, Run: payEvidence})
	// pre_checkout_query must be requested explicitly; the Stars sniffer
	// (internal/stars) handles it, this entry makes allowed_updates include it.
	RegisterUpdateHandler(UpdateHandler{Name: "pay.precheckout", Allowed: []string{"pre_checkout_query"}, Run: func(context.Context, *Bot, tg.Update) bool { return false }})
}

// payEvidence sets Entitled from the bot's own subscription tables. A code
// that names no entitlement never reaches the database. When the store cannot
// be read the user is NOT entitled and the gate says "try again" is not
// possible here, so the answer is the fail-closed one: not entitled.
func payEvidence(ctx context.Context, b *Bot, c code.Code, user int64, ev *gate.Evidence) bool {
	if c.Gates.Entitlement == "" {
		return false
	}
	ent, ok, err := pay.ParseEntitlement(c.Gates.Entitlement)
	if err != nil || !ok {
		return false // an unreadable requirement is never satisfied
	}
	ps, have := b.pays()
	if !have {
		return false
	}
	now := b.now()
	held, err := ps.HasEntitlement(ctx, user, ent.PlanID, now) // PlanID 0 = any plan
	if err != nil {
		b.log.Warn("entitlement check", "user", user, "err", err)
		return true
	}
	if held {
		ev.Entitled = true
		return false
	}
	// Free quota: the first N deliveries (to this user, across the bot) are free.
	if s := paySvc(); s != nil {
		if st, _ := s.Settings(ctx); st.FreeQuota > 0 {
			if n, err := ps.UserDeliveryTotal(ctx, user); err == nil && n < st.FreeQuota {
				ev.Entitled = true
			}
		}
	}
	return false
}

// paywall is called when the gate says "entitlement required". It offers the
// plans that unlock the code and returns true; false means the old plain
// message should be shown (no payment service, or nothing for sale).
func (b *Bot) paywall(ctx context.Context, chatID, editMessage, user int64, c code.Code) bool {
	svc, ps := paySvc(), payStore(nil)
	if p, ok := b.pays(); ok {
		ps = p
	}
	if svc == nil || ps == nil {
		return false
	}
	ent, ok, err := pay.ParseEntitlement(c.Gates.Entitlement)
	if err != nil || !ok {
		return false
	}
	plans, err := b.sellablePlans(ctx, svc, ps, ent)
	if err != nil || len(plans) == 0 {
		return false
	}
	b.setPending(ctx, user, pendingState{kind: pendingPaywall, slug: entryOf(ctx, c)})
	b.sayKey(ctx, chatID, editMessage, texts.KeyEntitlement, b.planKeyboard(ctx, plans, "u:x"))
	return true
}

// sellablePlans are the active plans that match ent and have at least one
// payment method the user could use.
func (b *Bot) sellablePlans(ctx context.Context, svc *payment.Service, ps payStore, ent pay.Entitlement) ([]pay.Plan, error) {
	all, err := ps.Plans(ctx, true)
	if err != nil {
		return nil, err
	}
	var out []pay.Plan
	for _, p := range all {
		if !ent.Any && ent.PlanID != 0 && p.ID != ent.PlanID {
			continue
		}
		ms, err := svc.Methods(ctx, p)
		if err != nil {
			return nil, err
		}
		if len(ms) > 0 {
			out = append(out, p)
		}
	}
	return out, nil
}

// planKeyboard is one button per plan (name, price, days) and a way back. back
// is where «بازگشت» goes; a user with no screen to return to passes u:x.
func (b *Bot) planKeyboard(ctx context.Context, plans []pay.Plan, back string) *tg.InlineKeyboardMarkup {
	var rows [][]ui.Btn
	for _, p := range plans {
		label := fmt.Sprintf("%s — %s — %s", p.Title, payment.Money(p.PriceMinor, p.Currency), faDays(p.DurationDays))
		rows = append(rows, []ui.Btn{ui.Cb(label, fmt.Sprintf("pay:p:%d", p.ID))})
	}
	rows = append(rows, b.backRow(ctx, back))
	return rowsKB(rows...)
}

func esc(s string) string { return html.EscapeString(s) }

func trimArgs(s string) []string { return strings.Fields(s) }
