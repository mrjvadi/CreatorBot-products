package web

import (
	"net/http"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The panel's numbers: the dashboard counts and the daily series.
// Split out of insights.go so the lanes that extend one of them (D: stats,
// E: broadcast, G: backup) do not edit the same file.

// ── stats ──────────────────────────────────────────────────────────────────

type statsView struct {
	Users      userStatsView     `json:"users"`
	Deliveries deliveryStatsView `json:"deliveries"`
	Codes      codeStatsView     `json:"codes"`
	Daily      []dayView         `json:"daily"`
	TopCodes   []topCodeView     `json:"top_codes"`
	Broadcasts int               `json:"open_broadcasts"`
	// Lane H: files users sent that wait for an admin, and whether receiving is
	// on. Both are 0/false for an admin without manage_codes (the queue is theirs
	// to see, nobody else's).
	PendingUploads int  `json:"pending_uploads"`
	UploadsOn      bool `json:"uploads_on"`
}

type userStatsView struct {
	Total     int `json:"total"`
	Active7d  int `json:"active_7d"`
	Active30d int `json:"active_30d"`
	NewToday  int `json:"new_today"`
	Blocked   int `json:"blocked"`
	Banned    int `json:"banned"`
}

func viewUserStats(u store.UserStats) userStatsView {
	return userStatsView{Total: u.Total, Active7d: u.Active7d, Active30d: u.Active30d, NewToday: u.NewToday, Blocked: u.Blocked, Banned: u.Banned}
}

type deliveryStatsView struct {
	Today int `json:"today"`
	D7    int `json:"d7"`
	D30   int `json:"d30"`
	Total int `json:"total"`
}

type codeStatsView struct {
	Total   int `json:"total"`
	Enabled int `json:"enabled"`
	Files   int `json:"files"`
}

type dayView struct {
	Day   string `json:"day"` // YYYY-MM-DD
	Count int    `json:"count"`
}

type topCodeView struct {
	Slug  string `json:"slug"`
	Title string `json:"title"`
	Count int    `json:"count"`
}

func (h *Handler) stats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var v statsView
	us, err := h.store.UserStats(ctx)
	if err != nil {
		h.log.Error("user stats", "err", err)
		fail(w, http.StatusInternalServerError, "could not load stats")
		return
	}
	v.Users = viewUserStats(us)
	ds, err := h.store.DeliveryStats(ctx)
	if err != nil {
		h.log.Error("delivery stats", "err", err)
		fail(w, http.StatusInternalServerError, "could not load stats")
		return
	}
	v.Deliveries = deliveryStatsView{Today: ds.Today, D7: ds.D7, D30: ds.D30, Total: ds.Total}
	cs, err := h.store.CodeStats(ctx)
	if err != nil {
		h.log.Error("code stats", "err", err)
		fail(w, http.StatusInternalServerError, "could not load stats")
		return
	}
	v.Codes = codeStatsView{Total: cs.Total, Enabled: cs.Enabled, Files: cs.Files}
	days, err := h.store.DeliveriesByDay(ctx, 14)
	if err != nil {
		h.log.Error("deliveries by day", "err", err)
		fail(w, http.StatusInternalServerError, "could not load stats")
		return
	}
	v.Daily = make([]dayView, 0, len(days))
	for _, d := range days {
		v.Daily = append(v.Daily, dayView{Day: d.Day.Format("2006-01-02"), Count: d.Count})
	}
	top, err := h.store.TopCodes(ctx, 30, 8)
	if err != nil {
		h.log.Error("top codes", "err", err)
		fail(w, http.StatusInternalServerError, "could not load stats")
		return
	}
	v.TopCodes = make([]topCodeView, 0, len(top))
	for _, c := range top {
		v.TopCodes = append(v.TopCodes, topCodeView{Slug: c.Slug, Title: c.Title, Count: c.Count})
	}
	if list, err := h.store.Broadcasts(ctx, 20); err == nil {
		for _, b := range list {
			if b.Open() {
				v.Broadcasts++
			}
		}
	}
	if us, ok := storeAs[uploadWebStore](h); ok && adminOf(r).Can(admin.ManageCodes) {
		if n, err := us.PendingUploads(ctx); err == nil {
			v.PendingUploads = n
		}
		if set, err := us.UploadSettings(ctx); err == nil {
			v.UploadsOn = set.On
		}
	}
	reply(w, http.StatusOK, v)
}
