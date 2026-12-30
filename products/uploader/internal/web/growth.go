package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/referral"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

// Discount codes, invitations and the switches of both. The routes are
// kit/discount's, kit/referral's and kit/features'.

func init() { registrars = append(registrars, registerGrowth) }

// referralSettings reads and writes the program's two settings together.
type referralSettings interface {
	SettingsByKeys(ctx context.Context, keys []string) (map[string]string, error)
	SetSettings(ctx context.Context, values map[string]string) error
}

func registerGrowth(h *Handler, mux *http.ServeMux) {
	if codes, ok := storeAs[discount.Admin](h); ok {
		h.discountRoutes(codes, mux)
	}
	settings, ok := storeAs[switches.Settings](h)
	if !ok {
		return
	}
	report, okReport := storeAs[referral.Report](h)
	batch, okBatch := storeAs[referralSettings](h)
	if okReport && okBatch {
		h.referralRoutes(report, batch, mux)
	}
	sw, err := switches.New(settings, h.log)
	if err != nil {
		panic(err) // the catalogue is fixed and tested
	}
	features.Routes(mux, features.HTTP{
		Service: sw,
		Allow:   func(r *http.Request) bool { return adminOf(r).Can(admin.ManageSettings) },
		Audit: func(r *http.Request, key, value string) {
			h.log.Info("feature changed", "actor", adminOf(r).TelegramID, "feature", key, "value", value)
			if svc, ok := ext[*payment.Service](h, ExtPayments); ok {
				svc.SwitchesChanged(r.Context())
			}
		},
	})
}

func (h *Handler) allow(p admin.Permission) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool { return h.require(w, r, p) }
}

func (h *Handler) discountRoutes(codes discount.Admin, mux *http.ServeMux) {
	discount.HTTP{
		Codes: codes, Allow: h.allow(admin.ManageSettings), Decode: decode, Conflict: store.ErrConflict,
		Fail: func(w http.ResponseWriter, status int, _, message, _ string) { fail(w, status, message) },
		StoreError: func(w http.ResponseWriter, err error) {
			if errors.Is(err, store.ErrConflict) {
				fail(w, http.StatusConflict, "This code already exists")
				return
			}
			h.payError(w, "discounts", err)
		},
		Currency: func(c string) bool { return pay.Currency(c).Valid() },
		Audit: func(r *http.Request, action string, id int, _ map[string]any) {
			h.log.Info("discount codes changed", "actor", adminOf(r).TelegramID, "action", action, "code_id", id)
		},
	}.Register(mux)
}

func (h *Handler) referralRoutes(report referral.Report, st referralSettings, mux *http.ServeMux) {
	referral.HTTP{
		Report: report, AllowSettings: h.allow(admin.ManageSettings), AllowMoney: h.allow(admin.ManageUsers),
		Decode:     decode,
		StoreError: func(w http.ResponseWriter, err error) { h.payError(w, "referral", err) },
		Read: func(w http.ResponseWriter, r *http.Request) (referral.Settings, bool) {
			rows, err := st.SettingsByKeys(r.Context(), []string{referral.KeyOn, referral.KeyPercent})
			if err != nil {
				h.payError(w, "referral", err)
				return referral.Settings{}, false
			}
			return referral.Parse(rows), true
		},
		Save: func(w http.ResponseWriter, r *http.Request, s referral.Settings) bool {
			return h.saveReferral(w, r, st, s)
		},
	}.Register(mux)
}

// saveReferral validates and stores the program; off may keep any percentage.
func (h *Handler) saveReferral(w http.ResponseWriter, r *http.Request, st referralSettings, s referral.Settings) bool {
	if s.Percent < 0 || s.Percent > referral.MaxPercent || (s.Enabled && s.Percent == 0) {
		fail(w, http.StatusBadRequest, "The percentage must be between 1 and 50")
		return false
	}
	on := features.ValueOff
	if s.Enabled {
		on = features.ValueOn
	}
	err := st.SetSettings(r.Context(), map[string]string{referral.KeyPercent: strconv.Itoa(s.Percent), referral.KeyOn: on})
	if err != nil {
		h.payError(w, "referral", err)
		return false
	}
	h.log.Info("referral changed", "actor", adminOf(r).TelegramID, "enabled", s.Enabled, "percent", s.Percent)
	return true
}
