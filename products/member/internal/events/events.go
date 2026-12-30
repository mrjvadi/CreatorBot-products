// Package events turns what Telegram tells the bot about people in its
// channels (chat_member, chat_join_request) into the cache, the join requests
// and the daily counters. It never replies, never approves, never declines
// and never deletes anything in a channel (M10).
package events

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/mrjvadi/platform-sdk-go/membercheck"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/member/internal/rules"
	"github.com/mrjvadi/products/member/internal/store"
)

// Store is the part of the store the events use.
type Store interface {
	Channel(ctx context.Context, chatID int64) (store.Channel, error)
	AddRequest(ctx context.Context, chatID, userID int64, at time.Time, linkName string) (bool, error)
	DropRequest(ctx context.Context, chatID, userID int64) error
	Bump(ctx context.Context, at time.Time, chatID int64, kind, linkName string) error
	RequestLink(ctx context.Context, chatID, userID int64) (string, error)
}

// Stays keeps who came in through a link and left; *stays.Stays implements it.
type Stays interface {
	Joined(ctx context.Context, chatID, userID int64, linkName string, at time.Time)
	Left(ctx context.Context, chatID, userID int64, at time.Time)
}

// Cache is told about a user's new standing at once.
type Cache interface {
	OnChatMember(u tg.ChatMemberUpdated)
}

// Handler is safe for concurrent use.
type Handler struct {
	st    Store
	cache Cache
	now   func() time.Time
	log   *slog.Logger
	// Stays is optional; set it before the updates start.
	Stays Stays
}

// New builds a handler; now and log may be nil.
func New(s Store, c Cache, now func() time.Time, log *slog.Logger) *Handler {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	return &Handler{st: s, cache: c, now: now, log: log}
}

// known reports whether chatID is one of the bot's channels. Updates about
// any other chat are not the bot's business.
func (h *Handler) known(ctx context.Context, chatID int64) bool {
	_, err := h.st.Channel(ctx, chatID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		h.log.Warn("channel lookup", "chat", chatID, "err", err)
	}
	return err == nil
}

// OnChatMember handles a person's standing changing in a channel.
func (h *Handler) OnChatMember(ctx context.Context, u tg.ChatMemberUpdated) {
	if !h.known(ctx, u.Chat.ID) {
		return
	}
	next, ok := membercheck.MapStatus(u.NewChatMember)
	user := u.NewChatMember.User.ID
	if !ok || user == 0 {
		return
	}
	h.cache.OnChatMember(u)
	// Read before it is forgotten: an approved request's join may not say
	// which link it came through.
	asked := h.askedThrough(ctx, u.Chat.ID, user)
	if rules.ForgetsRequestOnEvent(next) {
		if err := h.st.DropRequest(ctx, u.Chat.ID, user); err != nil {
			h.log.Warn("forgetting a join request", "chat", u.Chat.ID, "err", err)
		}
	}
	old, ok := membercheck.MapStatus(u.OldChatMember)
	if !ok {
		return
	}
	name := ""
	if u.InviteLink != nil {
		name = u.InviteLink.Name
	}
	switch rules.Classify(old, next) {
	case rules.Joined:
		h.bump(ctx, u.Date, u.Chat.ID, store.KindJoined, name)
		if h.Stays != nil {
			if name == "" {
				name = asked
			}
			h.Stays.Joined(ctx, u.Chat.ID, user, name, h.at(u.Date))
		}
	case rules.Left:
		h.bump(ctx, u.Date, u.Chat.ID, store.KindLeft, "")
		if h.Stays != nil {
			h.Stays.Left(ctx, u.Chat.ID, user, h.at(u.Date))
		}
	}
}

func (h *Handler) askedThrough(ctx context.Context, chat, user int64) string {
	if h.Stays == nil {
		return ""
	}
	name, err := h.st.RequestLink(ctx, chat, user)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		h.log.Warn("reading a join request", "chat", chat, "err", err)
	}
	return name
}

// OnJoinRequest handles a person asking to join. Whether the request is
// approved is for the channel's admins; the bot only remembers it.
func (h *Handler) OnJoinRequest(ctx context.Context, r tg.ChatJoinRequest) {
	if !h.known(ctx, r.Chat.ID) || r.From.ID == 0 {
		return
	}
	name := ""
	if r.InviteLink != nil {
		name = r.InviteLink.Name
	}
	at := h.at(r.Date)
	fresh, err := h.st.AddRequest(ctx, r.Chat.ID, r.From.ID, at, name)
	if err != nil {
		h.log.Warn("remembering a join request", "chat", r.Chat.ID, "err", err)
		return
	}
	if fresh {
		h.bump(ctx, r.Date, r.Chat.ID, store.KindRequested, "")
	}
}

func (h *Handler) bump(ctx context.Context, unix, chatID int64, kind, linkName string) {
	if err := h.st.Bump(ctx, h.at(unix), chatID, kind, linkName); err != nil {
		h.log.Warn("counting", "kind", kind, "chat", chatID, "err", err)
	}
}

// at is the update's own date, or now when it carries none.
func (h *Handler) at(unix int64) time.Time {
	if unix <= 0 {
		return h.now()
	}
	return time.Unix(unix, 0)
}
