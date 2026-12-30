package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/lockverify"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Lane C: the lock library's API. Everything here is also a bot command
// (/gl, internal/bot/cmd_locks.go); the two go through the same store methods
// and the same lockverify check.
//
//	GET    /api/locks            the library, with usage, cap progress and stats
//	POST   /api/locks/check      resolve a chat and check the bot is admin there
//	POST   /api/locks            add a channel/group (verified) or a link
//	PATCH  /api/locks/{id}       mode, title, link, cap, on/off, reset progress
//	DELETE /api/locks/{id}
//	PUT    /api/locks/settings   the leave notice on/off
//
// Reading needs any of settings, codes or stats; changing needs settings. The
// errors are fixed English sentences, which the panel translates.

type lockLibStore interface {
	LockLibrary(ctx context.Context) ([]forcejoin.Lock, error)
	Lock(ctx context.Context, id int64) (forcejoin.Lock, error)
	UpsertLock(ctx context.Context, l forcejoin.Lock) (forcejoin.Lock, error)
	PatchLock(ctx context.Context, id int64, p store.LockPatch) (forcejoin.Lock, error)
	DeleteLock(ctx context.Context, id int64) error
	LockJoins(ctx context.Context) (map[int64]int, error)
	UsageCounts(ctx context.Context, chats []int64) (map[int64]int, error)
}

func init() { registrars = append(registrars, registerLocks) }

type libLockView struct {
	ID        int64      `json:"id"`
	Kind      string     `json:"kind"`
	Mode      string     `json:"mode"`
	ChatID    int64      `json:"chat_id,omitempty"`
	Title     string     `json:"title"`
	URL       string     `json:"url"`
	MemberCap int        `json:"member_cap"`
	Joins     int        `json:"joins"`
	Progress  float64    `json:"progress"`
	Active    bool       `json:"active"`
	OffReason string     `json:"off_reason"`
	Usage     int        `json:"usage"`
	Stats     *lockStats `json:"stats,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	// JoinRequest: a pending join request passes. Requests counts those not
	// seen joining; they are not part of Joins.
	JoinRequest bool `json:"join_request"`
	Requests    int  `json:"requests"`
}

type libraryView struct {
	Locks       []libLockView `json:"locks"`
	LeaveNotice bool          `json:"leave_notice"`
	// CanCheck is false when this build cannot verify a chat with Telegram;
	// adding a channel or group is then refused.
	CanCheck bool `json:"can_check"`
	Max      int  `json:"max_title"`
}

func registerLocks(h *Handler, mux *http.ServeMux) {
	ls, ok := storeAs[lockLibStore](h)
	if !ok {
		return
	}
	read := func(w http.ResponseWriter, r *http.Request) bool {
		return h.requireAny(w, r, admin.ManageSettings, admin.ManageCodes, admin.ViewStats)
	}
	mux.HandleFunc("GET /api/locks", func(w http.ResponseWriter, r *http.Request) {
		if !read(w, r) {
			return
		}
		h.listLocks(w, r, ls)
	})
	mux.HandleFunc("POST /api/locks/check", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		var in struct {
			Ref string `json:"ref"`
		}
		if !decode(w, r, &in) {
			return
		}
		res, ok := h.checkChat(w, r, in.Ref)
		if !ok {
			return
		}
		reply(w, http.StatusOK, res)
	})
	mux.HandleFunc("POST /api/locks", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		h.addLock(w, r, ls)
	})
	mux.HandleFunc("PATCH /api/locks/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		h.patchLock(w, r, ls)
	})
	mux.HandleFunc("DELETE /api/locks/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		id, ok := lockID(w, r)
		if !ok {
			return
		}
		if err := ls.DeleteLock(r.Context(), id); err != nil {
			h.lockError(w, err)
			return
		}
		reply(w, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("PUT /api/locks/settings", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		var in struct {
			LeaveNotice bool `json:"leave_notice"`
		}
		if !decode(w, r, &in) {
			return
		}
		v := "0"
		if in.LeaveNotice {
			v = "1"
		}
		if err := h.store.SetSetting(r.Context(), store.SettingLeaveNotice, v); err != nil {
			h.log.Error("set leave notice", "err", err)
			fail(w, http.StatusInternalServerError, "could not save")
			return
		}
		reply(w, http.StatusOK, map[string]bool{"leave_notice": in.LeaveNotice})
	})
}

func lockID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, "a lock id is a number")
		return 0, false
	}
	return id, true
}

func (h *Handler) listLocks(w http.ResponseWriter, r *http.Request, ls lockLibStore) {
	ctx := r.Context()
	locks, err := ls.LockLibrary(ctx)
	if err != nil {
		h.log.Error("list locks", "err", err)
		fail(w, http.StatusInternalServerError, "could not load locks")
		return
	}
	var chats []int64
	for _, l := range locks {
		if l.Kind == forcejoin.KindChat {
			chats = append(chats, l.ChatID)
		}
	}
	usage, err := ls.UsageCounts(ctx, chats)
	if err != nil {
		h.log.Warn("lock usage", "err", err)
	}
	joins, err := ls.LockJoins(ctx)
	if err != nil {
		h.log.Warn("lock joins", "err", err)
	}
	stats, err := h.store.LockStatsFor(ctx, chats)
	if err != nil {
		h.log.Warn("lock stats", "err", err)
	}
	requests := h.requestCounts(ctx, chats)
	out := libraryView{Locks: make([]libLockView, 0, len(locks)), LeaveNotice: true, Max: forcejoin.MaxTitle}
	if v, _ := h.store.Setting(ctx, store.SettingLeaveNotice); v == "0" {
		out.LeaveNotice = false
	}
	_, out.CanCheck = h.chatAPI()
	for _, l := range locks {
		v := libLockView{ID: l.ID, Kind: string(l.Kind), Mode: string(l.Mode), ChatID: l.ChatID, Title: l.Title, URL: l.URL,
			MemberCap: l.MemberCap, Active: l.Active, OffReason: l.OffReason, CreatedAt: l.CreatedAt,
			JoinRequest: l.JoinRequest, Requests: requests[l.ChatID]}
		if l.Kind == forcejoin.KindChat {
			v.Usage, v.Joins = usage[l.ChatID], joins[l.ID]
			v.Progress = forcejoin.Progress(l.MemberCap, v.Joins)
			if stats != nil {
				v.Stats = lockStatsView(stats, l.ChatID)
			}
		}
		out.Locks = append(out.Locks, v)
	}
	reply(w, http.StatusOK, out)
}

// chatAPI is the Telegram access the check needs: the Messenger, when it is
// the real client.
func (h *Handler) chatAPI() (lockverify.API, bool) {
	api, ok := h.msg.(lockverify.API)
	return api, ok
}

type checkedChat struct {
	ChatID   int64  `json:"chat_id"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	AutoLink bool   `json:"auto_link"`
}

// checkChat resolves ref and checks the bot is admin there, answering the
// request itself on failure.
func (h *Handler) checkChat(w http.ResponseWriter, r *http.Request, raw string) (checkedChat, bool) {
	api, ok := h.chatAPI()
	if !ok {
		fail(w, http.StatusServiceUnavailable, "this bot cannot check channels right now")
		return checkedChat{}, false
	}
	ref, ok := forcejoin.ParseRef(raw)
	if !ok {
		fail(w, http.StatusBadRequest, "Enter a @username, a chat id or a public t.me link")
		return checkedChat{}, false
	}
	res, err := lockverify.VerifyVia(r.Context(), api, h.memberBot(), ref)
	switch {
	case err == nil:
		return checkedChat{ChatID: res.ChatID, Type: res.Type, Title: res.Title, URL: res.URL, AutoLink: res.AutoLink}, true
	case errors.Is(err, lockverify.ErrNoSuchChat):
		fail(w, http.StatusUnprocessableEntity, "No such channel or group, or the bot cannot see it")
	case errors.Is(err, lockverify.ErrNotAGroupOrChannel):
		fail(w, http.StatusUnprocessableEntity, "That is not a channel or a group")
	case errors.Is(err, lockverify.ErrBotNotAdmin):
		fail(w, http.StatusUnprocessableEntity, "The bot is not an admin there. Make it an admin and try again")
	default:
		h.log.Warn("check lock chat", "err", err)
		fail(w, http.StatusBadGateway, "Telegram did not answer; try again")
	}
	return checkedChat{}, false
}

type addLockIn struct {
	Kind      string `json:"kind"` // chat | link
	Ref       string `json:"ref"`  // chat: @username, id or t.me link
	Mode      string `json:"mode"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	MemberCap int    `json:"member_cap"`
}

func (h *Handler) addLock(w http.ResponseWriter, r *http.Request, ls lockLibStore) {
	var in addLockIn
	if !decode(w, r, &in) {
		return
	}
	l := forcejoin.Lock{Mode: forcejoin.Mode(in.Mode), Title: strings.TrimSpace(in.Title), URL: strings.TrimSpace(in.URL),
		MemberCap: in.MemberCap, CreatedBy: adminOf(r).TelegramID}
	switch forcejoin.Kind(in.Kind) {
	case forcejoin.KindChat:
		if l.Mode == "" {
			l.Mode = forcejoin.Mandatory
		}
		res, ok := h.checkChat(w, r, in.Ref)
		if !ok {
			return
		}
		l.Kind, l.ChatID = forcejoin.KindChat, res.ChatID
		if l.Title == "" {
			l.Title = res.Title
		}
		if l.URL == "" {
			l.URL = res.URL
		}
	case forcejoin.KindLink:
		l.Kind, l.Mode, l.MemberCap = forcejoin.KindLink, forcejoin.Optional, 0
	default:
		fail(w, http.StatusBadRequest, "kind must be chat or link")
		return
	}
	saved, err := ls.UpsertLock(r.Context(), l)
	if err != nil {
		h.lockError(w, err)
		return
	}
	reply(w, http.StatusCreated, h.oneLock(r.Context(), ls, saved))
}

type patchLockIn struct {
	Mode          *string `json:"mode"`
	Title         *string `json:"title"`
	URL           *string `json:"url"`
	MemberCap     *int    `json:"member_cap"`
	Active        *bool   `json:"active"`
	ResetProgress bool    `json:"reset_progress"`
	JoinRequest   *bool   `json:"join_request"`
}

func (h *Handler) patchLock(w http.ResponseWriter, r *http.Request, ls lockLibStore) {
	id, ok := lockID(w, r)
	if !ok {
		return
	}
	var in patchLockIn
	if !decode(w, r, &in) {
		return
	}
	p := store.LockPatch{Title: in.Title, URL: in.URL, MemberCap: in.MemberCap, Active: in.Active, ResetProgress: in.ResetProgress}
	if in.Mode != nil {
		m := forcejoin.Mode(*in.Mode)
		if m != forcejoin.Mandatory && m != forcejoin.Optional {
			fail(w, http.StatusBadRequest, "mode must be mandatory or optional")
			return
		}
		p.Mode = &m
	}
	if in.JoinRequest != nil && !h.requestPatch(w, r, ls, id, *in.JoinRequest, &p) {
		return
	}
	saved, err := ls.PatchLock(r.Context(), id, p)
	if err != nil {
		h.lockError(w, err)
		return
	}
	reply(w, http.StatusOK, h.oneLock(r.Context(), ls, saved))
}

// oneLock is a lock in the list's shape.
func (h *Handler) oneLock(ctx context.Context, ls lockLibStore, l forcejoin.Lock) libLockView {
	v := libLockView{ID: l.ID, Kind: string(l.Kind), Mode: string(l.Mode), ChatID: l.ChatID, Title: l.Title, URL: l.URL,
		MemberCap: l.MemberCap, Active: l.Active, OffReason: l.OffReason, CreatedAt: l.CreatedAt, JoinRequest: l.JoinRequest}
	if l.Kind == forcejoin.KindChat {
		v.Requests = h.requestCounts(ctx, []int64{l.ChatID})[l.ChatID]
		if u, err := ls.UsageCounts(ctx, []int64{l.ChatID}); err == nil {
			v.Usage = u[l.ChatID]
		}
		if j, err := ls.LockJoins(ctx); err == nil {
			v.Joins = j[l.ID]
			v.Progress = forcejoin.Progress(l.MemberCap, v.Joins)
		}
	}
	return v
}

func (h *Handler) lockError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "no such lock")
	case errors.Is(err, store.ErrLockCapReached):
		fail(w, http.StatusConflict, "The member cap is already reached. Raise the cap or reset the count")
	case errors.Is(err, store.ErrInvalid):
		fail(w, http.StatusBadRequest, strings.TrimSuffix(err.Error(), ": invalid"))
	default:
		h.log.Error("lock", "err", err)
		fail(w, http.StatusInternalServerError, "could not save the lock")
	}
}
