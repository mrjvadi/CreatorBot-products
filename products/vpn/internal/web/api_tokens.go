package web

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/apitoken"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const maxTokenDays = 3650

type tokenView struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	Perms      []string   `json:"perms"`
	ReadOnly   bool       `json:"read_only"`
	CreatedBy  int64      `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

func viewToken(t store.APIToken) tokenView {
	return tokenView{t.ID, t.Name, t.Prefix, panelapi.List(t.Perms), t.ReadOnly, t.CreatedBy, t.CreatedAt, t.ExpiresAt, t.LastUsedAt}
}

// listTokens answers the live tokens and what the guide page shows: the
// address, whether it is switched on and the endpoints.
func (h *Handler) listTokens(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Admins) {
		return
	}
	list, err := h.Store.APITokens(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := make([]tokenView, 0, len(list))
	for _, t := range list {
		out = append(out, viewToken(t))
	}
	base := ""
	if h.APIOn && h.PublicURL != "" {
		base = strings.TrimRight(h.PublicURL, "/") + apiPrefix
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out, "base_url": base, "scopes": apitoken.Scopes(),
		"endpoints": h.endpointViews(panelLang(w))})
}

type tokenBody struct {
	Name     string   `json:"name"`
	Perms    []string `json:"perms"`
	ReadOnly bool     `json:"read_only"`
	Days     int      `json:"days"` // 0 = no expiry
}

// createToken makes a token and answers its secret, this once.
func (h *Handler) createToken(w http.ResponseWriter, r *http.Request) {
	var b tokenBody
	if !h.require(w, r, admin.Admins) || !decode(w, r, &b) {
		return
	}
	name := strings.TrimSpace(b.Name)
	switch {
	case name == "" || len([]rune(name)) > 64:
		badField(w, "name", lang.M("web.tokens.name"))
		return
	case b.Days < 0 || b.Days > maxTokenDays:
		badField(w, "days", lang.M("web.tokens.lifetime"))
		return
	case !apitoken.May(adminOf(r), b.Perms):
		fail(w, http.StatusForbidden, "cannot_grant", lang.M("web.tokens.scopes"))
		return
	}
	plain, shown, hash, err := apitoken.New()
	if err != nil {
		h.storeErr(w, err)
		return
	}
	in := store.NewAPIToken{Name: name, Prefix: shown, Hash: hash, Perms: b.Perms, ReadOnly: b.ReadOnly, CreatedBy: adminOf(r).TelegramID}
	if b.Days > 0 {
		at := h.Now().AddDate(0, 0, b.Days)
		in.ExpiresAt = &at
	}
	t, err := h.Store.CreateAPIToken(r.Context(), in)
	if errors.Is(err, store.ErrConflict) {
		fail(w, http.StatusConflict, "too_many", lang.M("web.tokens.limit"))
		return
	}
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "token.create", idTarget64("token", t.ID), map[string]any{"name": name, "perms": b.Perms, "read_only": b.ReadOnly})
	w.Header().Set("Cache-Control", "no-store")
	panelapi.Reply(w, http.StatusCreated, map[string]any{"token": viewToken(t), "secret": plain})
}

func (h *Handler) revokeToken(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Admins) {
		return
	}
	id, ok := panelapi.PathID(w, r)
	if !ok {
		return
	}
	if err := h.Store.RevokeAPIToken(r.Context(), id, h.Now()); err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "token.revoke", idTarget64("token", id), nil)
	panelapi.Reply(w, http.StatusOK, map[string]bool{"ok": true})
}
