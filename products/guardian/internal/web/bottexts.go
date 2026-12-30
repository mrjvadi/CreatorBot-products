package web

import (
	"context"
	"net/http"

	"github.com/mrjvadi/products/kit/bottext"
	kitlang "github.com/mrjvadi/products/kit/lang"

	"github.com/mrjvadi/products/guardian/internal/admin"
)

// textRoutes mounts the kit's /api/texts: every message and button a person
// reads from the bot. Reading and writing need the texts permission.
func (h *Handler) textRoutes(m *http.ServeMux) error {
	return h.Words.Routes(m, bottext.Access{
		Can:   func(r *http.Request) bool { return adminOf(r).Can(admin.ManageTexts) },
		Actor: func(r *http.Request) int64 { return adminOf(r).TelegramID },
		Audit: h.auditTexts,
	})
}

// langRoutes mounts /api/lang, the bot's language. It takes the texts
// permission, like the words themselves.
func (h *Handler) langRoutes(m *http.ServeMux) error {
	return h.Lang.Routes(m, kitlang.Access{
		Can: func(r *http.Request) bool { return adminOf(r).Can(admin.ManageTexts) },
		Audit: func(r *http.Request, key, value string) {
			h.Log.Info("bot language changed", "actor", adminOf(r).TelegramID, "key", key, "value", value)
		},
	})
}

// auditTexts records who changed what. The wording before and after is kept in
// the texts' own history, so it stays out of the log.
func (h *Handler) auditTexts(_ context.Context, actor int64, entries []bottext.AuditEntry) {
	for _, e := range entries {
		h.Log.Info("bot text changed", "actor", actor, "key", e.Key, "reset", e.New.Value == nil && !e.New.Hidden)
	}
}
