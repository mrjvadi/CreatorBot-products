package web

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/store"
)

type permsView struct {
	Panels   bool `json:"panels"`
	Catalog  bool `json:"catalog"`
	Users    bool `json:"users"`
	Payments bool `json:"payments"`
	Stats    bool `json:"stats"`
	Settings bool `json:"settings"`
	Admins   bool `json:"admins"`
	ReadOnly bool `json:"read_only"`
}

func (p permsView) perms() admin.Perms { return admin.Perms(p) }

type adminView struct {
	TelegramID int64     `json:"telegram_id"`
	Owner      bool      `json:"owner"`
	Perms      permsView `json:"perms"`
}

func viewAdmin(a admin.Admin) adminView {
	return adminView{a.TelegramID, a.IsOwner, permsView(a.Effective(admin.Full()))}
}

func (h *Handler) listAdmins(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Admins) {
		return
	}
	as, err := h.Store.Admins(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := make([]adminView, 0, len(as))
	for _, a := range as {
		out = append(out, viewAdmin(a))
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) addAdmin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TelegramID int64     `json:"telegram_id"`
		Perms      permsView `json:"perms"`
	}
	if !h.require(w, r, admin.Admins) || !decode(w, r, &body) {
		return
	}
	if body.TelegramID <= 0 {
		badField(w, "telegram_id", lang.M("web.admins.bad_id"))
		return
	}
	if _, err := h.Store.Admin(r.Context(), body.TelegramID); err == nil {
		fail(w, http.StatusConflict, "exists", lang.M("web.admins.exists"))
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		h.storeErr(w, err)
		return
	}
	p := body.Perms.perms()
	if a, ok := h.apply(w, r, body.TelegramID, &p); ok {
		h.audit(r, "admin.add", "admin:"+strconv.FormatInt(a.TelegramID, 10), nil)
		panelapi.Reply(w, http.StatusCreated, map[string]any{"admin": viewAdmin(a)})
	}
}

// permsPatch changes only the permissions it names.
type permsPatch struct {
	Panels   *bool `json:"panels"`
	Catalog  *bool `json:"catalog"`
	Users    *bool `json:"users"`
	Payments *bool `json:"payments"`
	Stats    *bool `json:"stats"`
	Settings *bool `json:"settings"`
	Admins   *bool `json:"admins"`
	ReadOnly *bool `json:"read_only"`
}

func (p permsPatch) applyTo(cur admin.Perms) admin.Perms {
	for dst, src := range map[*bool]*bool{&cur.Panels: p.Panels, &cur.Catalog: p.Catalog, &cur.Users: p.Users,
		&cur.Payments: p.Payments, &cur.Stats: p.Stats, &cur.Settings: p.Settings, &cur.Admins: p.Admins,
		&cur.ReadOnly: p.ReadOnly} {
		if src != nil {
			*dst = *src
		}
	}
	return cur
}

func (h *Handler) patchAdmin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Perms permsPatch `json:"perms"`
	}
	if !h.require(w, r, admin.Admins) {
		return
	}
	id, ok := panelapi.PathID(w, r)
	if !ok || !decode(w, r, &body) {
		return
	}
	cur, err := h.Store.Admin(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	// The rule is judged again inside the store, on the locked rows, so this
	// read only chooses what to merge into.
	p := body.Perms.applyTo(cur.Perms)
	if a, ok := h.apply(w, r, id, &p); ok {
		h.audit(r, "admin.change", "admin:"+strconv.FormatInt(id, 10), nil)
		panelapi.Reply(w, http.StatusOK, map[string]any{"admin": viewAdmin(a)})
	}
}

func (h *Handler) deleteAdmin(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Admins) {
		return
	}
	id, ok := panelapi.PathID(w, r)
	if !ok {
		return
	}
	if _, ok := h.apply(w, r, id, nil); ok {
		h.audit(r, "admin.remove", "admin:"+strconv.FormatInt(id, 10), nil)
		panelapi.Reply(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

// apply runs the change under the shared admin rule, which the store enforces
// for adding, changing and removing alike, and answers refusals in Persian.
func (h *Handler) apply(w http.ResponseWriter, r *http.Request, id int64, perms *admin.Perms) (admin.Admin, bool) {
	a, err := h.Store.ChangeAdmin(r.Context(), adminOf(r).TelegramID, id, perms)
	switch {
	case err == nil:
		return a, true
	case errors.Is(err, admin.ErrNotAllowed):
		fail(w, http.StatusForbidden, "cannot_change", msgNotAllowed)
	case errors.Is(err, admin.ErrOwnerFixed):
		fail(w, http.StatusBadRequest, "owner_fixed", msgOwnerFixed)
	case errors.Is(err, admin.ErrSelf):
		fail(w, http.StatusBadRequest, "not_yourself", msgNotSelf)
	default:
		h.storeErr(w, err)
	}
	return admin.Admin{}, false
}

func (h *Handler) listAudit(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Stats) {
		return
	}
	limit := 100
	if n, ok := panelapi.PositiveInt(r.URL.Query().Get("limit")); ok {
		limit = int(min(n, 500))
	}
	log, err := h.Store.AuditLog(r.Context(), limit)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": panelapi.List(log)})
}
