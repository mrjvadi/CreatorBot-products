package bot

import (
	"context"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
)

// StaleHome builds the admin home (S01) for the stale-button answer. Package A
// registers it with RegisterStaleHome; until then the answer is the toast only.
type StaleHome func(ctx context.Context, b *Bot, a admin.Admin) ui.Screen

var staleHome StaleHome

// RegisterStaleHome sets the home screen sent to an admin who pressed a stale
// button. Init-time, once.
func RegisterStaleHome(h StaleHome) {
	if h == nil || staleHome != nil {
		panic("bot: stale home registered twice or nil")
	}
	staleHome = h
}

// answerStale is the answer to a callback no route claims (spec S03, rules
// section 6): a toast saying the button is old; for an admin also a fresh home
// screen so they are never stuck; for anyone else nothing more. handleCallback's
// default branch should call it (package A wires that; step 0 leaves the
// default silent so nothing changes yet).
func (b *Bot) answerStale(ctx context.Context, q *tg.CallbackQuery) {
	a, err := b.store.Admin(ctx, q.From.ID)
	if err != nil {
		_ = b.tg.AnswerCallbackQuery(ctx, q.ID, "", false) // a user: silent, no message
		return
	}
	_ = b.tg.AnswerCallbackQuery(ctx, q.ID, ui.StaleToast, true)
	if staleHome != nil && q.Message != nil {
		b.Render(ctx, q.Message.Chat.ID, 0, staleHome(ctx, b, a))
	}
}
