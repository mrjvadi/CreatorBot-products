// Package check answers "is this user in that chat?" for the customer's other
// bots. It puts three things together: the membership verdict from
// membercheck (cache, one call for identical questions, Telegram's rate
// limit), the join requests the bot has seen, and the channel's own rules.
//
// Fail direction (rules/25-code-quality.md #15): this decides whether a person
// may pass, so everything that goes wrong becomes "unknown", which never lets
// anyone in.
package check

import (
	"context"
	"errors"
	"log/slog"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/membercheck"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/member/internal/rules"
	"github.com/mrjvadi/products/member/internal/store"
)

// ErrLimited: one asker is asking faster than allowed; asking later is fine.
var ErrLimited = errors.New("check: too many questions from this bot")

// Channels is where the channels the bot administers are read.
type Channels interface {
	Channel(ctx context.Context, chatID int64) (store.Channel, error)
	Channels(ctx context.Context) ([]store.Channel, error)
}

// Requests is where join requests are read and forgotten.
type Requests interface {
	HasRequest(ctx context.Context, chatID, userID int64, since time.Time) (bool, error)
	DropRequest(ctx context.Context, chatID, userID int64) error
}

// Service is safe for concurrent use.
type Service struct {
	checker *membercheck.Checker
	chans   Channels
	reqs    Requests
	now     func() time.Time
	log     *slog.Logger
	// Requests reports whether pending join requests may count at all
	// (the owner's switch); nil: each channel decides alone.
	Accepting func(ctx context.Context) bool
}

func (s *Service) accepting(ctx context.Context, channel bool) bool {
	return channel && (s.Accepting == nil || s.Accepting(ctx))
}

// New builds the service. t is the Bot API (nil: every check is unknown), now
// the clock (nil: real time), log may be nil.
func New(t membercheck.Telegram, chans Channels, reqs Requests, now func() time.Time, log *slog.Logger) *Service {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	cfg := membercheck.Config{MemberTTL: rules.MemberTTL, NonMemberTTL: rules.AbsentTTL, TGRate: rules.TelegramPerSecond}
	return &Service{checker: membercheck.New(t, cfg, now, log), chans: chans, reqs: reqs, now: now, log: log}
}

// Check answers for one user in one chat, asked by the bot named caller.
//
//   - A chat that is not one of the bot's channels is unknown without asking
//     Telegram (M5), and so is a channel it has lost (M4).
//   - Member passes; a pending join request passes only when the channel
//     accepts requests (M1); unknown never passes.
//   - The only error is ErrLimited, or a database failure that left the bot
//     unable to say anything at all.
func (s *Service) Check(ctx context.Context, caller string, chatID, userID int64) (linkv1.CheckResult, error) {
	unknown := linkv1.CheckResult{State: linkv1.StateUnknown, CheckedAt: s.now().UnixMilli()}
	ch, err := s.chans.Channel(ctx, chatID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return unknown, nil
	case err != nil:
		return unknown, err
	case !ch.OK():
		return unknown, nil
	}
	res, err := s.checker.Check(ctx, caller, chatID, userID)
	if errors.Is(err, membercheck.ErrCallerLimited) {
		return unknown, ErrLimited
	}
	if err != nil {
		return unknown, err
	}
	requested := res.Verdict == membercheck.Out && s.hasRequest(ctx, chatID, userID, res.Status)
	state, pass := rules.Decide(res.Verdict, requested, s.accepting(ctx, ch.AcceptRequests))
	return linkv1.CheckResult{State: state, Pass: pass, CheckedAt: res.CheckedAt.UnixMilli()}, nil
}

// hasRequest tells whether an "out" user has a live join request. A user
// Telegram calls kicked has none (M2); a database that cannot answer means
// "no request", which can only turn a pass into a refusal.
func (s *Service) hasRequest(ctx context.Context, chatID, userID int64, status membercheck.Status) bool {
	if status == membercheck.StatusKicked {
		if err := s.reqs.DropRequest(ctx, chatID, userID); err != nil {
			s.log.Warn("forgetting a kicked user's request", "chat", chatID, "err", err)
		}
		return false
	}
	has, err := s.reqs.HasRequest(ctx, chatID, userID, s.now().Add(-rules.RequestKeep))
	if err != nil {
		s.log.Warn("reading a join request", "chat", chatID, "err", err)
		return false
	}
	return has
}

// OnChatMember makes a user's new standing known at once (M6).
func (s *Service) OnChatMember(u tg.ChatMemberUpdated) { s.checker.OnChatMember(u) }

// OnMyChatMember makes the bot's own new standing known at once.
func (s *Service) OnMyChatMember(u tg.ChatMemberUpdated) { s.checker.OnMyChatMember(u) }

// Channels lists what the bot can be asked about, for another bot's channel
// picker. Lost channels are listed, marked not ok.
func (s *Service) Channels(ctx context.Context) (linkv1.ChannelsResult, error) {
	cs, err := s.chans.Channels(ctx)
	if err != nil {
		return linkv1.ChannelsResult{}, err
	}
	out := linkv1.ChannelsResult{Channels: make([]linkv1.Channel, 0, len(cs))}
	for _, c := range cs {
		out.Channels = append(out.Channels, linkv1.Channel{ChatID: c.ChatID, Title: c.Title, Username: c.Username,
			URL: c.URL(), AcceptsRequests: s.accepting(ctx, c.AcceptRequests), OK: c.OK()})
	}
	return out, nil
}
