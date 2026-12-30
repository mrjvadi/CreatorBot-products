package web

import (
	"context"
	"net/http"
	"strings"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/payments/payhttp"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/lang"
	"github.com/mrjvadi/products/uploader/internal/payment"
)

// ExtPublicURL is the Options.Ext key of the bot's public https address
// (string), for the bank-SMS address the payment pages show.
const ExtPublicURL = "public_url"

type langKey struct{}

// withLang remembers the caller's language for the texts the server sends.
func withLang(ctx context.Context, r *http.Request) context.Context {
	code := kitlang.Default
	if strings.HasPrefix(r.Header.Get("Accept-Language"), "en") {
		code = "en"
	}
	return context.WithValue(ctx, langKey{}, code)
}

func payText(ctx context.Context, key string) string {
	code, _ := ctx.Value(langKey{}).(string)
	return lang.Pay().Printer(code).T(key)
}

func init() { registrars = append(registrars, registerPayEngine) }

// registerPayEngine mounts the shared payment pages' routes: the engine's
// methods, cards, payments and deposits under /api/pay.
func registerPayEngine(h *Handler, mux *http.ServeMux) {
	svc, ok := ext[*payment.Service](h, ExtPayments)
	if !ok || svc.Engine() == nil {
		return
	}
	public, _ := ext[string](h, ExtPublicURL)
	a := &payhttp.Admin{
		Engine:    svc.Engine(),
		Allow:     func(r *http.Request, p payhttp.Perm) bool { return payAllows(adminOf(r), p) },
		Actor:     func(r *http.Request) int64 { return adminOf(r).TelegramID },
		Text:      payText,
		PublicURL: public,
		Switches: func(ctx context.Context) map[string]bool {
			return map[string]bool{
				payments.FeatureOnline: svc.Switched(ctx, payments.FeatureOnline),
				payments.FeatureSMS:    svc.Switched(ctx, payments.FeatureSMS),
				payments.FeatureAuto:   svc.Switched(ctx, payments.FeatureAuto),
			}
		},
		Changed: svc.PanelChanged,
		Log:     h.log,
	}
	a.Register(mux, "/api/pay")
}

// payAllows maps the uploader's rights onto the payment pages: seeing needs
// either, deciding a payment needs the users right, changing how people pay
// needs the settings right.
func payAllows(who admin.Admin, p payhttp.Perm) bool {
	switch p {
	case payhttp.View:
		return who.Can(admin.ManageUsers) || who.Can(admin.ManageSettings)
	case payhttp.Review:
		return who.Can(admin.ManageUsers)
	}
	return who.Can(admin.ManageSettings)
}

// refundPayment gives a Stars payment back through Telegram.
func (h *Handler) refundPayment(svc *payment.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageUsers) {
			return
		}
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		p, changed, err := svc.Refund(r.Context(), id, adminOf(r).TelegramID)
		if err != nil {
			h.payError(w, "refund payment", err)
			return
		}
		reply(w, http.StatusOK, map[string]any{"payment": viewPayment(p), "changed": changed})
	}
}

// registerFreeQuota is the one plain setting of the paywall.
func registerFreeQuota(h *Handler, mux *http.ServeMux, svc *payment.Service) {
	answer := func(w http.ResponseWriter, r *http.Request) {
		st, err := svc.Settings(r.Context())
		if err != nil {
			h.payError(w, "read free quota", err)
			return
		}
		reply(w, http.StatusOK, map[string]int{"free_quota": st.FreeQuota})
	}
	mux.HandleFunc("GET /api/settings/free-quota", func(w http.ResponseWriter, r *http.Request) {
		if h.require(w, r, admin.ManageSettings) {
			answer(w, r)
		}
	})
	mux.HandleFunc("PUT /api/settings/free-quota", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		var in struct {
			FreeQuota int `json:"free_quota"`
		}
		if !decode(w, r, &in) {
			return
		}
		if err := svc.SaveSettings(r.Context(), payment.SettingsPatch{FreeQuota: &in.FreeQuota}); err != nil {
			h.payError(w, "save free quota", err)
			return
		}
		answer(w, r)
	})
}
