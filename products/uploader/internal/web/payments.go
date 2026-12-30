package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Lane P: selling paid access with the renter's own gateways. Every action is
// also a bot command (internal/bot/cmd_pay.go); both go through
// payment.Service and the same store methods.
//
//	GET    /api/plans                      plans (read: any of settings, codes, users)
//	POST   /api/plans                      create          (settings)
//	PUT    /api/plans/{id}                 edit / on-off   (settings)
//	DELETE /api/plans/{id}                                 (settings)
//	GET    /api/payments/{id}/receipt      the receipt image a card payer sent (users)
//	POST   /api/payments/{id}/refund       give a Stars payment back (users)
//	GET    /api/subscribers?active=1                       (users)
//	POST   /api/subscribers                {telegram_id, plan_id}  grant (users)
//	DELETE /api/subscribers/{user}/{plan}                  revoke (users)
//	GET    /api/settings/free-quota        files free before the paywall (settings)
//	PUT    /api/settings/free-quota        (settings)
//	       /api/pay/…                      methods, payments, deposits (kit/payments/payhttp)
//	PUT    /api/codes/{slug}/paywall       {entitlement}   (codes)
//	PUT    /api/paywall                    {entitlement}   every code (codes)
//
// Errors are fixed English sentences the panel translates.

// ExtPayments is the Options.Ext key of the *payment.Service.
const ExtPayments = "payments"

// ExtReceipts is the Options.Ext key of the ReceiptSource that fetches a
// receipt file from Telegram. The bot token never leaves the server: the panel
// asks this route, which downloads and streams the picture.
const ExtReceipts = "receipts"

// ReceiptSource downloads a file the bot can see (tgfiles.Client implements it).
type ReceiptSource interface {
	Download(ctx context.Context, fileID string, max int64) ([]byte, error)
}

// maxReceiptBytes caps what the receipt route will fetch and relay.
const maxReceiptBytes = 5 << 20

type payWebStore interface {
	Plans(ctx context.Context, onlyActive bool) ([]pay.Plan, error)
	Plan(ctx context.Context, id int64) (pay.Plan, error)
	CreatePlan(ctx context.Context, p pay.Plan) (pay.Plan, error)
	UpdatePlan(ctx context.Context, p pay.Plan) (pay.Plan, error)
	DeletePlan(ctx context.Context, id int64) error
	Payment(ctx context.Context, id int64) (store.Payment, error)
	Subscribers(ctx context.Context, activeOnly bool, now time.Time, limit int) ([]store.Subscription, error)
	RevokeSubscription(ctx context.Context, user, planID int64) error
	SetEntitlement(ctx context.Context, codeID, ent string) error
	SetAllEntitlements(ctx context.Context, ent string) (int, error)
}

func init() { registrars = append(registrars, registerPayments) }

type subPlanView struct {
	ID           int64  `json:"id"`
	Title        string `json:"title"`
	Price        string `json:"price"`
	PriceMinor   int64  `json:"price_minor"`
	Currency     string `json:"currency"`
	DurationDays int    `json:"duration_days"` // 0: a lifetime plan
	Lifetime     bool   `json:"lifetime"`
	Active       bool   `json:"active"`
	SortOrder    int    `json:"sort_order"`
}

func viewPlan(p pay.Plan) subPlanView {
	return subPlanView{ID: p.ID, Title: p.Title, Price: pay.FormatPrice(p.PriceMinor, p.Currency), PriceMinor: p.PriceMinor,
		Currency: string(p.Currency), DurationDays: p.DurationDays, Lifetime: p.Lifetime(), Active: p.Active, SortOrder: p.SortOrder}
}

type paymentView struct {
	ID         int64  `json:"id"`
	TelegramID int64  `json:"telegram_id"`
	PlanID     int64  `json:"plan_id"`
	PlanTitle  string `json:"plan_title"`
	// Kind is what the payment buys: plan, topup, series or episode; Subject is
	// the title shown for the last three.
	Kind              string     `json:"kind"`
	Subject           string     `json:"subject,omitempty"`
	Method            string     `json:"method"`
	Currency          string     `json:"currency"`
	Amount            string     `json:"amount"`
	Status            string     `json:"status"`
	AwaitingReference bool       `json:"awaiting_reference"`
	Reference         string     `json:"reference"`
	HasReceipt        bool       `json:"has_receipt"`
	CreatedAt         time.Time  `json:"created_at"`
	DecidedBy         int64      `json:"decided_by,omitempty"`
	DecidedAt         *time.Time `json:"decided_at,omitempty"`
	// DiscountCode and Discount are the code the buyer used and what it took
	// off; Amount is what was charged.
	DiscountCode string `json:"discount_code,omitempty"`
	Discount     string `json:"discount,omitempty"`
	// CodeLapsed: the money arrived after the code's time was up.
	CodeLapsed bool `json:"code_lapsed,omitempty"`
}

func viewPayment(p store.Payment) paymentView {
	v := paymentView{ID: p.ID, TelegramID: p.TelegramID, PlanID: p.PlanID, PlanTitle: p.PlanTitle, Kind: string(p.Kind), Subject: p.Subject, Method: string(p.Method),
		Currency: string(p.Currency), Amount: pay.FormatPrice(p.AmountMinor, p.Currency), Status: string(p.Status),
		AwaitingReference: p.Status == pay.Pending && p.Method.Manual() && p.ExternalRef == "",
		Reference:         p.ExternalRef, HasReceipt: p.ReceiptFileID != "", CreatedAt: p.CreatedAt, DecidedBy: p.DecidedBy}
	if p.DiscountCode != "" {
		v.DiscountCode, v.Discount, v.CodeLapsed = p.DiscountCode, pay.FormatPrice(p.Discount, p.Currency), p.CodeLapsed
	}
	if v.HasReceipt {
		v.Reference = "" // "photo:<id>" is bookkeeping, not something to read
	}
	if !p.DecidedAt.IsZero() {
		t := p.DecidedAt
		v.DecidedAt = &t
	}
	return v
}

type subscriberView struct {
	TelegramID int64     `json:"telegram_id"`
	PlanID     int64     `json:"plan_id"`
	PlanTitle  string    `json:"plan_title"`
	StartsAt   time.Time `json:"starts_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	Lifetime   bool      `json:"lifetime"` // never expires; expires_at is then a far-future marker
	Active     bool      `json:"active"`
}

type planIn struct {
	Title        string `json:"title"`
	Price        string `json:"price"`
	Currency     string `json:"currency"`
	DurationDays int    `json:"duration_days"`
	Lifetime     bool   `json:"lifetime"` // true (or duration_days 0): the plan never ends
	Active       bool   `json:"active"`
	SortOrder    int    `json:"sort_order"`
}

func (h *Handler) payError(w http.ResponseWriter, op string, err error) {
	switch {
	case errors.Is(err, store.ErrNoKey), errors.Is(err, secretbox.ErrNoKey):
		fail(w, http.StatusServiceUnavailable, "The server has no encryption key, so gateway keys cannot be saved")
	case errors.Is(err, store.ErrNotFound), errors.Is(err, payment.ErrNotFound):
		fail(w, http.StatusNotFound, "not found")
	case errors.Is(err, store.ErrPlanInUse):
		fail(w, http.StatusConflict, "The plan is in use; switch it off instead")
	case errors.Is(err, store.ErrNotPending):
		fail(w, http.StatusConflict, "The payment was already decided")
	case errors.Is(err, store.ErrConflict):
		fail(w, http.StatusConflict, "This reference is already used by another payment")
	case errors.Is(err, pay.ErrInvalid), errors.Is(err, store.ErrInvalid):
		fail(w, http.StatusBadRequest, "Check the values: "+invalidText(err))
	default:
		h.log.Error(op, "err", err)
		fail(w, http.StatusBadGateway, "Something went wrong")
	}
}

// invalidText is the human part of a validation error (never a secret: the
// validators only echo shapes, not values).
func invalidText(err error) string {
	s := err.Error()
	for i := 0; i+2 < len(s); i++ {
		if s[i] == ':' && s[i+1] == ' ' {
			return s[i+2:]
		}
	}
	return s
}

func registerPayments(h *Handler, mux *http.ServeMux) {
	ps, ok := storeAs[payWebStore](h)
	if !ok {
		return
	}
	svc, ok := ext[*payment.Service](h, ExtPayments)
	if !ok {
		return
	}
	readPlans := func(w http.ResponseWriter, r *http.Request) bool {
		return h.requireAny(w, r, admin.ManageSettings, admin.ManageCodes, admin.ManageUsers)
	}

	mux.HandleFunc("GET /api/plans", func(w http.ResponseWriter, r *http.Request) {
		if !readPlans(w, r) {
			return
		}
		list, err := ps.Plans(r.Context(), false)
		if err != nil {
			h.payError(w, "list plans", err)
			return
		}
		out := make([]subPlanView, 0, len(list))
		for _, p := range list {
			out = append(out, viewPlan(p))
		}
		reply(w, http.StatusOK, map[string]any{"plans": out})
	})
	mux.HandleFunc("POST /api/plans", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		var in planIn
		if !decode(w, r, &in) {
			return
		}
		p, err := planFrom(in, 0)
		if err == nil {
			p, err = ps.CreatePlan(r.Context(), p)
		}
		if err != nil {
			h.payError(w, "create plan", err)
			return
		}
		reply(w, http.StatusCreated, viewPlan(p))
	})
	mux.HandleFunc("PUT /api/plans/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		var in planIn
		if !decode(w, r, &in) {
			return
		}
		p, err := planFrom(in, id)
		if err == nil {
			p, err = ps.UpdatePlan(r.Context(), p)
		}
		if err != nil {
			h.payError(w, "update plan", err)
			return
		}
		reply(w, http.StatusOK, viewPlan(p))
	})
	mux.HandleFunc("DELETE /api/plans/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		if err := ps.DeletePlan(r.Context(), id); err != nil {
			h.payError(w, "delete plan", err)
			return
		}
		reply(w, http.StatusOK, map[string]bool{"ok": true})
	})

	registerReceipts(h, mux, ps)
	registerSubscribers(h, mux, ps, svc)
	mux.HandleFunc("POST /api/payments/{id}/refund", h.refundPayment(svc))
	registerFreeQuota(h, mux, svc)

	registerPaywall(h, mux, ps)
}

func planFrom(in planIn, id int64) (pay.Plan, error) {
	cur := pay.Currency(in.Currency)
	price, err := pay.ParsePrice(in.Price, cur)
	if err != nil {
		return pay.Plan{}, err
	}
	days := in.DurationDays
	if in.Lifetime {
		days = pay.LifetimeDays
	}
	return pay.Plan{ID: id, Title: in.Title, PriceMinor: price, Currency: cur, DurationDays: days, Active: in.Active, SortOrder: in.SortOrder}, nil
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusNotFound, "not found")
		return 0, false
	}
	return id, true
}
