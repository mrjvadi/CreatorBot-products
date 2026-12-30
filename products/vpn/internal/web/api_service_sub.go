package web

// The sub of one service and its accounts, for the service's page.

import (
	"context"
	"net/http"
	"strconv"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// setServiceSub gives one service a sub of its own (null: its product's).
func (h *Handler) setServiceSub(w http.ResponseWriter, r *http.Request) {
	var b struct {
		SubID *int64 `json:"sub_id"`
	}
	if !h.require(w, r, admin.Users) || !decode(w, r, &b) {
		return
	}
	id, ok := pathID64(w, r)
	if !ok {
		return
	}
	if err := h.Store.SetServiceSub(r.Context(), id, b.SubID); err != nil {
		h.subErr(w, err)
		return
	}
	h.audit(r, "service.sub", "service:"+strconv.FormatInt(id, 10), map[string]any{"sub": b.SubID})
	if h.Keeper != nil {
		if err := h.Keeper.Apply(r.Context(), id, true); err != nil {
			h.Log.Warn("sub of a service", "service", id, "err", err) // the job goes on
		}
	}
	v, err := h.Store.Service(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	view, err := h.accountViews(r.Context(), v)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, view)
}

type accountView struct {
	PanelID   int    `json:"panel_id"`
	Panel     string `json:"panel"`
	Username  string `json:"username"`
	State     string `json:"state"` // ok, pending, off, error
	UsedBytes int64  `json:"used_bytes"`
	Error     string `json:"error"`
}

type serviceSubView struct {
	Choice   *int64        `json:"choice"`
	Options  []subOption   `json:"options"`
	Accounts []accountView `json:"accounts"`
}

type subOption struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// accountViews are the sub of a service and its accounts, from our record.
func (h *Handler) accountViews(ctx context.Context, v store.Service) (serviceSubView, error) {
	out := serviceSubView{Options: []subOption{}, Accounts: []accountView{}}
	var err error
	if out.Choice, err = h.Store.ServiceSubChoice(ctx, v.ID); err != nil {
		return out, err
	}
	subs, err := h.Store.Subs(ctx)
	if err != nil {
		return out, err
	}
	for _, s := range subs {
		out.Options = append(out.Options, subOption{ID: s.ID, Name: s.Name})
	}
	list, err := h.Store.Accounts(ctx, v.ID)
	if err != nil {
		return out, err
	}
	for _, a := range list {
		p, err := h.Store.Panel(ctx, a.PanelID)
		if err != nil {
			return out, err
		}
		state := "ok"
		switch {
		case a.LastError != "":
			state = "error"
		case !a.Made:
			state = "pending"
		case !a.Applied.On:
			state = "off"
		}
		out.Accounts = append(out.Accounts, accountView{PanelID: p.ID, Panel: p.Name, Username: a.Username, State: state,
			UsedBytes: a.Counted, Error: a.LastError})
	}
	return out, nil
}
