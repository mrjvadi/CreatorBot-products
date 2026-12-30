package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bulk"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Lane D: bulk tools, download resets, the audit log and per-person deliveries.
//
//	GET  /api/tools                        counts and the phrases to type
//	POST /api/tools/protect                {on, confirm}          manage codes
//	POST /api/tools/autodelete             {seconds, confirm}     manage codes
//	POST /api/tools/delete-all             {confirm}              manage codes
//	POST /api/tools/reset-downloads        {confirm}              manage users
//	GET  /api/audit?before=&limit=         the audit log          manage admins
//	GET  /api/users/{id}/deliveries        what a person received manage users
//	POST /api/users/{id}/reset-downloads   {slug?}                manage users
//
// A bulk call carries the phrase the admin typed; the server checks it against
// the CURRENT count, so a confirmation for 12 codes is refused when there are
// 13. Every one of these writes an audit row in the same transaction.

type toolStore interface {
	CountCodes(ctx context.Context) (int, error)
	CountedDeliveries(ctx context.Context) (int, error)
	RunBulk(ctx context.Context, actor int64, a bulk.Action, arg int, typed string) (int, error)
	ResetUserDownloads(ctx context.Context, actor, telegramID int64, slug string) (int, error)
	UserDeliveries(ctx context.Context, telegramID int64, limit int) ([]store.UserDelivery, error)
	AuditLog(ctx context.Context, limit int, before int64) ([]store.Audit, error)
}

func init() { registrars = append(registrars, registerTools) }

type toolsView struct {
	Codes      int               `json:"codes"`
	Deliveries int               `json:"counted_deliveries"`
	Phrases    map[string]string `json:"phrases"`
	MaxMinutes int               `json:"max_autodelete_minutes"`
	MaxSeconds int               `json:"max_autodelete_seconds"`
}

type userDeliveryView struct {
	Slug    string    `json:"slug"`
	Title   string    `json:"title"`
	Counted int       `json:"counted"`
	Total   int       `json:"total"`
	Last    time.Time `json:"last"`
}

type auditView struct {
	ID     int64     `json:"id"`
	Actor  int64     `json:"actor"`
	Action string    `json:"action"`
	Target string    `json:"target"`
	Detail string    `json:"detail"`
	At     time.Time `json:"at"`
}

func registerTools(h *Handler, mux *http.ServeMux) {
	ts, ok := storeAs[toolStore](h)
	if !ok {
		return
	}
	mux.HandleFunc("GET /api/tools", func(w http.ResponseWriter, r *http.Request) {
		if !h.requireAny(w, r, admin.ManageCodes, admin.ManageUsers) {
			return
		}
		codes, err1 := ts.CountCodes(r.Context())
		del, err2 := ts.CountedDeliveries(r.Context())
		if err1 != nil || err2 != nil {
			fail(w, http.StatusInternalServerError, "could not read")
			return
		}
		reply(w, http.StatusOK, toolsView{Codes: codes, Deliveries: del, MaxMinutes: code.MaxAutoDeleteSeconds / 60, MaxSeconds: code.MaxAutoDeleteSeconds,
			Phrases: map[string]string{
				"protect": bulk.Phrase(bulk.Protect, codes), "autodelete": bulk.Phrase(bulk.AutoDelete, codes),
				"delete_all": bulk.Phrase(bulk.DeleteAll, codes), "reset_downloads": bulk.Phrase(bulk.ResetDownload, del),
			}})
	})
	run := func(w http.ResponseWriter, r *http.Request, a bulk.Action, arg int, typed string) {
		n, err := ts.RunBulk(r.Context(), adminOf(r).TelegramID, a, arg, typed)
		switch {
		case errors.Is(err, store.ErrNotConfirmed):
			fail(w, http.StatusUnprocessableEntity, "the confirmation does not match; reload and type it again")
		case errors.Is(err, store.ErrInvalid):
			fail(w, http.StatusBadRequest, "that value is not allowed")
		case err != nil:
			h.log.Error("bulk", "action", a, "err", err)
			fail(w, http.StatusInternalServerError, "could not apply")
		default:
			reply(w, http.StatusOK, map[string]int{"changed": n})
		}
	}
	mux.HandleFunc("POST /api/tools/protect", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		var in struct {
			On      bool   `json:"on"`
			Confirm string `json:"confirm"`
		}
		if !decode(w, r, &in) {
			return
		}
		arg := 0
		if in.On {
			arg = 1
		}
		run(w, r, bulk.Protect, arg, in.Confirm)
	})
	mux.HandleFunc("POST /api/tools/autodelete", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		var in struct {
			Minutes *int   `json:"minutes"`
			Seconds *int   `json:"seconds"`
			Confirm string `json:"confirm"`
		}
		if !decode(w, r, &in) {
			return
		}
		seconds, valid := readDelaySeconds(in.Seconds, in.Minutes, 0)
		if !valid {
			fail(w, http.StatusBadRequest, "auto-delete must be between 0 and 172800 seconds")
			return
		}
		run(w, r, bulk.AutoDelete, seconds, in.Confirm)
	})
	mux.HandleFunc("POST /api/tools/delete-all", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		var in struct {
			Confirm string `json:"confirm"`
		}
		if !decode(w, r, &in) {
			return
		}
		run(w, r, bulk.DeleteAll, 0, in.Confirm)
	})
	mux.HandleFunc("POST /api/tools/reset-downloads", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageUsers) {
			return
		}
		var in struct {
			Confirm string `json:"confirm"`
		}
		if !decode(w, r, &in) {
			return
		}
		run(w, r, bulk.ResetDownload, 0, in.Confirm)
	})

	mux.HandleFunc("GET /api/audit", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageAdmins) {
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
		rows, err := ts.AuditLog(r.Context(), limit, before)
		if err != nil {
			fail(w, http.StatusInternalServerError, "could not read")
			return
		}
		out := make([]auditView, len(rows))
		for i, a := range rows {
			out[i] = auditView{ID: a.ID, Actor: a.Actor, Action: a.Action, Target: a.Target, Detail: a.Detail, At: a.At}
		}
		reply(w, http.StatusOK, map[string]any{"rows": out})
	})

	userID := func(w http.ResponseWriter, r *http.Request) (int64, bool) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			fail(w, http.StatusBadRequest, "a user id is a number")
			return 0, false
		}
		return id, true
	}
	mux.HandleFunc("GET /api/users/{id}/deliveries", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageUsers) {
			return
		}
		id, ok := userID(w, r)
		if !ok {
			return
		}
		rows, err := ts.UserDeliveries(r.Context(), id, 100)
		if err != nil {
			fail(w, http.StatusInternalServerError, "could not read")
			return
		}
		out := make([]userDeliveryView, len(rows))
		for i, d := range rows {
			out[i] = userDeliveryView{Slug: d.Slug, Title: d.Title, Counted: d.Counted, Total: d.Total, Last: d.Last}
		}
		reply(w, http.StatusOK, map[string]any{"deliveries": out})
	})
	mux.HandleFunc("POST /api/users/{id}/reset-downloads", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageUsers) {
			return
		}
		id, ok := userID(w, r)
		if !ok {
			return
		}
		var in struct {
			Slug string `json:"slug"`
		}
		if r.ContentLength != 0 && !decode(w, r, &in) {
			return
		}
		n, err := ts.ResetUserDownloads(r.Context(), adminOf(r).TelegramID, id, in.Slug)
		if err != nil {
			h.log.Error("reset downloads", "err", err)
			fail(w, http.StatusInternalServerError, "could not reset")
			return
		}
		reply(w, http.StatusOK, map[string]int{"changed": n})
	})
}
