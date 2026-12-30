package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Lane D: reports from users.
//
//	GET  /api/reports?status=open|all     manage codes
//	POST /api/reports/{id}/handle         {action: dismiss|delete_code|ban_reporter}
//
// Banning the reporter also needs manage users. One handler wins; a report
// already handled answers 409.

type reportStore interface {
	Reports(ctx context.Context, openOnly bool, limit int) ([]store.Report, error)
	Report(ctx context.Context, id int64) (store.Report, error)
	HandleReport(ctx context.Context, id, by int64, action string) (store.Report, error)
}

func init() { registrars = append(registrars, registerReports) }

type reportView struct {
	ID        int64      `json:"id"`
	Slug      string     `json:"slug"`
	Reporter  int64      `json:"reporter"`
	CreatedAt time.Time  `json:"created_at"`
	Open      bool       `json:"open"`
	Action    string     `json:"action,omitempty"`
	HandledBy int64      `json:"handled_by,omitempty"`
	HandledAt *time.Time `json:"handled_at,omitempty"`
}

func viewReport(r store.Report) reportView {
	v := reportView{ID: r.ID, Slug: r.CodeSlug, Reporter: r.Reporter, CreatedAt: r.CreatedAt, Open: r.Open(), Action: r.Action, HandledBy: r.HandledBy}
	if !r.HandledAt.IsZero() {
		t := r.HandledAt
		v.HandledAt = &t
	}
	return v
}

func registerReports(h *Handler, mux *http.ServeMux) {
	rs, ok := storeAs[reportStore](h)
	if !ok {
		return
	}
	mux.HandleFunc("GET /api/reports", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		list, err := rs.Reports(r.Context(), r.URL.Query().Get("status") != "all", 100)
		if err != nil {
			fail(w, http.StatusInternalServerError, "could not read")
			return
		}
		out := make([]reportView, len(list))
		for i, x := range list {
			out[i] = viewReport(x)
		}
		reply(w, http.StatusOK, map[string]any{"reports": out})
	})
	mux.HandleFunc("POST /api/reports/{id}/handle", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			fail(w, http.StatusBadRequest, "a report id is a number")
			return
		}
		var in struct {
			Action string `json:"action"`
		}
		if !decode(w, r, &in) {
			return
		}
		action := map[string]string{"dismiss": store.ReportDismiss, "delete_code": store.ReportDeleteCode, "ban_reporter": store.ReportBan}[in.Action]
		if action == "" {
			fail(w, http.StatusBadRequest, "unknown action")
			return
		}
		if action == store.ReportBan && !adminOf(r).Can(admin.ManageUsers) {
			fail(w, http.StatusForbidden, "you do not have permission for this")
			return
		}
		rep, err := rs.HandleReport(r.Context(), id, adminOf(r).TelegramID, action)
		switch {
		case errors.Is(err, store.ErrAlreadyHandled):
			fail(w, http.StatusConflict, "this report was already handled")
			return
		case errors.Is(err, store.ErrNotFound):
			fail(w, http.StatusNotFound, "no such report")
			return
		case err != nil:
			h.log.Error("handle report", "err", err)
			fail(w, http.StatusInternalServerError, "could not save")
			return
		}
		if action == store.ReportBan {
			if err := h.store.BanUser(r.Context(), rep.Reporter, adminOf(r).TelegramID, "report"); err != nil {
				h.log.Error("report: ban", "err", err)
				fail(w, http.StatusBadGateway, "the report was closed but the ban failed")
				return
			}
		}
		reply(w, http.StatusOK, viewReport(rep))
	})
}
