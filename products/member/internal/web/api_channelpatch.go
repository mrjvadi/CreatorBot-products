package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/mrjvadi/products/kit/joinlink"
	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/member/internal/admin"
	"github.com/mrjvadi/products/member/internal/registry"
	"github.com/mrjvadi/products/member/internal/store"
)

type channelChange struct {
	AcceptRequests *bool            `json:"accept_requests"`
	LinkSource     *joinlink.Source `json:"link_source"`
	LinkURL        *string          `json:"link_url"`
	RenewLink      bool             `json:"renew_link"`
}

func (c channelChange) asksLink() bool { return c.LinkSource != nil || c.LinkURL != nil || c.RenewLink }

// want is the link the change asks for, given the channel as it will be.
func (c channelChange) want(cur store.Channel) joinlink.Want {
	w := joinlink.Want{Source: cur.LinkSource, URL: cur.InviteURL, Renew: c.RenewLink,
		Name: registry.InviteLinkName, CreatesJoinRequest: cur.AcceptRequests}
	if c.AcceptRequests != nil {
		w.CreatesJoinRequest = *c.AcceptRequests
	}
	if c.LinkURL != nil {
		w.URL = strings.TrimSpace(*c.LinkURL)
	}
	switch {
	case c.LinkSource != nil:
		w.Source = *c.LinkSource
	case w.URL != cur.InviteURL:
		w.Source = joinlink.Own // a typed link is the admin's
	}
	return w
}

// patchChannel changes the request rule and the join link. The link is decided
// first, so a refused or failed link changes nothing.
func (h *Handler) patchChannel(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Channels) {
		return
	}
	id, ok := panelapi.PathID(w, r)
	if !ok {
		return
	}
	var body channelChange
	if !panelapi.Decode(w, r, &body) {
		return
	}
	if body.AcceptRequests == nil && !body.asksLink() {
		panelapi.Fail(w, http.StatusBadRequest, "invalid")
		return
	}
	c, public, ok := h.applyChannel(w, r, id, body)
	if !ok {
		return
	}
	today, _, err := h.today(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"channel": viewChannel(c, today[c.ChatID]), "public": public})
}

// applyChannel stores the change and returns the channel as it is now. On
// failure it has already answered.
func (h *Handler) applyChannel(w http.ResponseWriter, r *http.Request, id int64, body channelChange) (c store.Channel, public, ok bool) {
	c, err := h.Store.Channel(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return c, false, false
	}
	var link *joinlink.Result
	if body.asksLink() {
		res, err := h.changeLink(r.Context(), c, body.want(c))
		if err != nil {
			h.linkErr(w, err)
			return c, false, false
		}
		link, public = &res, res.Public
	}
	if body.AcceptRequests != nil {
		if _, err := h.Store.SetAcceptRequests(r.Context(), id, *body.AcceptRequests); err != nil {
			h.storeErr(w, err)
			return c, false, false
		}
	}
	// A legacy channel asked to stay without a link has not chosen anything.
	if link != nil && (link.State != (joinlink.State{Source: c.LinkSource, URL: c.InviteURL}) || c.LinkLegacy && link.URL != "") {
		if err := h.Store.SetLink(r.Context(), id, link.State); err != nil {
			h.storeErr(w, err)
			return c, false, false
		}
	}
	c, err = h.Store.Channel(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return c, false, false
	}
	return c, public, true
}

func (h *Handler) changeLink(ctx context.Context, c store.Channel, want joinlink.Want) (joinlink.Result, error) {
	chat := joinlink.Chat{ID: c.ChatID, Username: c.Username, CanInvite: c.OK() && c.IsAdmin && c.Rights.InviteUsers && h.Inviter != nil}
	return joinlink.Change(ctx, h.Inviter, chat, joinlink.State{Source: c.LinkSource, URL: c.InviteURL}, want)
}

func (h *Handler) linkErr(w http.ResponseWriter, err error) {
	h.Log.Info("channel link", "err", err)
	if code := joinlink.Code(err); code != "" {
		panelapi.Fail(w, http.StatusBadRequest, code)
		return
	}
	panelapi.Fail(w, http.StatusInternalServerError, "internal")
}
