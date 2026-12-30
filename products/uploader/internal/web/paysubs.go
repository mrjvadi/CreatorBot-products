package web

import (
	"net/http"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
)

// registerSubscribers is who holds a plan, and giving or ending one by hand.
func registerSubscribers(h *Handler, mux *http.ServeMux, ps payWebStore, svc *payment.Service) {
	mux.HandleFunc("GET /api/subscribers", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageUsers) {
			return
		}
		now := h.now()
		list, err := ps.Subscribers(r.Context(), r.URL.Query().Get("active") == "1", now, 200)
		if err != nil {
			h.payError(w, "list subscribers", err)
			return
		}
		out := make([]subscriberView, 0, len(list))
		for _, s := range list {
			out = append(out, subscriberView{TelegramID: s.TelegramID, PlanID: s.PlanID, PlanTitle: s.PlanTitle, StartsAt: s.StartsAt, ExpiresAt: s.ExpiresAt, Lifetime: pay.IsForever(s.ExpiresAt), Active: s.ExpiresAt.After(now)})
		}
		reply(w, http.StatusOK, map[string]any{"subscribers": out})
	})
	mux.HandleFunc("POST /api/subscribers", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageUsers) {
			return
		}
		var in struct {
			TelegramID int64 `json:"telegram_id"`
			PlanID     int64 `json:"plan_id"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.TelegramID <= 0 || in.PlanID <= 0 {
			fail(w, http.StatusBadRequest, "Check the values: user id and plan are required")
			return
		}
		p, err := svc.Grant(r.Context(), in.TelegramID, in.PlanID, adminOf(r).TelegramID)
		if err != nil {
			h.payError(w, "grant plan", err)
			return
		}
		reply(w, http.StatusCreated, viewPayment(p))
	})
	mux.HandleFunc("DELETE /api/subscribers/{user}/{plan}", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageUsers) {
			return
		}
		u, ok1 := pathID(w, r, "user")
		if !ok1 {
			return
		}
		p, ok2 := pathID(w, r, "plan")
		if !ok2 {
			return
		}
		if err := ps.RevokeSubscription(r.Context(), u, p); err != nil {
			h.payError(w, "revoke", err)
			return
		}
		reply(w, http.StatusOK, map[string]bool{"ok": true})
	})

}
