package bot

import (
	"context"
	"errors"
	"fmt"
	"github.com/mrjvadi/products/kit/bottext"
	"maps"
	"slices"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/botkit"

	"github.com/mrjvadi/products/kit/referral"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// The questions of the discount code and the composed plan.
const (
	flowCode       = "code"
	flowCustomGB   = "custom_gb"
	flowCustomDays = "custom_days"
)

type codeQuestion struct {
	Order int64 `json:"order"`
}

type customQuestion struct {
	Location int `json:"loc"`
	GB       int `json:"gb"`
}

// offers is the home row of the free trial and the invitation, as far as they
// are switched on.
func (b *Bot) offers(ctx context.Context, cfg settings.Values) []bottext.Slot {
	var out []bottext.Slot
	if cfg.Sales.Trial.Active() {
		out = append(out, b.btn(ctx, "menu.trial", "tr"))
	}
	if cfg.Sales.Referral.Active() {
		out = append(out, b.btn(ctx, "menu.referral", "rf"))
	}
	return out
}

func (b *Bot) giveTrial(r req) {
	b.show(r, nil, say("pay.working"))
	_, err := b.sales.GiveTrial(r.ctx, r.user)
	answer := func(key string) {
		screen := ""
		if key == "trial.done" {
			screen = "trial"
		}
		b.show(r, b.mineKb(r.ctx, screen), say(key))
	}
	switch {
	case err == nil:
		answer("trial.done")
	case errors.Is(err, store.ErrTrialUsed):
		answer("trial.used")
	case errors.Is(err, sales.ErrTrialOff):
		answer("trial.off")
	case errors.Is(err, sales.ErrNoStock):
		answer("trial.no_stock")
	case errors.Is(err, sales.ErrTrialFailed):
		b.log.Warn("trial not made", "user", r.user, "err", err)
		answer("trial.failed")
	default:
		b.oops(r, err)
	}
}

func (b *Bot) referral(r req) {
	cfg := b.cfgValues(r.ctx).Sales.Referral
	back := b.homeKb(r.ctx, "referral")
	if !cfg.Active() {
		b.show(r, b.homeKb(r.ctx, ""), say("referral.off"))
		return
	}
	invited, err := b.st.ReferralCount(r.ctx, r.user)
	if err != nil {
		b.oops(r, err)
		return
	}
	earned, err := b.st.ReferralEarned(r.ctx, r.user)
	if err != nil {
		b.oops(r, err)
		return
	}
	link := referral.Link(b.cfg.Username, r.user)
	parts := []part{say("referral.card", "percent", botcopy.Percent(r.ctx, int64(cfg.Percent)), "link", link, "invited", lang.Printer(r.ctx).Int(int64(invited)))}
	for _, c := range slices.Sorted(maps.Keys(earned)) {
		parts = append(parts, say("referral.earned", "amount", texts.Money(r.ctx, earned[c], c)))
	}
	b.show(r, back, parts...)
}

func (b *Bot) askCode(r req, o store.Order) {
	if err := b.flows.Set(r.ctx, r.user, flowCode, codeQuestion{Order: o.ID}); err != nil {
		b.oops(r, err)
		return
	}
	b.show(r, b.backKb(r.ctx, "code", fmt.Sprintf("y:b:%d", o.ID)), say("code.ask"))
}

// onCode tries the typed code on the order; a refused code leaves the question
// open for another try.
func (b *Bot) onCode(r req, f botkit.Flow, text string) {
	var q codeQuestion
	if err := f.Decode(&q); err != nil {
		b.home(r)
		return
	}
	back := b.backKb(r.ctx, "", fmt.Sprintf("y:b:%d", q.Order))
	o, err := b.sales.ApplyCode(r.ctx, q.Order, r.user, text)
	switch {
	case err == nil:
		_ = b.flows.Clear(r.ctx, r.user)
		b.showOrder(r, o)
	case isErr(err, store.ErrCodeTooMany):
		_ = b.flows.Clear(r.ctx, r.user)
		b.show(r, back, say("code.too_many"))
	case store.IsCodeRefusal(err):
		b.show(r, back, say(sales.CodeRefusal(err)))
	case isErr(err, store.ErrConflict, store.ErrNotFound):
		_ = b.flows.Clear(r.ctx, r.user)
		b.show(r, b.homeKb(r.ctx, ""), say("code.closed"))
	default:
		b.oops(r, err)
	}
}

// customButtonShown: composed plans are sold and this location can make them.
func (b *Bot) customButtonShown(r req, loc int) bool {
	if !b.cfgValues(r.ctx).Sales.Custom.Active() {
		return false
	}
	ok, err := b.sales.ComposableAt(r.ctx, loc)
	if err != nil {
		b.log.Warn("composed plans unavailable", "err", err)
	}
	return ok
}

func (b *Bot) askCustomGB(r req, loc int) {
	plan, active, err := b.sales.CustomPlan(r.ctx)
	switch {
	case err != nil:
		b.oops(r, err)
		return
	case !active:
		b.show(r, b.backKb(r.ctx, "", "b:l"), say("custom.off"))
		return
	}
	if err := b.flows.Set(r.ctx, r.user, flowCustomGB, customQuestion{Location: loc}); err != nil {
		b.oops(r, err)
		return
	}
	b.show(r, b.backKb(r.ctx, "custom", fmt.Sprintf("b:p:%d", loc)), between(r.ctx, "custom.ask_gb", plan.GBMin, plan.GBMax))
}

// between is a question or a refusal that names the allowed numbers.
func between(ctx context.Context, key string, lo, hi int) part {
	p := lang.Printer(ctx)
	return say(key, "min", p.Int(int64(lo)), "max", p.Int(int64(hi)))
}

// customAnswer reads a typed number of the composed plan's questions.
func (b *Bot) customAnswer(r req, f botkit.Flow, text string) (customQuestion, settings.Custom, int, bool) {
	var q customQuestion
	plan, active, err := b.sales.CustomPlan(r.ctx)
	if err != nil || !active || f.Decode(&q) != nil {
		b.home(r)
		return q, plan, 0, false
	}
	n, ok := parseAmount(strings.TrimSpace(text))
	if !ok || n > settings.MaxGB {
		n = 0 // out of every bound: asked again
	}
	return q, plan, int(n), true
}

func (b *Bot) onCustomGB(r req, f botkit.Flow, text string) {
	q, plan, gb, ok := b.customAnswer(r, f, text)
	if !ok {
		return
	}
	if gb < plan.GBMin || gb > plan.GBMax {
		b.show(r, nil, between(r.ctx, "custom.range", plan.GBMin, plan.GBMax))
		return
	}
	q.GB = gb
	if err := b.flows.Set(r.ctx, r.user, flowCustomDays, q); err != nil {
		b.oops(r, err)
		return
	}
	b.show(r, nil, between(r.ctx, "custom.ask_days", plan.DaysMin, plan.DaysMax))
}

func (b *Bot) onCustomDays(r req, f botkit.Flow, text string) {
	q, plan, days, ok := b.customAnswer(r, f, text)
	if !ok {
		return
	}
	if days < plan.DaysMin || days > plan.DaysMax {
		b.show(r, nil, between(r.ctx, "custom.range", plan.DaysMin, plan.DaysMax))
		return
	}
	_ = b.flows.Clear(r.ctx, r.user)
	o, err := b.sales.StartCustom(r.ctx, r.user, q.Location, q.GB, days, fmt.Sprintf("%d:%d", r.user, b.now().UnixNano()))
	back := b.backKb(r.ctx, "", "b:l")
	switch {
	case err == nil:
		b.showOrder(r, o)
	case isErr(err, sales.ErrNoStock):
		b.show(r, back, say("custom.no_stock"))
	case isErr(err, sales.ErrNotSold, sales.ErrAmount):
		b.show(r, back, say("custom.not_sold"))
	default:
		b.oops(r, err)
	}
}
