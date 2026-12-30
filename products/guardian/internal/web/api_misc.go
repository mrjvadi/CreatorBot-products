package web

import (
	"net/http"
	"sort"

	"github.com/mrjvadi/products/guardian/internal/admin"
	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/guardian/internal/texts"
)

// ── settings ───────────────────────────────────────────────────────────────

type settingView struct {
	Key     string `json:"key"`
	Kind    string `json:"kind"`
	Default string `json:"default"`
	Value   string `json:"value"` // "" means the default is in use
	Max     int    `json:"max"`
	Min     int    `json:"min"`
	Fa      string `json:"fa"`
	En      string `json:"en"`
}

func (h *Handler) getSettings(w http.ResponseWriter, r *http.Request) {
	stored, err := h.Store.Settings(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	items := texts.All()
	out := make([]settingView, 0, len(items))
	for _, it := range items {
		out = append(out, settingView{it.Key, string(it.Kind), it.Default, stored[it.Key], it.Max, it.Min, it.Fa, it.En})
	}
	reply(w, http.StatusOK, map[string]any{"items": out})
}

// putSettings writes several values at once; all are validated first, so a bad
// one changes nothing. "" resets a key to its default.
func (h *Handler) putSettings(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageTexts) {
		return
	}
	var body struct {
		Values map[string]string `json:"values"`
	}
	if !decode(w, r, &body) {
		return
	}
	if len(body.Values) == 0 || len(body.Values) > 64 {
		fail(w, http.StatusBadRequest, "invalid")
		return
	}
	keys := make([]string, 0, len(body.Values))
	for k, v := range body.Values {
		if err := texts.Validate(k, v); err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid", "key": k})
			return
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := h.Store.SetSetting(r.Context(), k, body.Values[k]); err != nil {
			storeErr(w, err)
			return
		}
	}
	h.getSettings(w, r)
}

// ── users ──────────────────────────────────────────────────────────────────

type userView struct {
	TelegramID int64  `json:"telegram_id"`
	FirstSeen  string `json:"first_seen"`
	LastSeen   string `json:"last_seen"`
	Verified   bool   `json:"verified"`
	Banned     bool   `json:"banned"`
	BanReason  string `json:"ban_reason,omitempty"`
}

func (h *Handler) listUsers(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageUsers) {
		return
	}
	var id int64
	if q := r.URL.Query().Get("q"); q != "" {
		n, ok := parseInt(q)
		if !ok {
			reply(w, http.StatusOK, map[string]any{"items": []userView{}, "total": 0})
			return
		}
		id = n
	}
	us, total, err := h.Store.ListUsers(r.Context(), store.UserFilter{ID: id, BannedOnly: r.URL.Query().Get("banned") == "1",
		Limit: intParam(r, "limit", 30, 100), Offset: intParam(r, "offset", 0, 1<<20)})
	if err != nil {
		storeErr(w, err)
		return
	}
	out := make([]userView, 0, len(us))
	for _, u := range us {
		out = append(out, userView{u.TelegramID, u.FirstSeen.UTC().Format("2006-01-02T15:04:05Z"), u.LastSeen.UTC().Format("2006-01-02T15:04:05Z"), u.Verified, u.Banned, u.BanReason})
	}
	reply(w, http.StatusOK, map[string]any{"items": out, "total": total})
}

func (h *Handler) banUser(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageUsers) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if !decode(w, r, &body) {
		return
	}
	if a, err := h.Store.Admin(r.Context(), id); err == nil && a.TelegramID == id {
		fail(w, http.StatusBadRequest, "cannot_ban_admin")
		return
	}
	if err := h.Store.Ban(r.Context(), id, adminOf(r).TelegramID, body.Reason); err != nil {
		storeErr(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) unbanUser(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageUsers) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.Store.Unban(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]bool{"ok": true})
}

// ── stats ──────────────────────────────────────────────────────────────────

type dayView struct {
	Day     string           `json:"day"`
	Entered int64            `json:"entered"`
	Sent    int64            `json:"sent"`
	Refused int64            `json:"refused"`
	Reasons map[string]int64 `json:"reasons,omitempty"`
}

// stats returns one entry per day (zeros included) for the last days days, and
// totals for 7 and 14 days.
func (h *Handler) stats(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ViewStats) {
		return
	}
	days := intParam(r, "days", 14, 30)
	if days < 1 {
		days = 14
	}
	now := h.Now()
	rows, err := h.Store.Stats(r.Context(), days, now)
	if err != nil {
		storeErr(w, err)
		return
	}
	byDay := map[string]*dayView{}
	out := make([]dayView, days)
	for i := 0; i < days; i++ {
		d := now.UTC().AddDate(0, 0, -(days - 1 - i)).Format("2006-01-02")
		out[i] = dayView{Day: d}
		byDay[d] = &out[i]
	}
	for _, s := range rows {
		d := byDay[s.Day]
		if d == nil {
			continue
		}
		switch s.Kind {
		case store.KindEntered:
			d.Entered += s.N
		case store.KindSent:
			d.Sent += s.N
		case store.KindRefused:
			d.Refused += s.N
			if d.Reasons == nil {
				d.Reasons = map[string]int64{}
			}
			d.Reasons[s.Reason] += s.N
		}
	}
	type total struct {
		Entered, Sent, Refused int64
		Reasons                map[string]int64
	}
	sum := func(n int) map[string]any {
		t := total{Reasons: map[string]int64{}}
		for i := len(out) - 1; i >= 0 && len(out)-i <= n; i-- {
			t.Entered += out[i].Entered
			t.Sent += out[i].Sent
			t.Refused += out[i].Refused
			for k, v := range out[i].Reasons {
				t.Reasons[k] += v
			}
		}
		return map[string]any{"entered": t.Entered, "sent": t.Sent, "refused": t.Refused, "reasons": t.Reasons}
	}
	users, banned, active7, _ := h.Store.UserCounts(r.Context(), now)
	reply(w, http.StatusOK, map[string]any{"days": out, "last7": sum(7), "last14": sum(14),
		"users": map[string]int{"total": users, "banned": banned, "active7": active7},
		"off":   !h.Features.On(r.Context(), texts.FeatureStats)})
}
