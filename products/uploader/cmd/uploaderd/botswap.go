package main

import (
	"context"

	"github.com/mrjvadi/products/uploader/internal/tgfiles"
)

// candidateBot looks at a bot this process does not run, with the same Bot API
// base as the one it does. The candidate token lives only for the call.
type candidateBot struct{ base string }

func (c candidateBot) Me(ctx context.Context, token string) (tgfiles.Me, error) {
	return tgfiles.New(token, c.base, nil).GetMe(ctx)
}

func (c candidateBot) Rights(ctx context.Context, token string, chat int64) (tgfiles.Rights, error) {
	return tgfiles.New(token, c.base, nil).BotRights(ctx, chat)
}
