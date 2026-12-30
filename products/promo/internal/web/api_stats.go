package web

import (
	"net/http"
	"sort"
	"time"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/store"
)

type changeView struct {
	AdID  int32  `json:"ad_id"`
	Title string `json:"title"`
	// At is unix milliseconds; On is true when the button turns on then.
	At int64 `json:"at"`
	On bool  `json:"on"`
}

func (h *Handler) dashboard(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Stats) {
		return
	}
	ctx, now := r.Context(), h.Now()
	all, err := h.Store.Ads(ctx)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	bots, err := h.Fleet.Bots(ctx)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	series, err := h.Store.JoinSeries(ctx, 7, now)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	var running, shown, waiting int
	titles := map[int32]string{}
	for _, a := range all {
		titles[a.ID] = a.Title
		switch {
		case a.State == ads.Active:
			running++
			if a.ShownAt(now) {
				shown++
			}
		case a.State == ads.Paused || a.State == ads.Draft:
			waiting++
		}
	}
	next := []changeView{}
	for _, c := range ads.NextChanges(all, now, 5) {
		next = append(next, changeView{c.AdID, titles[c.AdID], c.At.UnixMilli(), c.On})
	}
	today, week := joinTotals(series, now)
	panelapi.Reply(w, http.StatusOK, map[string]any{
		"running": running, "shown_now": shown, "waiting": waiting, "bots": len(bots),
		"bus": h.BusUp(), "next_changes": next, "joins_today": today, "joins_7d": week,
		"timezone": "Asia/Tehran",
	})
}

func joinTotals(series []store.DayJoins, now time.Time) (today, week int) {
	day := now.UTC().Format("2006-01-02")
	for _, d := range series {
		week += d.Joined
		if d.Day == day {
			today += d.Joined
		}
	}
	return today, week
}

type totals struct {
	Joined int `json:"joined"`
	Left   int `json:"left"`
}

func (h *Handler) stats(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Stats) {
		return
	}
	days := int(intParam(r, "days", 7, 90))
	rows, err := h.Store.JoinSeries(r.Context(), days, h.Now())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{
		"days": days, "per_day": group(rows, func(d store.DayJoins) string { return d.Day }),
		"per_ad":  group(rows, func(d store.DayJoins) int32Key { return int32Key(d.Ad) }),
		"per_bot": group(rows, func(d store.DayJoins) string { return d.Bot }),
		"rows":    rows,
	})
}

type int32Key int32

type groupRow[K comparable] struct {
	Key K `json:"key"`
	totals
}

// group sums the rows by key, keys in order.
func group[K int32Key | string](rows []store.DayJoins, key func(store.DayJoins) K) []groupRow[K] {
	by := map[K]*groupRow[K]{}
	for _, d := range rows {
		k := key(d)
		g := by[k]
		if g == nil {
			g = &groupRow[K]{Key: k}
			by[k] = g
		}
		g.Joined += d.Joined
		g.Left += d.Left
	}
	out := make([]groupRow[K], 0, len(by))
	for _, g := range by {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}
