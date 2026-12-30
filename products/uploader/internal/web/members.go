package web

import (
	"net/http"
	"strconv"
	"time"

	"github.com/mrjvadi/products/uploader/internal/store"
)

// The panel's member list: everyone who has talked to the bot.
// Split out of insights.go so the lanes that extend one of them (D: stats,
// E: broadcast, G: backup) do not edit the same file.

// ── users ──────────────────────────────────────────────────────────────────

type userView struct {
	TelegramID  int64      `json:"telegram_id"`
	FirstSeenAt time.Time  `json:"first_seen_at"`
	LastSeenAt  time.Time  `json:"last_seen_at"`
	Blocked     bool       `json:"blocked"`
	Banned      bool       `json:"banned"`
	BannedAt    *time.Time `json:"banned_at"`
	BannedBy    int64      `json:"banned_by,omitempty"`
	BanReason   string     `json:"ban_reason,omitempty"`
	Downloads   int        `json:"downloads"`
}

func viewUser(u store.User) userView {
	v := userView{TelegramID: u.TelegramID, FirstSeenAt: u.FirstSeenAt, LastSeenAt: u.LastSeenAt, Blocked: u.Blocked(),
		Banned: u.Banned(), BannedBy: u.BannedBy, BanReason: u.BanReason, Downloads: u.Downloads}
	if u.Banned() {
		t := u.BannedAt
		v.BannedAt = &t
	}
	return v
}

type usersPage struct {
	Items   []userView    `json:"items"`
	Total   int           `json:"total"`
	Page    int           `json:"page"`
	Pages   int           `json:"pages"`
	Stats   userStatsView `json:"stats"`
	PerPage int           `json:"per_page"`
}

const usersPerPage = 50

func (h *Handler) users(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	stats, err := h.store.UserStats(r.Context())
	if err != nil {
		h.log.Error("user stats", "err", err)
		fail(w, http.StatusInternalServerError, "could not load members")
		return
	}
	filter := store.UserFilter(q.Get("filter"))
	if filter != store.UsersAll && filter != store.UsersBanned && filter != store.UsersBlocked {
		fail(w, http.StatusBadRequest, "filter must be empty, banned or blocked")
		return
	}
	list, total, err := h.store.Users(r.Context(), q.Get("q"), filter, usersPerPage, (page-1)*usersPerPage)
	if err != nil {
		h.log.Error("list users", "err", err)
		fail(w, http.StatusInternalServerError, "could not load members")
		return
	}
	out := usersPage{Items: make([]userView, 0, len(list)), Total: total, Page: page, Stats: viewUserStats(stats), PerPage: usersPerPage}
	out.Pages = (total + usersPerPage - 1) / usersPerPage
	for _, u := range list {
		out.Items = append(out.Items, viewUser(u))
	}
	reply(w, http.StatusOK, out)
}
