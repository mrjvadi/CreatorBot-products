// Package checker answers svc.v1.member.check (DESIGN §۲–§۵).
//
// The membership logic (Telegram mapping, cache, single flight, rate limits)
// lives in platform-sdk-go/membercheck; this package is the contract mapping on
// top of it. The one rule that shapes both: Unverifiable is a real "I could not
// ask", never a guess. ads reads unverifiable as "still inside" and keeps
// paying; uploader shows "try again". So member=false without Unverifiable is
// said only when Telegram itself said the user is not in the chat.
package checker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	"github.com/mrjvadi/platform-sdk-go/membercheck"
)

// Telegram is the one Bot API call the checker makes; *tg.Client satisfies it.
type Telegram = membercheck.Telegram

// Config is the tuning (DESIGN §۳, §۵). Zero values take the defaults.
// Per-caller limits default to 5 checks/s with a burst of 20.
type Config membercheck.Config

// Checker answers membership questions. Safe for concurrent use. The embedded
// core also provides OnMyChatMember, OnChatMember and CacheLen.
type Checker struct {
	*membercheck.Checker
}

// New builds a checker. tg may be nil (no token configured); now may be nil
// (real time) — the tests inject one.
func New(tg Telegram, cfg Config, now func() time.Time, log *slog.Logger) *Checker {
	if cfg.CallerRate <= 0 {
		cfg.CallerRate = 5
	}
	if cfg.CallerBurst <= 0 {
		cfg.CallerBurst = 20
	}
	return &Checker{membercheck.New(tg, membercheck.Config(cfg), now, log)}
}

// Result is a reply plus what the log wants to know about how it was made.
type Result struct {
	Reply  memberv1.CheckReply
	Cached bool
}

// Check follows DESIGN §۲ in order. The error, when there is one, is an
// *errorsv1.Error the transport sends as it is: invalid_argument or
// resource_exhausted. Everything else is a reply.
func (c *Checker) Check(ctx context.Context, req memberv1.CheckRequest) (Result, error) {
	if err := req.Validate(); err != nil {
		return Result{}, errorsv1.New(errorsv1.CodeInvalidArgument, err.Error())
	}
	var since time.Time
	if req.NotBefore != nil {
		since = *req.NotBefore
	}
	res, err := c.CheckSince(ctx, req.Caller, req.ChatID, req.TelegramID, since)
	if errors.Is(err, membercheck.ErrCallerLimited) {
		return Result{}, errorsv1.New(errorsv1.CodeResourceExhausted, "too many membership checks from this caller").
			WithRetryable(true)
	}
	if err != nil {
		return Result{}, err
	}
	return Result{Reply: replyOf(res.Answer), Cached: res.Cached}, nil
}

// replyOf is the contract mapping: the contract's status words are Telegram's.
func replyOf(a membercheck.Answer) memberv1.CheckReply {
	return memberv1.CheckReply{
		Member:       a.Verdict == membercheck.In,
		Status:       memberv1.Status(a.Status),
		CheckedAt:    a.CheckedAt,
		Unverifiable: a.Verdict == membercheck.Unknown,
	}
}
