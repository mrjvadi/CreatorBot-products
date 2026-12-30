package bot

import (
	"context"
	"slices"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/membership"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/gate"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

// Locks where a join request is enough. The bot stores requests and counts them
// as passing; it never approves or declines one, and never counts one as a join.

type requestStore interface {
	LockForChat(ctx context.Context, chat int64) (forcejoin.Lock, error)
	LockLibrary(ctx context.Context) ([]forcejoin.Lock, error)
	AddJoinRequest(ctx context.Context, chat, user int64, at time.Time) error
	JoinRequest(ctx context.Context, chat, user int64) (exists, joined bool, err error)
	MarkRequestJoined(ctx context.Context, chat, user int64) error
	DropJoinRequest(ctx context.Context, chat, user int64) error
	JoinRequestCounts(ctx context.Context, chats []int64) (map[int64]int, error)
}

func (b *Bot) requests() (requestStore, bool) { return storeAs[requestStore](b) }

func init() {
	RegisterUpdateHandler(UpdateHandler{Name: "locks.joinrequest", Allowed: []string{tg.UpdateChatJoinRequest}, Run: onJoinRequest})
	// After the locks and the ads have asked who is a member.
	RegisterEvidenceProvider(EvidenceProvider{Name: "join_request", Order: 40, Run: requestEvidence})
}

func onJoinRequest(ctx context.Context, b *Bot, u tg.Update) bool {
	r := u.ChatJoinRequest
	if r == nil {
		return false
	}
	rs, ok := b.requests()
	if !ok || r.From.IsBot {
		return true
	}
	l, err := rs.LockForChat(ctx, r.Chat.ID)
	if err != nil || !l.JoinRequest {
		return true // not a chat whose lock counts requests
	}
	at := b.now()
	if r.Date > 0 {
		at = time.Unix(r.Date, 0)
	}
	if err := rs.AddJoinRequest(ctx, r.Chat.ID, r.From.ID, at); err != nil {
		b.log.Warn("join request not recorded", "chat", r.Chat.ID, "err", err)
		b.noteError(err)
	}
	return true
}

// trackRequest keeps a stored request true to what Telegram reports: joined
// once seen inside, gone once the person leaves or is banned.
func (b *Bot) trackRequest(ctx context.Context, chat, user int64, was, is bool, status string) {
	rs, ok := b.requests()
	if !ok {
		return
	}
	if err := forcejoin.Track(ctx, rs, chat, user, was, is, status == "kicked"); err != nil {
		b.log.Warn("join request not updated", "chat", chat, "err", err)
	}
}

// requestChats is the chats whose lock accepts a request, with their link.
func (b *Bot) requestChats(ctx context.Context) (map[int64]string, error) {
	rs, ok := b.requests()
	if !ok {
		return nil, nil
	}
	locks, err := rs.LockLibrary(ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64]string{}
	for _, l := range locks {
		if l.Kind == forcejoin.KindChat && l.JoinRequest {
			out[l.ChatID] = l.RequestURL
		}
	}
	return out, nil
}

// requestURL is the request link of a chat's lock, "" when it has none.
func (b *Bot) requestURL(ctx context.Context, chat int64) string {
	chats, err := b.requestChats(ctx)
	if err != nil {
		b.log.Warn("read locks", "err", err)
	}
	return chats[chat]
}

// requestEvidence lets a stored request pass the lock of its chat. It only ever
// adds a pass for a chat with the switch on; a platform sponsor's chat is paid
// per real join and is never passed this way. When the rows cannot be read
// nothing is passed.
func requestEvidence(ctx context.Context, b *Bot, c code.Code, user int64, ev *gate.Evidence) (unverifiable bool) {
	chats, err := b.requestChats(ctx)
	if err != nil {
		b.log.Warn("read locks", "err", err)
		return true
	}
	sponsored := b.sponsored.ChatIDs()
	for _, chat := range append(append(append([]int64(nil), c.Gates.RequireMembership...), ev.Sponsored...), ev.Optional...) {
		if _, on := chats[chat]; !on || slices.Contains(sponsored, chat) {
			continue
		}
		if b.passesByRequest(ctx, chat, user, ev) {
			ev.Member[chat] = true
		}
	}
	return false
}

func (b *Bot) passesByRequest(ctx context.Context, chat, user int64, ev *gate.Evidence) bool {
	rs, ok := b.requests()
	if !ok || !b.switchedOn(ctx, switches.JoinRequests) {
		return false
	}
	seen := membership.Unknown
	if in, known := ev.Member[chat]; in {
		seen = membership.In
	} else if known {
		seen = membership.Out
	}
	pass, err := forcejoin.Passes(ctx, rs, chat, user, seen)
	if err != nil {
		b.log.Warn("join request", "chat", chat, "err", err)
	}
	return pass
}
