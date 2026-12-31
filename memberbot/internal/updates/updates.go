// Package updates is the long-poll loop that tells the checker where the bot
// is an admin and who just joined or left (DESIGN §۴).
//
// Exactly one replica may run it: Telegram serves a token to one poller and
// answers the rest with 409. That is why POLL_UPDATES exists.
package updates

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

// Allowed are the update kinds asked for. chat_member is never sent unless it
// is named here.
var Allowed = []string{"my_chat_member", "chat_member", "message", "callback_query", "chat_join_request"}

// Source is getUpdates; *tg.Client satisfies it.
type Source interface {
	GetUpdatesFor(ctx context.Context, offset int64, timeout time.Duration, allowed []string) ([]tg.Update, error)
}

// Sink receives what the updates say; *checker.Checker satisfies it.
type Sink interface {
	OnMyChatMember(tg.ChatMemberUpdated)
	OnChatMember(tg.ChatMemberUpdated)
}

// Extras is what a sink may also take: private messages (/start) and button
// presses. A sink without them simply never sees those updates.
type Extras interface {
	OnMessage(tg.Message)
	OnCallback(tg.CallbackQuery)
}

// JoinRequests is what a sink may also take: chat_join_request updates
// through a shared campaign link (LAW-ADS-LINK-01). Telegram never sends
// them unless named in Allowed.
type JoinRequests interface {
	OnChatJoinRequest(tg.ChatJoinRequest)
}

// Poller runs the loop.
type Poller struct {
	Source Source
	Sink   Sink
	Log    *slog.Logger

	// PollTimeout is the long-poll length Telegram holds a request for.
	PollTimeout time.Duration // default 30s
	// MinBackoff and MaxBackoff bound the wait after an error.
	MinBackoff time.Duration // default 1s
	MaxBackoff time.Duration // default 30s

	// Wait sleeps for d or until ctx ends, reporting whether it slept the whole
	// time. Replaceable so tests need no real clock.
	Wait func(ctx context.Context, d time.Duration) bool
}

func (p *Poller) defaults() {
	if p.PollTimeout <= 0 {
		p.PollTimeout = 30 * time.Second
	}
	if p.MinBackoff <= 0 {
		p.MinBackoff = time.Second
	}
	if p.MaxBackoff <= 0 {
		p.MaxBackoff = 30 * time.Second
	}
	if p.Wait == nil {
		p.Wait = realWait
	}
}

func realWait(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// Run polls until ctx ends.
func (p *Poller) Run(ctx context.Context) {
	p.defaults()
	var (
		offset  int64
		backoff = p.MinBackoff
	)
	for ctx.Err() == nil {
		ups, err := p.Source.GetUpdatesFor(ctx, offset, p.PollTimeout, Allowed)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			wait := p.failure(err, backoff)
			backoff = min(backoff*2, p.MaxBackoff)
			if !p.Wait(ctx, wait) {
				return
			}
			continue
		}
		backoff = p.MinBackoff
		for _, u := range ups {
			p.apply(u)
			// The offset is what acknowledges an update: it moves past every
			// update handled, so a batch is never replayed.
			if u.UpdateID >= offset {
				offset = u.UpdateID + 1
			}
		}
	}
}

// failure logs the error and says how long to wait. A 429 is waited out as
// Telegram asked; a 409 means another poller holds the token. The error text
// never carries the token (tg guarantees it), and nothing else is logged.
func (p *Poller) failure(err error, backoff time.Duration) time.Duration {
	var api *tg.APIError
	if errors.As(err, &api) {
		switch {
		case api.Code == 429:
			p.Log.Warn("getUpdates rate limited", "retry_after", api.RetryAfter.String())
			return max(api.RetryAfter, p.MinBackoff)
		case api.Code == 409:
			p.Log.Warn("another process is polling this bot token; set POLL_UPDATES=false on all but one replica")
			return backoff
		case api.Code == 401:
			p.Log.Error("getUpdates: the token was rejected", "code", api.Code)
			return backoff
		}
	}
	p.Log.Warn("getUpdates failed", "err", err, "retry_in", backoff.String())
	return backoff
}

func (p *Poller) apply(u tg.Update) {
	if u.MyChatMember != nil {
		p.Sink.OnMyChatMember(*u.MyChatMember)
	}
	if u.ChatMember != nil {
		p.Sink.OnChatMember(*u.ChatMember)
	}
	if x, ok := p.Sink.(JoinRequests); ok && u.ChatJoinRequest != nil {
		x.OnChatJoinRequest(*u.ChatJoinRequest)
	}
	if x, ok := p.Sink.(Extras); ok {
		if u.Message != nil {
			x.OnMessage(*u.Message)
		}
		if u.CallbackQuery != nil {
			x.OnCallback(*u.CallbackQuery)
		}
	}
}
