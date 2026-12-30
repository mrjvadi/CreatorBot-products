package web

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/mrjvadi/products/kit/joinlink"
	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/kit/pgstore"
	"github.com/mrjvadi/products/member/internal/admin"
	"github.com/mrjvadi/products/member/internal/settings"
	"github.com/mrjvadi/products/member/internal/store"
)

type dayView struct {
	Day       string `json:"day,omitempty"`
	Joined    int64  `json:"joined"`
	Left      int64  `json:"left"`
	Requested int64  `json:"requested"`
}

func viewDay(d store.DayCount) dayView {
	return dayView{Day: d.Day, Joined: d.Joined, Left: d.Left, Requested: d.Requested}
}

type channelView struct {
	ChatID    int64  `json:"chat_id"`
	Title     string `json:"title"`
	Username  string `json:"username"`
	InviteURL string `json:"invite_url"`
	// LinkSource says who provides the link; LinkURL is the stored one, ""
	// when InviteURL is only the public address.
	LinkSource     joinlink.Source `json:"link_source"`
	LinkURL        string          `json:"link_url"`
	State          string          `json:"state"`
	Reason         string          `json:"reason"`
	AcceptRequests bool            `json:"accept_requests"`
	Rights         rightsView      `json:"rights"`
	Today          dayView         `json:"today"`
	LostAt         *time.Time      `json:"lost_at"`
	CreatedAt      time.Time       `json:"created_at"`
}

type rightsView struct {
	InviteUsers    bool `json:"invite_users"`
	PostMessages   bool `json:"post_messages"`
	EditMessages   bool `json:"edit_messages"`
	DeleteMessages bool `json:"delete_messages"`
}

func viewChannel(c store.Channel, today store.DayCount) channelView {
	d := viewDay(today)
	return channelView{ChatID: c.ChatID, Title: c.Title, Username: c.Username, InviteURL: c.URL(), State: c.State, Reason: c.Reason,
		AcceptRequests: c.AcceptRequests, LinkSource: c.LinkSource, LinkURL: c.InviteURL,
		Rights: rightsView{c.Rights.InviteUsers, c.Rights.PostMessages, c.Rights.EditMessages, c.Rights.DeleteMessage},
		Today:  d, LostAt: c.LostAt, CreatedAt: c.CreatedAt}
}

func (h *Handler) listChannels(w http.ResponseWriter, r *http.Request) {
	cs, err := h.Store.Channels(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	today, stats, err := h.today(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := make([]channelView, 0, len(cs))
	for _, c := range cs {
		out = append(out, viewChannel(c, today[c.ChatID]))
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out, "stats_off": !stats})
}

// today is today's counters per channel; stats is false, and there are none,
// when the owner switched statistics off.
func (h *Handler) today(ctx context.Context) (counts map[int64]store.DayCount, stats bool, err error) {
	if !h.Features.On(ctx, settings.FeatureStats) {
		return nil, false, nil
	}
	counts, err = h.Store.Today(ctx, h.Now())
	return counts, true, err
}

// channel answers one channel in the shape of the list.
func (h *Handler) channel(w http.ResponseWriter, r *http.Request, c store.Channel, code int) {
	today, _, err := h.today(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, code, map[string]any{"channel": viewChannel(c, today[c.ChatID])})
}

func (h *Handler) recheck(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Channels) {
		return
	}
	id, ok := panelapi.PathID(w, r)
	if !ok {
		return
	}
	c, err := h.Rechecker.Recheck(r.Context(), id)
	switch {
	case errors.Is(err, pgstore.ErrNotFound):
		panelapi.Fail(w, http.StatusNotFound, "not_found")
	case err != nil:
		h.Log.Info("re-checking a channel", "chat", id, "err", err)
		panelapi.Fail(w, http.StatusBadGateway, "telegram_unavailable")
	default:
		h.channel(w, r, c, http.StatusOK)
	}
}
