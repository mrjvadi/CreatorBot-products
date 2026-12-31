// Package telegram is the Bot API boundary. The service depends only on
// the Client interface; tests use Fake, production uses HTTPClient against
// the platform's Local Bot API (address from config, never hard-coded).
package telegram

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/domain"
)

// Outgoing is one message to send/edit.
type Outgoing struct {
	ChatID         int64
	Text           string
	Media          []domain.MediaItem
	Buttons        [][]domain.Button
	Silent         bool
	ProtectContent bool
	// PremiumEmoji: include custom-emoji fields. Only set when capability
	// was detected; on API rejection the client retries without them.
	PremiumEmoji bool
}

// Error kinds the deliverer classifies on (design §11.4).
var (
	ErrNotAdmin    = errors.New("telegram: not admin / no post right")
	ErrPermanent   = errors.New("telegram: permanent failure")
	ErrUnknown     = errors.New("telegram: outcome unknown")
	ErrNotModified = errors.New("telegram: message is not modified")
)

// RateLimitError carries Telegram's retry_after.
type RateLimitError struct{ RetryAfter time.Duration }

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("telegram: rate limited, retry after %s", e.RetryAfter)
}

// Client is everything the product needs from Telegram.
type Client interface {
	Send(ctx context.Context, msg Outgoing) (messageIDs []int64, err error)
	Edit(ctx context.Context, chatID, messageID int64, msg Outgoing) error
	Delete(ctx context.Context, chatID, messageID int64) error
	AnswerCallback(ctx context.Context, callbackID, text string) error
	// ChatMemberCount is best-effort stats; error means "unknown", never 0-as-fact.
	ChatMemberCount(ctx context.Context, chatID int64) (int, error)
}
