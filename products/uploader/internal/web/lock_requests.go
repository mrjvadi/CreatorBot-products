package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/uploader/internal/lockverify"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The «a join request is enough» switch of a lock.

type requestCounter interface {
	JoinRequestCounts(ctx context.Context, chats []int64) (map[int64]int, error)
}

// requestCounts is, per chat, the pending join requests; nil when unknown.
func (h *Handler) requestCounts(ctx context.Context, chats []int64) map[int64]int {
	rc, ok := storeAs[requestCounter](h)
	if !ok {
		return nil
	}
	n, err := rc.JoinRequestCounts(ctx, chats)
	if err != nil {
		h.log.Warn("count join requests", "err", err)
	}
	return n
}

// requestPatch adds the switch to p. Switching on makes the request link, or
// answers the request with why it cannot be made.
func (h *Handler) requestPatch(w http.ResponseWriter, r *http.Request, ls lockLibStore, id int64, on bool, p *store.LockPatch) bool {
	p.JoinRequest = &on
	if !on {
		return true
	}
	l, err := ls.Lock(r.Context(), id)
	if err != nil {
		h.lockError(w, err)
		return false
	}
	api, ok := h.chatAPI()
	if !ok {
		fail(w, http.StatusServiceUnavailable, "this bot cannot check channels right now")
		return false
	}
	if l.Kind != forcejoin.KindChat {
		fail(w, http.StatusBadRequest, "Only a channel or group can accept join requests")
		return false
	}
	url, err := lockverify.RequestLink(r.Context(), api, l.ChatID)
	switch {
	case err == nil:
		p.RequestURL = &url
		return true
	case errors.Is(err, lockverify.ErrPublicChat):
		fail(w, http.StatusUnprocessableEntity, "This chat has a public username, so people join it directly. Join requests work only for a private chat")
	case errors.Is(err, lockverify.ErrBotNotAdmin):
		fail(w, http.StatusUnprocessableEntity, "This bot itself must be an admin there: Telegram sends join requests only to admins")
	case errors.Is(err, lockverify.ErrNoInviteRight):
		fail(w, http.StatusUnprocessableEntity, "The bot is an admin there but may not invite users. Turn that right on and try again")
	default:
		h.log.Warn("make request link", "err", err)
		fail(w, http.StatusBadGateway, "Telegram did not answer; try again")
	}
	return false
}
