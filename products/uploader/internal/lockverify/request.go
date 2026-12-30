package lockverify

import (
	"context"
	"errors"
	"fmt"
	"strconv"
)

// Why a chat cannot accept join requests in place of membership.
var (
	// ErrPublicChat: anyone can join a public chat, so Telegram has no request
	// to report.
	ErrPublicChat = errors.New("lockverify: the chat has a public username")
	// ErrNoInviteRight: chat_join_request only reaches an administrator that
	// may invite users.
	ErrNoInviteRight = errors.New("lockverify: the bot may not invite users there")
)

// RequestLink checks that THIS bot (a paired ممبر does not count) will be told
// about join requests of chatID, and makes the link that creates them.
func RequestLink(ctx context.Context, api API, chatID int64) (string, error) {
	if _, ok := api.(LinkMaker); !ok {
		return "", errors.New("lockverify: this bot cannot make invite links")
	}
	chat, err := api.GetChat(ctx, strconv.FormatInt(chatID, 10))
	switch {
	case err != nil && (isChatNotFound(err) || isForbidden(err)):
		return "", ErrBotNotAdmin
	case err != nil:
		return "", fmt.Errorf("lockverify: getChat: %w", err)
	case chat.Type != "group" && chat.Type != "supergroup" && chat.Type != "channel":
		return "", ErrNotAGroupOrChannel
	case chat.Username != "":
		return "", ErrPublicChat
	}
	v, err := verifier(ctx, api)
	if err != nil {
		return "", err
	}
	url, err := v.RequestLinkFor(ctx, chat, "lock-request")
	if err != nil {
		return "", refused(err)
	}
	return url, nil
}
