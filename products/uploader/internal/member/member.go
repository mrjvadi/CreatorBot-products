// Package member asks the platform's member-bot whether a user is in a chat
// this bot cannot see into.
//
// The renter's own channels the bot can check itself, with getChatMember,
// because the renter made it an admin there. The platform's sponsored channels
// it cannot and must not: those belong to the platform's customers. For those,
// this package asks the member-bot, which is admitted there, and gets an
// answer — never a token (memberv1).
package member

import (
	"context"
	"fmt"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
)

// Checker answers "is this user in this chat". The bot declares it here so it
// can be tested with a fake; the NATS one is what runs in production.
type Checker interface {
	IsMember(ctx context.Context, chatID, telegramID int64) (bool, error)
}

// Client asks over the bus.
type Client struct {
	conn   *natsx.Conn
	caller string
}

// New builds a client. The caller is this instance's id, for the member-bot's
// logs and rate limits.
func New(conn *natsx.Conn, caller string) (*Client, error) {
	if conn == nil || caller == "" {
		return nil, fmt.Errorf("member: a connection and a caller id are required")
	}
	return &Client{conn: conn, caller: caller}, nil
}

// IsMember asks.
//
// An answer the member-bot marks unverifiable is false with an error, not a
// bare false: the gate would read a bare false as "not joined" and tell the
// user to join a chat they may already be in. The bot decides what to say
// instead — usually "try again in a moment".
func (c *Client) IsMember(ctx context.Context, chatID, telegramID int64) (bool, error) {
	req := memberv1.CheckRequest{Caller: c.caller, ChatID: chatID, TelegramID: telegramID}
	if err := req.Validate(); err != nil {
		return false, err
	}
	reply, err := natsx.Request[memberv1.CheckRequest, memberv1.CheckReply](ctx, c.conn, memberv1.SubjCheck, req)
	if err != nil {
		return false, fmt.Errorf("member: check: %w", err)
	}
	if reply.Unverifiable {
		return false, fmt.Errorf("member: chat %d could not be checked right now", chatID)
	}
	return reply.Member, nil
}

// Compile-time proof.
var _ Checker = (*Client)(nil)
