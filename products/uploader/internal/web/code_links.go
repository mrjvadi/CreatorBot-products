package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/codelink"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The named links of a code.
//
//	GET    /api/codes/{slug}/links            the links, their numbers, the own-link option
//	POST   /api/codes/{slug}/links            {name, expires_at, max_people}
//	PATCH  /api/codes/{slug}/links/{id}       name, active, expires_at ("" removes), max_people
//	DELETE /api/codes/{slug}/links/{id}
//	PUT    /api/codes/{slug}/links/settings   {named_only}
//
// Reading needs codes or stats; changing needs codes.

type linkWebStore interface {
	CodeLinks(ctx context.Context, id code.ID) ([]codelink.Link, error)
	LinkStats(ctx context.Context, id code.ID) (map[int64]codelink.Stats, error)
	CreateLink(ctx context.Context, l codelink.Link) (codelink.Link, error)
	PatchLink(ctx context.Context, codeID code.ID, id int64, p store.LinkPatch) (codelink.Link, error)
	DeleteLink(ctx context.Context, codeID code.ID, id int64) error
	NamedLinksOnly(ctx context.Context, id code.ID) (bool, error)
	SetNamedLinksOnly(ctx context.Context, id code.ID, only bool) error
}

func init() { registrars = append(registrars, registerCodeLinks) }

type codeLinkView struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Payload   string     `json:"payload"`
	Active    bool       `json:"active"`
	ExpiresAt *time.Time `json:"expires_at"`
	MaxPeople int        `json:"max_people"`
	// State is ok, off, expired or full.
	State     string `json:"state"`
	Opened    int    `json:"opened"`
	Received  int    `json:"received"`
	Downloads int    `json:"downloads"`
}

type codeLinksView struct {
	Links     []codeLinkView `json:"links"`
	NamedOnly bool           `json:"named_only"`
}

var linkStateNames = map[codelink.State]string{codelink.OK: "ok", codelink.Off: "off", codelink.Expired: "expired", codelink.Full: "full"}

func (h *Handler) viewLink(l codelink.Link, st codelink.Stats) codeLinkView {
	v := codeLinkView{ID: l.ID, Name: l.Name, Payload: l.Payload, Active: l.Active, MaxPeople: l.MaxPeople,
		State: linkStateNames[l.StateFor(h.now(), st.Taken, false)], Opened: st.Opened, Received: st.Received, Downloads: st.Downloads}
	if !l.ExpiresAt.IsZero() {
		t := l.ExpiresAt
		v.ExpiresAt = &t
	}
	return v
}

type linkAPI struct {
	h  *Handler
	ls linkWebStore
}

func registerCodeLinks(h *Handler, mux *http.ServeMux) {
	ls, ok := storeAs[linkWebStore](h)
	if !ok {
		return
	}
	a := linkAPI{h: h, ls: ls}
	mux.HandleFunc("GET /api/codes/{slug}/links", a.list)
	mux.HandleFunc("POST /api/codes/{slug}/links", a.write(a.create))
	mux.HandleFunc("PATCH /api/codes/{slug}/links/{id}", a.write(a.patch))
	mux.HandleFunc("DELETE /api/codes/{slug}/links/{id}", a.write(a.remove))
	mux.HandleFunc("PUT /api/codes/{slug}/links/settings", a.write(a.settings))
}

// write guards a change: the permission, then the code.
func (a linkAPI) write(next func(http.ResponseWriter, *http.Request, code.Code)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.h.require(w, r, admin.ManageCodes) {
			return
		}
		if c, ok := a.h.loadCode(w, r); ok {
			next(w, r, c)
		}
	}
}

func (a linkAPI) list(w http.ResponseWriter, r *http.Request) {
	if !a.h.requireAny(w, r, admin.ManageCodes, admin.ViewStats) {
		return
	}
	c, ok := a.h.loadCode(w, r)
	if !ok {
		return
	}
	links, err := a.ls.CodeLinks(r.Context(), c.ID)
	if err != nil {
		a.fail(w, err)
		return
	}
	stats, err := a.ls.LinkStats(r.Context(), c.ID)
	if err != nil {
		a.fail(w, err)
		return
	}
	only, err := a.ls.NamedLinksOnly(r.Context(), c.ID)
	if err != nil {
		a.fail(w, err)
		return
	}
	out := codeLinksView{Links: make([]codeLinkView, 0, len(links)), NamedOnly: only}
	for _, l := range links {
		out.Links = append(out.Links, a.h.viewLink(l, stats[l.ID]))
	}
	reply(w, http.StatusOK, out)
}

type linkIn struct {
	Name      *string `json:"name"`
	Active    *bool   `json:"active"`
	ExpiresAt *string `json:"expires_at"` // RFC 3339; "" removes
	MaxPeople *int    `json:"max_people"`
}

// expiry reads the expiry of a request: nil when not sent, zero to remove.
func (in linkIn) expiry(w http.ResponseWriter) (*time.Time, bool) {
	if in.ExpiresAt == nil {
		return nil, true
	}
	var at time.Time
	if *in.ExpiresAt != "" {
		t, err := time.Parse(time.RFC3339, *in.ExpiresAt)
		if err != nil {
			fail(w, http.StatusBadRequest, "The expiry date is not valid")
			return nil, false
		}
		at = t
	}
	return &at, true
}

func (a linkAPI) create(w http.ResponseWriter, r *http.Request, c code.Code) {
	var in linkIn
	if !decode(w, r, &in) {
		return
	}
	at, ok := in.expiry(w)
	if !ok {
		return
	}
	l := codelink.Link{CodeID: c.ID, CreatedBy: adminOf(r).TelegramID}
	if in.Name != nil {
		l.Name = *in.Name
	}
	if at != nil {
		l.ExpiresAt = *at
	}
	if in.MaxPeople != nil {
		l.MaxPeople = *in.MaxPeople
	}
	saved, err := a.ls.CreateLink(r.Context(), l)
	if err != nil {
		a.fail(w, err)
		return
	}
	reply(w, http.StatusCreated, a.h.viewLink(saved, codelink.Stats{}))
}

func (a linkAPI) patch(w http.ResponseWriter, r *http.Request, c code.Code) {
	id, ok := lockID(w, r)
	if !ok {
		return
	}
	var in linkIn
	if !decode(w, r, &in) {
		return
	}
	at, ok := in.expiry(w)
	if !ok {
		return
	}
	saved, err := a.ls.PatchLink(r.Context(), c.ID, id, store.LinkPatch{Name: in.Name, Active: in.Active, ExpiresAt: at, MaxPeople: in.MaxPeople})
	if err != nil {
		a.fail(w, err)
		return
	}
	stats, err := a.ls.LinkStats(r.Context(), c.ID)
	if err != nil {
		a.h.log.Warn("link stats", "err", err)
	}
	reply(w, http.StatusOK, a.h.viewLink(saved, stats[saved.ID]))
}

func (a linkAPI) remove(w http.ResponseWriter, r *http.Request, c code.Code) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, http.StatusNotFound, "no such link")
		return
	}
	if err := a.ls.DeleteLink(r.Context(), c.ID, id); err != nil {
		a.fail(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a linkAPI) settings(w http.ResponseWriter, r *http.Request, c code.Code) {
	var in struct {
		NamedOnly bool `json:"named_only"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := a.ls.SetNamedLinksOnly(r.Context(), c.ID, in.NamedOnly); err != nil {
		a.fail(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]bool{"named_only": in.NamedOnly})
}

func (a linkAPI) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "no such link")
	case errors.Is(err, store.ErrInvalid):
		fail(w, http.StatusBadRequest, "A link needs a name of 1 to 64 characters and a limit that is not negative")
	default:
		a.h.log.Error("code links", "err", err)
		fail(w, http.StatusInternalServerError, "could not save the link")
	}
}

// namedOnly is whether a code's own link is closed, for the code page.
func (h *Handler) namedOnly(ctx context.Context, id code.ID) bool {
	ls, ok := storeAs[linkWebStore](h)
	if !ok {
		return false
	}
	only, err := ls.NamedLinksOnly(ctx, id)
	if err != nil {
		h.log.Warn("read code link option", "err", err)
	}
	return only
}
