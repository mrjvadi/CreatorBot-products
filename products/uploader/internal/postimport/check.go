package postimport

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

// Chats is what checking a source needs of Telegram.
type Chats interface {
	GetChat(ctx context.Context, ref string) (tg.Chat, error)
	GetChatMember(ctx context.Context, chatID, userID int64) (tg.ChatMember, error)
}

// Check decides whether user may have this bot read the channel ref. It fails
// closed: a non-empty Reason refuses, and so does an error, which means it
// could not be decided and may be tried again. Holding a permission in this
// bot is not permission to pull another person's channel, so the person must
// be an administrator of it as well as the bot.
func Check(ctx context.Context, chats Chats, botID, user int64, ref string) (tg.Chat, Reason, error) {
	chat, err := chats.GetChat(ctx, ref)
	if err != nil {
		if refused(err) {
			return tg.Chat{}, ReasonBotNotAdmin, nil
		}
		return tg.Chat{}, ReasonNone, fmt.Errorf("look up the channel: %w", err)
	}
	if chat.Type != "channel" {
		return chat, ReasonNotAChannel, nil
	}
	// The bot first: getChatMember about another person is only guaranteed to
	// work for an administrator.
	if reason, err := isAdmin(ctx, chats, chat.ID, botID, ReasonBotNotAdmin); reason != ReasonNone || err != nil {
		return chat, reason, err
	}
	if reason, err := isAdmin(ctx, chats, chat.ID, user, ReasonUserNotAdmin); reason != ReasonNone || err != nil {
		return chat, reason, err
	}
	if chat.HasProtectedContent {
		return chat, ReasonProtected, nil
	}
	return chat, ReasonNone, nil
}

func isAdmin(ctx context.Context, chats Chats, chat, user int64, otherwise Reason) (Reason, error) {
	if user == 0 {
		return otherwise, nil
	}
	m, err := chats.GetChatMember(ctx, chat, user)
	switch {
	case err != nil && refused(err):
		return otherwise, nil
	case err != nil:
		return ReasonNone, fmt.Errorf("read an administrator: %w", err)
	case m.Status != "administrator" && m.Status != "creator":
		return otherwise, nil
	}
	return ReasonNone, nil
}

// refused reports an answer that will not change by asking again.
func refused(err error) bool {
	var ae *tg.APIError
	return errors.As(err, &ae) && ae.Code >= 400 && ae.Code < 500 && !ae.IsTooManyRequests()
}

func describes(err error, parts ...string) bool {
	var ae *tg.APIError
	if !errors.As(err, &ae) {
		return false
	}
	d := strings.ToLower(ae.Description)
	for _, p := range parts {
		if strings.Contains(d, p) {
			return true
		}
	}
	return false
}
