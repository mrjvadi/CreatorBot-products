package web

import (
	"net/http"
	"time"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/member/internal/admin"
	"github.com/mrjvadi/products/member/internal/settings"
	"github.com/mrjvadi/products/member/internal/store"
)

const (
	defaultDays = 30
	maxDays     = 90
)

// filled returns one entry per day of the last days days, zeros included, so
// a chart needs no gap handling.
func filled(rows []store.DayCount, days int, now time.Time) ([]dayView, dayView) {
	byDay := make(map[string]store.DayCount, len(rows))
	for _, r := range rows {
		byDay[r.Day] = r
	}
	out := make([]dayView, days)
	var total dayView
	for i := range out {
		day := now.UTC().AddDate(0, 0, -(days - 1 - i)).Format("2006-01-02")
		d := byDay[day]
		d.Day = day
		out[i] = viewDay(d)
		total.Joined += d.Joined
		total.Left += d.Left
		total.Requested += d.Requested
	}
	return out, total
}

type linkView struct {
	ChatID int64  `json:"chat_id"`
	Name   string `json:"name"`
	Joined int64  `json:"joined"`
}

// stats answers the daily series (all channels, or one with ?chat=) and the
// joins per invite-link name.
func (h *Handler) stats(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Stats) {
		return
	}
	if !h.Features.On(r.Context(), settings.FeatureStats) {
		panelapi.Reply(w, http.StatusOK, map[string]any{"off": true, "days": []dayView{}, "totals": dayView{}, "links": []linkView{}})
		return
	}
	days := int(intParam(r, "days", defaultDays, maxDays))
	var chat int64
	if q := r.URL.Query().Get("chat"); q != "" {
		n, ok := parseChat(q)
		if !ok {
			panelapi.Fail(w, http.StatusBadRequest, "invalid")
			return
		}
		chat = n
	}
	now := h.Now()
	rows, err := h.Store.Series(r.Context(), chat, days, now)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	links, err := h.Store.LinkTotals(r.Context(), days, now)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	series, total := filled(rows, days, now)
	lv := make([]linkView, 0, len(links))
	for _, l := range links {
		if chat == 0 || l.ChatID == chat {
			lv = append(lv, linkView{l.ChatID, l.Name, l.Joined})
		}
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"days": series, "totals": total, "links": lv})
}

// dashboard is what the first screen shows: counts, today, thirty days and
// what needs attention.
func (h *Handler) dashboard(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Stats) {
		return
	}
	ctx, now := r.Context(), h.Now()
	cs, err := h.Store.Channels(ctx)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	rows, err := h.Store.Series(ctx, 0, defaultDays, now)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	pairs, err := h.Links.List(ctx)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	series, _ := filled(rows, defaultDays, now)
	today := series[len(series)-1]
	off := !h.Features.On(ctx, settings.FeatureStats)
	if off {
		series, today = []dayView{}, dayView{}
	}
	counts, attention := summarize(cs)
	connected := 0
	for _, p := range pairs {
		if p.ConnectedAt != nil {
			connected++
		}
		if p.LastError != "" {
			attention = append(attention, attentionView{Kind: "link_error", Username: p.Username, Code: p.LastError})
		}
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{
		"channels": counts, "bots_connected": connected, "bus": h.BusUp(),
		"today": today, "days": series, "attention": attention, "stats_off": off,
	})
}

type channelCounts struct {
	Total int `json:"total"`
	OK    int `json:"ok"`
	Lost  int `json:"lost"`
}

type attentionView struct {
	Kind     string `json:"kind"` // channel_lost | link_error
	ChatID   int64  `json:"chat_id,omitempty"`
	Title    string `json:"title,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Username string `json:"username,omitempty"`
	Code     string `json:"code,omitempty"`
}

func summarize(cs []store.Channel) (channelCounts, []attentionView) {
	counts := channelCounts{Total: len(cs)}
	attention := []attentionView{}
	for _, c := range cs {
		if c.OK() {
			counts.OK++
			continue
		}
		counts.Lost++
		attention = append(attention, attentionView{Kind: "channel_lost", ChatID: c.ChatID, Title: c.Title, Reason: c.Reason})
	}
	return counts, attention
}
