package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/grouping"
	"github.com/mrjvadi/products/uploader/internal/postimport"
	"github.com/mrjvadi/products/uploader/internal/postlink"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Bringing files in. The bot does the work; the panel sets the grouping
// switch, starts an import from two links and watches or cancels it. Who may
// read the channel is decided by the bot before it reads anything.
//
//	GET  /api/intake                     {grouping, job}            (manage codes or settings)
//	PUT  /api/intake/grouping            {on, window}               (manage settings)
//	POST /api/intake/import              {first, last, mode}        (manage codes)
//	POST /api/intake/import/{id}/cancel                             (manage codes)
//
// A refusal carries a stable "reason": bad_link, other_channel, bad_range,
// bad_mode, bad_window, running, gone.

type intakeWebStore interface {
	CreateImport(ctx context.Context, j postimport.Job) (postimport.Job, error)
	LatestImport(ctx context.Context) (postimport.Job, error)
	CancelImport(ctx context.Context, id int64) error
}

var _ intakeWebStore = (*store.Store)(nil)

func init() { registrars = append(registrars, registerIntake) }

type groupingView struct {
	On     bool `json:"on"`
	Window int  `json:"window"`
	Min    int  `json:"min_window"`
	Max    int  `json:"max_window"`
}

type importView struct {
	ID        int64     `json:"id"`
	State     string    `json:"state"`
	Reason    string    `json:"reason"`
	Source    string    `json:"source"`
	Title     string    `json:"title"`
	Mode      string    `json:"mode"`
	First     int64     `json:"first"`
	Last      int64     `json:"last"`
	Total     int       `json:"total"`
	Read      int       `json:"read"`
	Found     int       `json:"found"`
	Imported  int       `json:"imported"`
	Skipped   int       `json:"skipped"`
	Failed    int       `json:"failed"`
	Codes     int       `json:"codes"`
	CreatedAt time.Time `json:"created_at"`
}

func viewImport(j postimport.Job) importView {
	return importView{ID: j.ID, State: string(j.State), Reason: string(j.Reason), Source: j.Source, Title: j.Title, Mode: string(j.Mode),
		First: j.First, Last: j.Last, Total: j.Total(), Read: j.Read(), Found: j.Found, Imported: j.Imported(),
		Skipped: j.Skipped, Failed: j.Failed, Codes: j.Codes, CreatedAt: j.CreatedAt}
}

type intakeAPI struct {
	h  *Handler
	st intakeWebStore
}

func registerIntake(h *Handler, mux *http.ServeMux) {
	st, ok := storeAs[intakeWebStore](h)
	if !ok {
		return
	}
	a := intakeAPI{h: h, st: st}
	mux.HandleFunc("GET /api/intake", a.get)
	mux.HandleFunc("PUT /api/intake/grouping", a.putGrouping)
	mux.HandleFunc("POST /api/intake/import", a.start)
	mux.HandleFunc("POST /api/intake/import/{id}/cancel", a.cancel)
}

func (a intakeAPI) grouping(ctx context.Context) (groupingView, error) {
	on, err := a.h.store.Setting(ctx, grouping.SettingOn)
	if err != nil {
		return groupingView{}, err
	}
	window, err := a.h.store.Setting(ctx, grouping.SettingWindow)
	return groupingView{On: on == "1", Window: int(grouping.Window(window) / time.Second),
		Min: grouping.MinWindow, Max: grouping.MaxWindow}, err
}

func (a intakeAPI) get(w http.ResponseWriter, r *http.Request) {
	if !a.h.requireAny(w, r, admin.ManageCodes, admin.ManageSettings) {
		return
	}
	g, err := a.grouping(r.Context())
	if err != nil {
		a.broken(w, "read grouping", err)
		return
	}
	var job *importView
	j, err := a.st.LatestImport(r.Context())
	switch {
	case err == nil:
		v := viewImport(j)
		job = &v
	case !errors.Is(err, store.ErrNotFound):
		a.broken(w, "read import", err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"grouping": g, "job": job})
}

func (a intakeAPI) broken(w http.ResponseWriter, what string, err error) {
	a.h.log.Error(what, "err", err)
	fail(w, http.StatusInternalServerError, "could not load")
}

func (a intakeAPI) putGrouping(w http.ResponseWriter, r *http.Request) {
	if !a.h.require(w, r, admin.ManageSettings) {
		return
	}
	var in struct {
		On     bool `json:"on"`
		Window int  `json:"window"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Window < grouping.MinWindow || in.Window > grouping.MaxWindow {
		failReason(w, http.StatusBadRequest, "the wait is 5 to 60 seconds", "bad_window")
		return
	}
	on := "0"
	if in.On {
		on = "1"
	}
	err := errors.Join(
		a.h.store.SetSetting(r.Context(), grouping.SettingWindow, strconv.Itoa(in.Window)),
		a.h.store.SetSetting(r.Context(), grouping.SettingOn, on))
	if err != nil {
		a.h.log.Error("save grouping", "err", err)
		fail(w, http.StatusInternalServerError, "could not save")
		return
	}
	reply(w, http.StatusOK, groupingView{On: in.On, Window: in.Window, Min: grouping.MinWindow, Max: grouping.MaxWindow})
}

// importRequest reads two links of one channel into a job.
func importRequest(first, last, mode string) (postimport.Job, string, string) {
	from, ok1 := postlink.Parse(first)
	to, ok2 := postlink.Parse(last)
	switch {
	case !ok1 || !ok2:
		return postimport.Job{}, "bad_link", "a post link looks like https://t.me/channel/12"
	case !postlink.SameChat(from.Chat, to.Chat):
		return postimport.Job{}, "other_channel", "both links must be of the same channel"
	case postimport.CheckRange(from.ID, to.ID) != nil:
		return postimport.Job{}, "bad_range", "the first post comes before the last, at most 200 messages"
	case !postimport.Mode(mode).Valid():
		return postimport.Job{}, "bad_mode", "choose how to make the codes"
	}
	return postimport.Job{Source: from.Chat, First: from.ID, Last: to.ID, Mode: postimport.Mode(mode)}, "", ""
}

func (a intakeAPI) start(w http.ResponseWriter, r *http.Request) {
	if !a.h.require(w, r, admin.ManageCodes) {
		return
	}
	var in struct {
		First string `json:"first"`
		Last  string `json:"last"`
		Mode  string `json:"mode"`
	}
	if !decode(w, r, &in) {
		return
	}
	job, reason, msg := importRequest(in.First, in.Last, in.Mode)
	if reason != "" {
		failReason(w, http.StatusBadRequest, msg, reason)
		return
	}
	job.UserID = adminOf(r).TelegramID
	created, err := a.st.CreateImport(r.Context(), job)
	switch {
	case errors.Is(err, store.ErrConflict):
		failReason(w, http.StatusConflict, "an import is already running", "running")
	case err != nil:
		a.h.log.Error("create import", "err", err)
		fail(w, http.StatusInternalServerError, "could not save")
	default:
		reply(w, http.StatusOK, viewImport(created))
	}
}

func (a intakeAPI) cancel(w http.ResponseWriter, r *http.Request) {
	if !a.h.require(w, r, admin.ManageCodes) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		failReason(w, http.StatusBadRequest, "an import id is a number", "gone")
		return
	}
	switch err := a.st.CancelImport(r.Context(), id); {
	case errors.Is(err, store.ErrNotFound):
		failReason(w, http.StatusNotFound, "this import has already ended", "gone")
	case err != nil:
		a.h.log.Error("cancel import", "err", err)
		fail(w, http.StatusInternalServerError, "could not save")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
