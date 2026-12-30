package web

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/premium"
	"github.com/mrjvadi/products/promo/internal/store"
)

// PremiumChecker runs the premium test in a channel; *premium.Checker
// implements it.
type PremiumChecker interface {
	Check(ctx context.Context, chat int64) (premium.Result, error)
}

// Refusals says why the planner turned a running campaign away.
type Refusals interface {
	Why(campaign int32) string
}

func hasEmoji(b store.Banner) bool {
	if b.Content.HasCustomEmoji() {
		return true
	}
	return slices.ContainsFunc(b.Replies, func(r banner.Reply) bool { return r.Content.HasCustomEmoji() })
}

// fitsCampaigns refuses a banner whose stay is longer than the cycle of a
// campaign that uses it: that campaign would delete it first.
func (h *Handler) fitsCampaigns(ctx context.Context, id int32, sp banner.Spec) error {
	sp, err := sp.Normalize()
	if err != nil {
		return err
	}
	cs, err := h.Store.Campaigns(ctx)
	if err != nil {
		return err
	}
	b := banner.Banner{Lifetime: time.Duration(sp.LifetimeMinutes) * time.Minute}
	for _, c := range cs {
		if c.State != banner.Ended && slices.Contains(c.BannerIDs, id) {
			if err := banner.CheckLifetime(c.Campaign, b); err != nil {
				return err
			}
		}
	}
	return nil
}

// fitsBanners is the same rule from the campaign's side: every banner it shows
// must stay no longer than its cycle.
func (h *Handler) fitsBanners(ctx context.Context, sp banner.CampaignSpec) error {
	c := banner.Campaign{DeleteAfter: time.Duration(sp.DeleteAfterMins) * time.Minute}
	for _, id := range sp.Banners {
		b, err := h.Store.Banner(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue // the store refuses an unknown banner with its own answer
		}
		if err != nil {
			return err
		}
		if err := banner.CheckLifetime(c, b.Banner); err != nil {
			return err
		}
	}
	return nil
}

type premiumView struct {
	Checked   bool  `json:"checked"`
	Capable   bool  `json:"capable"`
	Chat      int64 `json:"chat_id"`
	CheckedAt int64 `json:"checked_at"`
}

func viewPremium(p store.Premium) premiumView {
	v := premiumView{Checked: p.Checked, Capable: p.Capable, Chat: p.Chat}
	if p.Checked {
		v.CheckedAt = p.CheckedAt.UnixMilli()
	}
	return v
}

func (h *Handler) premiumRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/premium", h.getPremium)
	m.HandleFunc("POST /api/premium/check", h.checkPremium)
}

func (h *Handler) getPremium(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Banners) {
		return
	}
	p, err := h.Store.PremiumState(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"premium": viewPremium(p)})
}

// checkPremium posts the test message into the chosen channel and answers what
// it found. A channel the bot cannot post in is the admin's to fix, so it
// answers 400; a Telegram failure is 502.
func (h *Handler) checkPremium(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Chat int64 `json:"chat_id"`
	}
	if !h.require(w, r, admin.Banners) || !panelapi.Decode(w, r, &in) {
		return
	}
	if h.Premium == nil {
		panelapi.Fail(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	res, err := h.Premium.Check(r.Context(), in.Chat)
	switch {
	case errors.Is(err, premium.ErrChannel):
		panelapi.Fail(w, http.StatusBadRequest, "channel_unusable")
		return
	case err != nil:
		h.Log.Warn("premium check failed", "err", err)
		panelapi.Fail(w, http.StatusBadGateway, "telegram")
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"premium": viewPremium(store.Premium{Checked: true, Capable: res.Capable, Chat: res.Chat, CheckedAt: res.CheckedAt}), "left": res.Left})
}
