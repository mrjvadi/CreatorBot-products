package web

import (
	"context"
	"github.com/mrjvadi/products/kit/plantype"
	"net/http"

	"github.com/mrjvadi/products/guardian/internal/admin"
	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/runreport"
)

// linkName is the name of the invite links the guardian makes.
const linkName = "guardian"

// lockRoutes mounts the shared lock routes. Reading is open to every admin of
// the bot; changing needs the permission to manage locks.
func (h *Handler) lockRoutes(m *http.ServeMux) {
	verifier := forcejoin.Verifier{API: h.Messenger, Member: h.MemberBot, BotID: h.BotID}
	allow := func(r *http.Request) bool { return adminOf(r).Can(admin.ManageLocks) }
	repo := h.Store.LockRepo()
	if x := h.Reports; x != nil {
		repo = x.Track(repo)
		runreport.Routes(m, runreport.HTTP{Store: x.Runs, Settings: h.Store, Allow: allow,
			Caller: func(r *http.Request) int64 { return adminOf(r).TelegramID },
			Bot:    func() string { return h.BotUsername }})
	}
	forcejoin.Routes(m, forcejoin.HTTP{
		Service: forcejoin.Service{PlanProvider: plantype.Shared().Plan, Repo: repo, Verifier: verifier, LinkName: linkName},
		Allow:   allow,
		Off:     func(ctx context.Context) bool { return !h.Features.On(ctx, texts.FeatureLock) },
	})
}
