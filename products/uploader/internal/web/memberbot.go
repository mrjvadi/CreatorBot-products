package web

import (
	"context"
	"net/http"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/lockverify"
)

// The renter's paired ممبر bot («ربات ممبر»). Pairing is driven by the owner's
// browser through kit/link's routes (GET/PUT/DELETE /api/links, ...); what is
// added here is the channel list the lock picker offers:
//
//	GET /api/member/channels   settings or codes   {enabled, channels, unreachable}
//
// and the check that a lock is only saved on a chat somebody can check.

// Ext keys the host fills in Options.Ext.
const (
	// ExtMemberBot is a MemberBot.
	ExtMemberBot = "memberbot.hub"
	// ExtMemberLinks is a MemberLinks.
	ExtMemberLinks = "memberbot.links"
)

// MemberBot is what the panel needs from the renter's ممبر: whether a chat can
// be checked, and the channels it covers. *memberlink.Hub implements it.
type MemberBot interface {
	lockverify.Members
	Channels(ctx context.Context) memberlink.Listing
}

// MemberLinks is the pairing store and this bot's identity on the bus.
type MemberLinks struct {
	Store link.Store
	Self  link.Self
}

func init() { registrars = append(registrars, registerMemberBot) }

func registerMemberBot(h *Handler, mux *http.ServeMux) {
	if l, ok := ext[MemberLinks](h, ExtMemberLinks); ok {
		link.Routes(mux, l.Store, l.Self, func(r *http.Request) bool { return adminOf(r).Can(admin.ManageSettings) })
	}
	if hub, ok := ext[MemberBot](h, ExtMemberBot); ok {
		mux.HandleFunc("GET /api/member/channels", func(w http.ResponseWriter, r *http.Request) {
			if h.requireAny(w, r, admin.ManageSettings, admin.ManageCodes) {
				reply(w, http.StatusOK, hub.Channels(r.Context()))
			}
		})
	}
}

// memberBot is the paired ممبر as the lock check wants it, or nil when the
// host wired none (the bot alone then decides).
func (h *Handler) memberBot() lockverify.Members {
	if m, ok := ext[MemberBot](h, ExtMemberBot); ok {
		return m
	}
	return nil
}

// verifyNewLocks answers 422 (or 502) and reports false when one of the chats
// in want, that was not already locked, can be checked by nobody. Locks that
// were already saved are never re-judged: the ممبر may be down or gone, and
// the bot's own view still decides for them.
func (h *Handler) verifyNewLocks(w http.ResponseWriter, r *http.Request, have, want []int64) bool {
	m := h.memberBot()
	if m == nil {
		return true
	}
	saved := make(map[int64]bool, len(have))
	for _, c := range have {
		saved[c] = true
	}
	for _, c := range want {
		if saved[c] {
			continue
		}
		ok, how := m.Verifiable(r.Context(), c)
		switch {
		case ok:
		case how == "unavailable":
			fail(w, http.StatusBadGateway, "Telegram did not answer; try again")
			return false
		default:
			fail(w, http.StatusUnprocessableEntity, "Nobody can check that channel. Make the bot or the member bot an admin there")
			return false
		}
	}
	return true
}
