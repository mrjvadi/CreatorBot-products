package helper

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/promo/internal/banner"
)

// Files gives the bytes of a file of this bot; *tg.Client implements it.
type Files interface {
	DownloadFile(ctx context.Context, fileID string, max int64) ([]byte, error)
}

// Engine lets the banner engine send one of its posts through a helper.
type Engine struct {
	client *Client
	files  Files
	on     func(context.Context) bool
	log    *slog.Logger

	mu    sync.Mutex
	chats map[int64]*sync.Mutex // held while a helper is posting there
	made  map[made]bool
}

type made struct{ chat, message int64 }

// maxMade bounds the memory of what helpers posted.
const maxMade = 5000

// NewEngine is nil without a client. on is the owner's switch.
func NewEngine(c *Client, files Files, on func(context.Context) bool, log *slog.Logger) *Engine {
	if c == nil {
		return nil
	}
	return &Engine{client: c, files: files, on: on, log: log, chats: map[int64]*sync.Mutex{}, made: map[made]bool{}}
}

func (e *Engine) chatLock(chat int64) *sync.Mutex {
	e.mu.Lock()
	defer e.mu.Unlock()
	l := e.chats[chat]
	if l == nil {
		l = &sync.Mutex{}
		e.chats[chat] = l
	}
	return l
}

// Made reports whether a helper made this message for us. It waits for a post
// in flight in that chat, because Telegram shows the message to the bot before
// the helper service has answered; without this a banner would take its own
// post for somebody else's.
func (e *Engine) Made(chat, message int64) bool {
	l := e.chatLock(chat)
	l.Lock()
	defer l.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.made[made{chat, message}]
}

// Content is what the helper is asked to send for a banner's post: the same
// text, formatting and buttons. A file is uploaded first.
func (e *Engine) Content(ctx context.Context, c banner.Content, kb *tg.InlineKeyboardMarkup) (posterv1.Content, error) {
	out := posterv1.Content{Text: c.Text, Buttons: buttons(kb)}
	for _, x := range c.Entities {
		out.Entities = append(out.Entities, posterv1.Entity{Type: x.Type, Offset: x.Offset, Length: x.Length, URL: x.URL,
			Language: x.Language, CustomEmojiID: x.CustomEmojiID})
	}
	if c.Media == nil {
		return out, nil
	}
	data, err := e.files.DownloadFile(ctx, c.Media.FileID, posterv1.MaxMediaSize)
	if err != nil {
		return out, fmt.Errorf("helper: fetch the banner's file: %w", err)
	}
	out.Media, err = e.client.Upload(ctx, c.Media.Kind, data)
	return out, err
}

func buttons(kb *tg.InlineKeyboardMarkup) [][]posterv1.Button {
	if kb == nil {
		return nil
	}
	out := make([][]posterv1.Button, 0, len(kb.InlineKeyboard))
	for _, row := range kb.InlineKeyboard {
		line := make([]posterv1.Button, 0, len(row))
		for _, b := range row {
			line = append(line, posterv1.Button{Text: b.Text, URL: b.URL, Style: b.Style, IconEmojiID: b.IconCustomEmojiID})
		}
		out = append(out, line)
	}
	return out
}

// Request is one post of the engine.
type Request struct {
	ID      string // repeats of the same id post once
	Chat    int64
	Content banner.Content
	Buttons *tg.InlineKeyboardMarkup
	ReplyTo int64
}

// Post sends through a helper. handled false means no helper can do it, and
// the caller sends with its own bot (normal emoji). A handled error is what
// Telegram's would be: the queue retries, waits or gives up by it.
func (e *Engine) Post(ctx context.Context, r Request) (id int64, handled bool, err error) {
	if !e.on(ctx) {
		return 0, false, nil
	}
	content, err := e.Content(ctx, r.Content, r.Buttons)
	if err != nil {
		handled, err = e.outcome(err)
		return 0, handled, err
	}
	l := e.chatLock(r.Chat)
	l.Lock()
	defer l.Unlock()
	reply, err := e.client.Post(ctx, posterv1.PostRequest{RequestID: r.ID, ChatID: r.Chat, Content: content, ReplyTo: r.ReplyTo})
	if err != nil {
		handled, err = e.outcome(err)
		return 0, handled, err
	}
	e.remember(r.Chat, reply.MessageID)
	return reply.MessageID, true, nil
}

func (e *Engine) remember(chat, message int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.made) >= maxMade {
		e.made = map[made]bool{}
	}
	e.made[made{chat, message}] = true
}

// outcome sorts a failure: wait, retry, give up, or send with our own bot.
func (e *Engine) outcome(err error) (handled bool, _ error) {
	var we *errorsv1.Error
	if !errors.As(err, &we) {
		e.log.Warn("a helper could not be used", "err", err)
		return false, nil
	}
	switch reason := errorsv1.Reason(err); {
	case reason == posterv1.ReasonRateLimited:
		seconds, _ := strconv.Atoi(we.Details[posterv1.DetailRetryAfter])
		return true, &tg.APIError{Code: 429, Description: "Too Many Requests: helper", RetryAfter: time.Duration(max(seconds, 1)) * time.Second}
	case reason == posterv1.ReasonUncertain:
		// Posting again, with any bot, could show the banner twice.
		return true, &tg.APIError{Code: 400, Description: "Bad Request: the helper's post is unconfirmed and is not repeated"}
	case reason == posterv1.ReasonBusy, errorsv1.CodeOf(err) == errorsv1.CodeDeadlineExceeded:
		return true, err // the same request id answers the first post
	}
	e.log.Info("a helper did not post; our own bot does", "err", err)
	return false, nil
}

// Publish posts into a chat at once, with a helper and only a helper. Its
// errors are the service's own, for the person who asked.
func (e *Engine) Publish(ctx context.Context, r Request) (posterv1.PostReply, error) {
	var none posterv1.PostReply
	content, err := e.Content(ctx, r.Content, r.Buttons)
	if err != nil {
		return none, err
	}
	l := e.chatLock(r.Chat)
	l.Lock()
	defer l.Unlock()
	reply, err := e.client.Post(ctx, posterv1.PostRequest{RequestID: r.ID, ChatID: r.Chat, Content: content})
	if err != nil {
		return none, err
	}
	e.remember(r.Chat, reply.MessageID)
	return reply, nil
}

// Client is the helper service behind the engine.
func (e *Engine) Client() *Client { return e.client }
