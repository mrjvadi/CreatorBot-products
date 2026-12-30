package bot

// What the owner's arrangement and own buttons change in the bot.

import (
	"context"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/guardian/internal/botcopy"
	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/kit/features"
)

// screenCommand is the command that opens a screen an own button may lead to
// (those botcopy declares with a Target).
func screenCommand(screen string) string {
	switch screen {
	case botcopy.ScreenWelcome:
		return "start"
	case "help":
		return "help"
	case "language":
		return "lang"
	}
	return ""
}

// ownPress answers an owner's button. A screen is opened by its command, so
// the switches and the language choice apply as ever.
func (b *Bot) ownPress(ctx context.Context, on features.Set, u store.User, q *tg.CallbackQuery) {
	chat, user := q.Message.Chat.ID, q.From.ID
	done, err := b.cfg.Words.Pressed(ctx, chat, q.Data, func(screen string) {
		b.command(ctx, on, u, chat, user, screenCommand(screen), "")
	}, func(html string) error {
		_, err := b.tg.SendMessage(ctx, chat, html, nil)
		return err
	})
	if err != nil {
		b.log.Info("own message not sent", "user", user, "err", err)
	}
	if !done {
		b.toast(ctx, chat, q.ID, texts.KeyFeatureOff)
		return
	}
	_ = b.tg.AnswerCallbackQuery(ctx, q.ID, "", false)
}

// wallKeyboard is the join wall as the owner arranged it: the channels move
// together, as the row of btn.join_default.
func (b *Bot) wallKeyboard(ctx context.Context, screen, again string, wall *tg.InlineKeyboardMarkup) *tg.InlineKeyboardMarkup {
	out := bottext.NewKeyboard(screen)
	for _, line := range wall.InlineKeyboard {
		slots := make([]bottext.Slot, len(line))
		for i, button := range line {
			slots[i] = bottext.Slot{Key: texts.KeyBtnJoinDef, Button: button}
			if button.CallbackData == again {
				slots[i].Key = texts.KeyBtnJoined
			}
		}
		out.Row(slots...)
	}
	return b.cfg.Words.Markup(ctx, out)
}
