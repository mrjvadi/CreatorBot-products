package web

import (
	"net/http"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/runreport"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

// ExtLockReports is the Options.Ext key of the lock reports (*forcejoin.Reports).
const ExtLockReports = "lock_reports"

func init() { registrars = append(registrars, registerLockReports) }

// registerLockReports mounts kit/runreport's routes: the reports, the limits
// and which parts of a report show.
func registerLockReports(h *Handler, mux *http.ServeMux) {
	x, ok := h.ext[ExtLockReports].(*forcejoin.Reports)
	settings, has := storeAs[runreport.Settings](h)
	if !ok || !has {
		return
	}
	reader, gated := storeAs[switches.Reader](h)
	runreport.Routes(mux, runreport.HTTP{Store: x.Runs, Settings: settings,
		Allow: func(r *http.Request) bool {
			return adminOf(r).Can(admin.ManageSettings) && (!gated || switches.On(r.Context(), reader, h.log, switches.ReportView))
		},
		Caller: func(r *http.Request) int64 { return adminOf(r).TelegramID },
		Bot:    func() string { return h.username }})
}
