// Package helper is the product's side of posting through the platform's
// helper bots (platform-contracts/poster/v1), for a banner the customer's own
// bot cannot send as it was made.
//
// The member service alone decides who may post where; this side only proves
// which instance it is, with a key it was given against the panel's signature.
// When that service is not there the whole feature is simply not available.
package helper

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sync"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/products/kit/secretbox"
)

// askTime covers the member service asking Telegram and uploading a file.
const askTime = 30 * time.Second

// Store keeps the sealed key; *store.Store implements it.
type Store interface {
	HelperKey(ctx context.Context) ([]byte, error)
	SaveHelperKey(ctx context.Context, sealed []byte) error
}

// Client talks to the helper service.
type Client struct {
	conn     *natsx.Conn
	instance string
	st       Store
	box      *secretbox.Box
	log      *slog.Logger

	mu  sync.Mutex
	key string
}

// NewClient is nil without a bus or a key to seal with: the feature then does
// not exist.
func NewClient(conn *natsx.Conn, instance string, st Store, box *secretbox.Box, log *slog.Logger) *Client {
	if conn == nil || !box.Available() {
		return nil
	}
	return &Client{conn: conn, instance: instance, st: st, box: box, log: log}
}

func (c *Client) aad() string { return "promo:helper:" + c.instance }

func (c *Client) auth(ctx context.Context) (posterv1.Auth, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.key == "" {
		sealed, err := c.st.HelperKey(ctx)
		if err != nil {
			return posterv1.Auth{}, err
		}
		if sealed == nil {
			return posterv1.Auth{}, errorsv1.New(errorsv1.CodeFailedPrecondition, "not enrolled").WithReason(posterv1.ReasonBadKey)
		}
		if c.key, err = c.box.Open(sealed, c.aad()); err != nil {
			return posterv1.Auth{}, fmt.Errorf("helper: open the key: %w", err)
		}
	}
	return posterv1.Auth{Instance: c.instance, Key: c.key}, nil
}

func (c *Client) enroll(ctx context.Context, identity string) error {
	reply, err := ask[posterv1.EnrollRequest, posterv1.EnrollReply](ctx, c, posterv1.SubjEnroll,
		posterv1.EnrollRequest{Instance: c.instance, Identity: identity})
	if err != nil {
		return err
	}
	sealed, err := c.box.Seal(reply.Key, c.aad())
	if err != nil {
		return fmt.Errorf("helper: seal the key: %w", err)
	}
	if err := c.st.SaveHelperKey(ctx, sealed); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.key = reply.Key
	return nil
}

// Ensure says whether helpers can be used, enrolling with identity (the panel's
// signed token of the request) when this instance has no working key.
func (c *Client) Ensure(ctx context.Context, identity string) bool {
	on, err := c.status(ctx)
	if errorsv1.Reason(err) == posterv1.ReasonBadKey && identity != "" {
		if err = c.enroll(ctx, identity); err == nil {
			on, err = c.status(ctx)
		}
	}
	if err != nil && errorsv1.CodeOf(err) != errorsv1.CodeUnavailable {
		c.log.Info("helpers are not available", "err", err)
	}
	return err == nil && on
}

func (c *Client) status(ctx context.Context) (bool, error) {
	a, err := c.auth(ctx)
	if err != nil {
		return false, err
	}
	r, err := ask[posterv1.StatusRequest, posterv1.StatusReply](ctx, c, posterv1.SubjStatus, posterv1.StatusRequest{Auth: a})
	return r.Available, err
}

func ask[Req, Res any](ctx context.Context, c *Client, subject string, req Req) (Res, error) {
	ctx, cancel := context.WithTimeout(ctx, askTime)
	defer cancel()
	return natsx.Request[Req, Res](ctx, c.conn, subject, req)
}

// Suggest lists helpers to add for a target.
func (c *Client) Suggest(ctx context.Context, t posterv1.Target, emoji bool) (posterv1.SuggestReply, error) {
	a, err := c.auth(ctx)
	if err != nil {
		return posterv1.SuggestReply{}, err
	}
	return ask[posterv1.SuggestRequest, posterv1.SuggestReply](ctx, c, posterv1.SubjSuggest,
		posterv1.SuggestRequest{Auth: a, Target: t, CustomEmoji: emoji})
}

// Chats are the chats the owner added a helper to.
func (c *Client) Chats(ctx context.Context) (posterv1.ChatsReply, error) {
	a, err := c.auth(ctx)
	if err != nil {
		return posterv1.ChatsReply{}, err
	}
	return ask[posterv1.ChatsRequest, posterv1.ChatsReply](ctx, c, posterv1.SubjChats, posterv1.ChatsRequest{Auth: a})
}

// Standing is which helpers are in one chat.
func (c *Client) Standing(ctx context.Context, chat int64) (posterv1.StandingReply, error) {
	a, err := c.auth(ctx)
	if err != nil {
		return posterv1.StandingReply{}, err
	}
	return ask[posterv1.StandingRequest, posterv1.StandingReply](ctx, c, posterv1.SubjStanding,
		posterv1.StandingRequest{Auth: a, ChatID: chat})
}

// Upload hands a file to the helper service in chunks.
func (c *Client) Upload(ctx context.Context, kind string, data []byte) (*posterv1.Media, error) {
	a, err := c.auth(ctx)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	media := posterv1.Media{ID: hex.EncodeToString(sum[:]), Kind: kind}
	for seq := 0; seq*posterv1.ChunkSize < len(data); seq++ {
		part := data[seq*posterv1.ChunkSize : min(len(data), (seq+1)*posterv1.ChunkSize)]
		r, err := ask[posterv1.MediaRequest, posterv1.MediaReply](ctx, c, posterv1.SubjMedia,
			posterv1.MediaRequest{Auth: a, Media: media, Size: len(data), Seq: seq, Data: part})
		if err != nil {
			return nil, err
		}
		if r.Complete {
			break
		}
	}
	return &media, nil
}

// Post posts in a chat.
func (c *Client) Post(ctx context.Context, r posterv1.PostRequest) (posterv1.PostReply, error) {
	a, err := c.auth(ctx)
	if err != nil {
		return posterv1.PostReply{}, err
	}
	r.Auth = a
	return ask[posterv1.PostRequest, posterv1.PostReply](ctx, c, posterv1.SubjPost, r)
}

// Delete removes one of this instance's helper posts.
func (c *Client) Delete(ctx context.Context, chat, message int64) error {
	a, err := c.auth(ctx)
	if err != nil {
		return err
	}
	_, err = ask[posterv1.MessageRequest, posterv1.Done](ctx, c, posterv1.SubjDelete,
		posterv1.MessageRequest{Auth: a, ChatID: chat, MessageID: message})
	return err
}

// Send sends content privately to the person of identity, or answers the link
// that makes it possible.
func (c *Client) Send(ctx context.Context, r posterv1.SendRequest) (posterv1.SendReply, error) {
	a, err := c.auth(ctx)
	if err != nil {
		return posterv1.SendReply{}, err
	}
	r.Auth = a
	return ask[posterv1.SendRequest, posterv1.SendReply](ctx, c, posterv1.SubjSend, r)
}
