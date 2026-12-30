package web

// The texts page: every message and button a customer reads, edited through
// the kit's /api/texts routes. Needs settings; every change is audited.

import (
	"context"
	"net/http"

	"github.com/mrjvadi/products/kit/bottext"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/vpn/internal/admin"
)

func (h *Handler) textRoutes(m router) {
	texts := http.NewServeMux()
	err := h.Words.Routes(texts, bottext.Access{
		Can:   func(r *http.Request) bool { return adminOf(r).Can(admin.Settings) },
		Actor: func(r *http.Request) int64 { return adminOf(r).TelegramID },
		Audit: h.auditTexts,
	})
	if err != nil {
		h.Log.Error("texts page", "err", err)
		return
	}
	for _, p := range []string{"GET /api/texts", "PUT /api/texts", "DELETE /api/texts/{key}",
		"POST /api/texts/preview", "GET /api/texts/{key}/history", "POST /api/texts/{key}/restore"} {
		m.Handle(p, h.gated(admin.Settings, texts)) // refuses in Persian, as the rest of the panel
	}
}

// auditTexts keeps who changed a text, and from what to what.
func (h *Handler) auditTexts(ctx context.Context, actor int64, entries []bottext.AuditEntry) {
	for _, e := range entries {
		action := "bottext.set"
		if e.New.Value == nil && !e.New.Hidden {
			action = "bottext.reset"
		}
		detail := map[string]any{"old": e.Old.Value, "new": e.New.Value, "hidden": e.New.Hidden}
		if err := h.Store.Audit(ctx, actor, action, "text:"+e.Key, detail); err != nil {
			h.Log.Error("audit line lost", "action", action, "text", e.Key, "err", err)
		}
	}
}

// langRoutes mounts /api/lang, the bot's language (kit/lang).
func (h *Handler) langRoutes(m router) {
	sub := http.NewServeMux()
	err := h.Lang.Routes(sub, kitlang.Access{
		Can: func(r *http.Request) bool { return adminOf(r).Can(admin.Settings) },
		Audit: func(r *http.Request, key, value string) {
			h.audit(r, "lang.set", key, map[string]any{"value": value})
		},
	})
	if err != nil {
		h.Log.Error("language settings", "err", err)
		return
	}
	m.Handle("GET /api/lang", sub)
	m.Handle("PUT /api/lang", sub)
}
