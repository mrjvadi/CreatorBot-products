package tokens

import (
	"context"
	"time"

	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/bottoken"
)

// Who is what Telegram says a token is.
type Who struct {
	ID       int64
	Username string
}

// Telegram checks a token; its errors are Refusals and never hold the token.
type Telegram interface {
	Check(ctx context.Context, token string) (Who, error)
}

const telegramBudget = 8 * time.Second

// API asks the Bot API. Base replaces api.telegram.org.
type API struct{ Base string }

// Check asks who the token is and that nothing else receives its updates.
func (a API) Check(ctx context.Context, token string) (Who, error) {
	var opts []tg.Option
	if a.Base != "" {
		opts = append(opts, tg.WithBase(a.Base))
	}
	client, err := tg.New(token, opts...)
	if err != nil {
		return Who{}, ErrBadToken
	}
	ctx, cancel := context.WithTimeout(ctx, telegramBudget)
	defer cancel()
	me, err := client.GetMe(ctx)
	if err != nil {
		return Who{}, refusal(err)
	}
	hook, err := client.GetWebhookInfo(ctx)
	if err != nil {
		return Who{}, refusal(err)
	}
	if hook.URL != "" {
		return Who{}, ErrWebhook
	}
	return Who{me.ID, me.Username}, nil
}

func refusal(err error) error {
	if bottoken.Rejected(err) {
		return ErrRejected
	}
	return ErrTelegram
}

// check is format first, then Telegram.
func (s *Service) check(ctx context.Context, token string) (Who, error) {
	if !pbotv1.ValidToken(token) {
		return Who{}, ErrBadToken
	}
	return s.c.Telegram.Check(ctx, token)
}
