package bot

import (
	"context"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

// Telegram is what the bot needs from the Bot API. Declared here, by the
// consumer, so the bot can be driven by a fake in tests.
//
// This is the CORE interface and it does not grow. A lane that needs another
// Bot API method declares a small extension interface below (or in its own
// file), and the bot asserts it where it is used: a fake implements only what
// its test exercises, and *tg.Client implements them all.
type Telegram interface {
	GetUpdates(ctx context.Context, offset int64, timeout time.Duration) ([]tg.Update, error)
	SendMessage(ctx context.Context, chatID int64, text string, kb *tg.InlineKeyboardMarkup) (tg.Message, error)
	EditMessageText(ctx context.Context, chatID, messageID int64, text string, kb *tg.InlineKeyboardMarkup) error
	DeleteMessage(ctx context.Context, chatID, messageID int64) error
	SendFile(ctx context.Context, chatID int64, kind, fileID, caption string) (tg.Message, error)
	GetChatMember(ctx context.Context, chatID, userID int64) (tg.ChatMember, error)
	AnswerCallbackQuery(ctx context.Context, id, text string, alert bool) error
	AnswerInlineQuery(ctx context.Context, id string, results []tg.InlineResult) error
}

// Extension interfaces. Each is optional; use the accessor (b.copier() ...)
// which reports whether the wired Telegram has it.

// Copier copies and forwards messages (Lanes E and G).
type Copier interface {
	CopyMessage(ctx context.Context, chatID, fromChatID, messageID int64, o tg.CopyOpts) (tg.MessageID, error)
	CopyMessages(ctx context.Context, chatID, fromChatID int64, ids []int64, protect bool) ([]tg.MessageID, error)
	ForwardMessage(ctx context.Context, chatID, fromChatID, messageID int64, protect bool) (tg.Message, error)
	ForwardMessages(ctx context.Context, chatID, fromChatID int64, ids []int64, protect bool) ([]tg.MessageID, error)
}

// Pinner pins broadcast messages (Lane E).
type Pinner interface {
	PinChatMessage(ctx context.Context, chatID, messageID int64, silent bool) error
}

// LinkMaker creates invite links (Lane C).
type LinkMaker interface {
	CreateChatInviteLink(ctx context.Context, chatID int64, o tg.InviteLinkOpts) (tg.ChatInviteLink, error)
}

// ChatLooker resolves a chat by id or @username (Lane C).
type ChatLooker interface {
	GetChat(ctx context.Context, ref string) (tg.Chat, error)
}

// OptSender sends with options: formatting, protect_content, buttons, covers,
// albums (Lane B and D).
type OptSender interface {
	SendFileOpts(ctx context.Context, chatID int64, kind, fileID, caption string, o tg.SendOpts) (tg.Message, error)
	SendMessageOpts(ctx context.Context, chatID int64, text string, o tg.SendOpts) (tg.Message, error)
	SendMediaGroupExt(ctx context.Context, chatID int64, media []tg.InputMediaExt, protect bool) ([]tg.Message, error)
}

// UpdatesFor is a Telegram that can long-poll for chosen update kinds.
type UpdatesFor interface {
	GetUpdatesFor(ctx context.Context, offset int64, timeout time.Duration, allowed []string) ([]tg.Update, error)
}

func (b *Bot) copier() (Copier, bool)         { c, ok := b.tg.(Copier); return c, ok }
func (b *Bot) pinner() (Pinner, bool)         { c, ok := b.tg.(Pinner); return c, ok }
func (b *Bot) linkMaker() (LinkMaker, bool)   { c, ok := b.tg.(LinkMaker); return c, ok }
func (b *Bot) chatLooker() (ChatLooker, bool) { c, ok := b.tg.(ChatLooker); return c, ok }
func (b *Bot) optSender() (OptSender, bool)   { c, ok := b.tg.(OptSender); return c, ok }
