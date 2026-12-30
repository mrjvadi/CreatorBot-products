// Package premium finds out whether the bot can post custom (premium) emoji in
// channels. Telegram only allows it for a bot that has an extra Fragment
// username, and says nothing when it does not: the emoji is simply sent as a
// normal one. So the only way to know is to try: post a short message with one
// custom emoji into a channel the bot administers, read back whether the
// entity survived, and delete the message.
package premium

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/promo/internal/banner"
)

// TestEmojiID is a custom emoji every account may see (the example of the Bot
// API's own formatting documentation); its character is the fallback.
const (
	TestEmojiID = "5368324170671202286"
	testEmoji   = "👍"
)

// ErrChannel says the chosen channel is not one the bot can post in and delete
// from, so a test there would prove nothing.
var ErrChannel = errors.New("premium: the bot cannot post and delete in this channel")

// Telegram is the part of the Bot API a check uses; *tg.Client implements it.
type Telegram interface {
	SendMessageOpts(ctx context.Context, chatID int64, text string, o tg.SendOpts) (tg.Message, error)
	DeleteMessage(ctx context.Context, chatID, messageID int64) error
}

// Store is where the verdict is kept and where channels are judged.
type Store interface {
	CanServe(ctx context.Context, chat int64) (bool, error)
	SavePremium(ctx context.Context, capable bool, chat int64, at time.Time) error
}

// Result is what a check found.
type Result struct {
	Capable   bool
	Chat      int64
	CheckedAt time.Time
	// Left says the test message could not be deleted and may still be in the
	// channel.
	Left bool
}

// Checker runs the test.
type Checker struct {
	tg  Telegram
	st  Store
	now func() time.Time
	log *slog.Logger
}

// New builds a checker; now and log may be nil.
func New(t Telegram, s Store, now func() time.Time, log *slog.Logger) *Checker {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	return &Checker{tg: t, st: s, now: now, log: log}
}

// Check posts the test message into chat, reads the verdict, deletes it and
// stores the verdict. A failed post (no right, no channel) is an error and
// stores nothing: it says nothing about premium.
func (c *Checker) Check(ctx context.Context, chat int64) (Result, error) {
	ok, err := c.st.CanServe(ctx, chat)
	if err != nil {
		return Result{}, fmt.Errorf("looking up the channel: %w", err)
	}
	if !ok {
		return Result{}, ErrChannel
	}
	m, err := c.tg.SendMessageOpts(ctx, chat, testEmoji, tg.SendOpts{CaptionEntities: []tg.MessageEntity{
		{Type: banner.CustomEmoji, Offset: 0, Length: 2, CustomEmojiID: TestEmojiID},
	}})
	if err != nil {
		return Result{}, fmt.Errorf("posting the test message: %w", err)
	}
	res := Result{Capable: survived(m.Entities), Chat: chat, CheckedAt: c.now()}
	if err := c.tg.DeleteMessage(ctx, chat, m.MessageID); err != nil {
		res.Left = true
		c.log.Warn("deleting the premium test message", "chat", chat, "err", err)
	}
	if err := c.st.SavePremium(ctx, res.Capable, chat, res.CheckedAt); err != nil {
		return res, fmt.Errorf("saving the result: %w", err)
	}
	return res, nil
}

// survived reports whether the entity Telegram kept includes the custom emoji.
func survived(es []tg.MessageEntity) bool {
	for _, e := range es {
		if e.Type == banner.CustomEmoji && e.CustomEmojiID == TestEmojiID {
			return true
		}
	}
	return false
}
