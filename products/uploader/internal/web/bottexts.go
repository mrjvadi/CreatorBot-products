package web

import (
	"context"
	"net/http"

	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/botcopy"
)

// The texts page: every message and button an end user reads, edited through
// the kit's /api/texts routes. Needs settings; every change is audited.

func init() { registrars = append(registrars, registerBotTexts) }

type textAuditor interface {
	AuditTexts(ctx context.Context, actor int64, action, key string)
}

func registerBotTexts(h *Handler, mux *http.ServeMux) {
	book := h.texts
	if book == nil {
		made, err := botcopy.New(h.store, botcopy.Options{Log: h.log, BotName: h.username})
		if err != nil {
			h.log.Error("texts page", "err", err)
			return
		}
		book = made
	}
	err := book.Routes(mux, bottext.Access{
		Can:   func(r *http.Request) bool { return adminOf(r).Can(admin.ManageSettings) },
		Actor: func(r *http.Request) int64 { return adminOf(r).TelegramID },
		Audit: h.auditTexts,
	})
	if err != nil {
		h.log.Error("texts page", "err", err)
	}
}

func (h *Handler) auditTexts(ctx context.Context, actor int64, entries []bottext.AuditEntry) {
	a, ok := storeAs[textAuditor](h)
	for _, e := range entries {
		action := "bottext.set"
		if e.New.Value == nil && !e.New.Hidden {
			action = "bottext.reset"
		}
		if !ok {
			h.log.Info("texts changed", "actor", actor, "action", action, "key", e.Key)
			continue
		}
		a.AuditTexts(ctx, actor, action, e.Key)
	}
}
