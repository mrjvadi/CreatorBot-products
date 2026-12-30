package web

import (
	"context"
	"net/http"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/guardian/internal/admin"
	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/memberlink"
)

// The owner's paired ممبر bot («ربات ممبر»). Pairing is driven by the owner's
// browser through kit/link's routes (GET/PUT/DELETE /api/links, ...), needing
// the permission to manage targets; what is added here is the channel list the
// lock picker offers:
//
//	GET /api/member/channels   manage_locks   {enabled, channels, unreachable}
//
// The lock routes (kit/forcejoin) also ask it whether it covers a chat.

// MemberBot is what the panel needs from the owner's ممبر. *memberlink.Hub
// implements it.
type MemberBot interface {
	// Verifiable says whether membership of chat can be checked at all.
	Verifiable(ctx context.Context, chat int64) (ok bool, how string)
	// Channel is the ممبر's own entry for chat, when it has one.
	Channel(ctx context.Context, chat int64) (linkv1.Channel, bool)
	// Channels lists what the ممبر can check.
	Channels(ctx context.Context) memberlink.Listing
}

func (h *Handler) memberRoutes(m *http.ServeMux) {
	if h.Links != nil {
		// With connections switched off nothing new is paired; what is there
		// can still be seen and removed.
		link.Routes(m, h.Links, h.Self, func(r *http.Request) bool {
			return adminOf(r).Can(admin.ManageTargets) &&
				(r.Method == http.MethodGet || r.Method == http.MethodDelete || h.Features.On(r.Context(), texts.FeatureConnected))
		})
	}
	if h.MemberBot != nil {
		m.HandleFunc("GET /api/member/channels", func(w http.ResponseWriter, r *http.Request) {
			if h.require(w, r, admin.ManageLocks) {
				reply(w, http.StatusOK, h.MemberBot.Channels(r.Context()))
			}
		})
	}
}
