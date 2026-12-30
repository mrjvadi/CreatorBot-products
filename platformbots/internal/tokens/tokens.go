// Package tokens is what the operator does with the tokens of the platform's
// own bots, and what the services are told about them. A token enters through
// the page, is checked with Telegram, sealed, and leaves only sealed
// (platform-contracts pbot/v1) or toward Telegram.
package tokens

import (
	"context"
	"log/slog"
	"strings"
	"time"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"

	"github.com/mrjvadi/products/kit/secretbox"

	"github.com/mrjvadi/platformbots/internal/store"
)

// Store is the token tables; store.Tokens is one.
type Store interface {
	Token(ctx context.Context, bot string) (store.Token, error)
	All(ctx context.Context) ([]store.Token, error)
	Change(ctx context.Context, bot string, actor int64, action string, decide func(store.Token, []store.Token) (store.Token, error)) error
	Report(ctx context.Context, r store.Running) error
	Running(ctx context.Context) ([]store.Running, error)
}

// Config builds a Service.
type Config struct {
	Store    Store
	Box      *secretbox.Box
	Telegram Telegram
	// Pool lists the member-bot pool, whose bots cannot be platform bots.
	Pool func(context.Context) ([]memberv1.PoolBot, error)
	Log  *slog.Logger
	Now  func() time.Time
}

// Service serves the page and the services.
type Service struct{ c Config }

// New builds a service.
func New(c Config) *Service {
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Log == nil {
		c.Log = slog.Default()
	}
	if c.Box == nil {
		c.Box = &secretbox.Box{}
	}
	return &Service{c}
}

// Refusal is why a change was not made, in a form the page turns into words.
type Refusal struct {
	Status int
	Reason string
}

func (r *Refusal) Error() string { return "tokens: " + r.Reason }

// The reasons.
var (
	ErrNoKey       = &Refusal{503, "no_key"}
	ErrBadToken    = &Refusal{400, "bad_token"}
	ErrRejected    = &Refusal{400, "rejected"}
	ErrTelegram    = &Refusal{503, "telegram_unavailable"}
	ErrWebhook     = &Refusal{409, "webhook_set"}
	ErrPlatformBot = &Refusal{409, "used_by_platform_bot"}
	ErrInPool      = &Refusal{409, "used_by_pool"}
	ErrPoolDown    = &Refusal{503, "pool_unavailable"}
	ErrCurrent     = &Refusal{409, "already_current"}
	ErrConfirm     = &Refusal{409, "confirm_needed"}
	ErrChanged     = &Refusal{409, "changed"}
	ErrNoPrevious  = &Refusal{409, "no_previous"}
	ErrNoEnv       = &Refusal{409, "no_env_token"}
)

// confirmed reports that the operator agreed to move to another bot: its
// @username typed back, or "ok" when nothing knows the username.
func confirmed(typed, username string) bool {
	typed = strings.TrimPrefix(strings.TrimSpace(typed), "@")
	if username == "" {
		return typed == "ok"
	}
	return strings.EqualFold(typed, username)
}
