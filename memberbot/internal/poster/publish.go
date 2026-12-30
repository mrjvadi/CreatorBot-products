package poster

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/memberbot/internal/store"
)

// inFlight is how long an open request may still be running.
const inFlight = 2 * time.Minute

var (
	errBusy      = refuse(errorsv1.CodeUnavailable, posterv1.ReasonBusy, "that request is still running")
	errUncertain = refuse(errorsv1.CodeFailedPrecondition, posterv1.ReasonUncertain,
		"the post may or may not have gone out; it is not repeated")
)

// unsure marks a failure after which the message may exist.
type unsure struct{ err error }

func (u unsure) Error() string { return u.err.Error() }
func (u unsure) Unwrap() error { return u.err }

// once runs fn at most once per instance and request id, and answers a repeat
// with the first reply.
func once[T any](ctx context.Context, s *Service, instance, id string, fn func() (T, error)) (T, error) {
	var none T
	reply, fresh, age, err := s.Store.Begin(ctx, instance, id)
	switch {
	case err != nil:
		return none, err
	case !fresh && reply != nil:
		var out T
		return out, json.Unmarshal(reply, &out)
	case !fresh && age < inFlight:
		return none, errBusy
	case !fresh:
		return none, errUncertain
	}
	out, err := fn()
	// The record must outlive the caller's deadline.
	keep, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var u unsure
	switch {
	case errors.As(err, &u):
		s.Log.Warn("a post may or may not have gone out", "instance", instance, "err", err)
		return none, errUncertain
	case err != nil:
		if rerr := s.Store.Release(keep, instance, id); rerr != nil {
			s.Log.Warn("releasing a request", "err", rerr)
		}
		return none, err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return none, fmt.Errorf("encode reply: %w", err)
	}
	if err := s.Store.Finish(keep, instance, id, raw); err != nil {
		s.Log.Warn("recording a finished request", "err", err)
	}
	return out, nil
}

// failed turns a send failure into the reply, pausing the bot on a 429.
func (s *Service) failed(bot int64, err error) error {
	var api *tg.APIError
	var we *errorsv1.Error
	switch {
	case errors.As(err, &we):
		return we
	case !errors.As(err, &api):
		return unsure{err}
	case api.IsTooManyRequests():
		s.limits.pause(bot, api.RetryAfter)
		return limited(api.RetryAfter)
	case api.Code >= 500:
		return unsure{err}
	}
	// Telegram's own words help the customer; they carry no token.
	return refuse(errorsv1.CodeFailedPrecondition, posterv1.ReasonRefused, "Telegram refused: "+strings.TrimSpace(api.Description))
}

// deliver sends to a chat the caller has been allowed into, learns from the
// answer and records the post.
func (s *Service) deliver(ctx context.Context, b Bot, chatType, instance string, chat int64, c posterv1.Content, replyTo int64) (posterv1.PostReply, error) {
	icons := true
	if caps, err := s.Store.Caps(ctx); err == nil {
		icons = capOf(caps[b.ID], scope(chatType), true) != posterv1.No
	}
	m, err := s.transmit(ctx, b, instance, chat, c, replyTo, icons)
	var api *tg.APIError
	if icons && asked(c, true).icons && errors.As(err, &api) && api.Code == 400 && iconRefused(err) {
		icons = false
		m, err = s.transmit(ctx, b, instance, chat, c, replyTo, false)
		s.learn(ctx, b.ID, chatType, posterv1.EmojiNone, posterv1.EmojiDropped)
	}
	if err != nil {
		return posterv1.PostReply{}, s.failed(b.ID, err)
	}
	text, icon := outcome(asked(c, icons), m)
	s.learn(ctx, b.ID, chatType, text, icon)
	if !icons && asked(c, true).icons {
		icon = posterv1.EmojiDropped
	}
	if err := s.Store.SavePost(context.WithoutCancel(ctx), store.Post{Instance: instance, Bot: b.ID, Chat: chat,
		Message: m.MessageID, Media: c.Media != nil}); err != nil {
		s.Log.Error("a post was made but not recorded; only an admin can remove it", "chat", chat, "message", m.MessageID, "err", err)
	}
	return posterv1.PostReply{MessageID: m.MessageID, Helper: b.Username, Emoji: text, Icon: icon}, nil
}

// Post posts in a chat the owner administers.
func (s *Service) Post(ctx context.Context, r posterv1.PostRequest) (posterv1.PostReply, error) {
	var none posterv1.PostReply
	if err := r.Validate(); err != nil {
		return none, invalid(err)
	}
	owner, err := s.asOwner(ctx, r.Auth)
	if err != nil {
		return none, err
	}
	return once(ctx, s, r.Instance, r.RequestID, func() (posterv1.PostReply, error) {
		b, st, err := s.allowed(ctx, owner, r.ChatID, r.Helper)
		if err != nil {
			return none, err
		}
		if err := s.limits.take(r.Instance, b.ID); err != nil {
			return none, err
		}
		out, err := s.deliver(ctx, b, st.chatType, r.Instance, r.ChatID, r.Content, r.ReplyTo)
		if err == nil && r.Pin {
			out.Pinned = s.pin(ctx, b, r.ChatID, out.MessageID)
		}
		return out, err
	})
}

func (s *Service) pin(ctx context.Context, b Bot, chat, message int64) bool {
	if err := b.TG.PinChatMessage(ctx, chat, message, true); err != nil {
		s.Log.Info("pinning a post", "chat", chat, "err", err)
		return false
	}
	return true
}

var errNotYours = refuse(errorsv1.CodeNotFound, posterv1.ReasonNotYours, "that is not a post of this bot")

// own is the helper that made a post of this instance.
func (s *Service) own(ctx context.Context, instance string, chat, message int64) (Bot, store.Post, error) {
	p, err := s.Store.PostOf(ctx, instance, chat, message)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return Bot{}, p, errNotYours
	case err != nil:
		return Bot{}, p, err
	}
	for _, b := range s.Fleet.Posters() {
		if b.ID == p.Bot {
			return b, p, nil
		}
	}
	return Bot{}, p, errNoHelper
}

// Edit replaces the text and buttons of one of the instance's own posts, while
// the owner still administers the chat.
func (s *Service) Edit(ctx context.Context, r posterv1.EditRequest) (posterv1.Done, error) {
	var none posterv1.Done
	if err := r.Validate(); err != nil {
		return none, invalid(err)
	}
	owner, err := s.asOwner(ctx, r.Auth)
	if err != nil {
		return none, err
	}
	b, p, err := s.own(ctx, r.Instance, r.ChatID, r.MessageID)
	if err != nil {
		return none, err
	}
	if _, _, err := s.allowed(ctx, owner, r.ChatID, b.Username); err != nil {
		return none, err
	}
	o := tg.SendOpts{CaptionEntities: entities(r.Content), ReplyMarkup: keyboard(r.Content.Buttons, true)}
	if p.Media {
		err = b.TG.EditCaptionOpts(ctx, r.ChatID, r.MessageID, r.Content.Text, o)
	} else {
		err = b.TG.EditMessageOpts(ctx, r.ChatID, r.MessageID, r.Content.Text, o)
	}
	if err != nil && !strings.Contains(strings.ToLower(err.Error()), "message is not modified") {
		return none, s.failed(b.ID, err)
	}
	return posterv1.Done{OK: true}, nil
}

// Delete removes one of the instance's own posts; already gone is done.
func (s *Service) Delete(ctx context.Context, r posterv1.MessageRequest) (posterv1.Done, error) {
	var none posterv1.Done
	if err := r.Validate(); err != nil {
		return none, invalid(err)
	}
	if err := s.authenticate(ctx, r.Auth); err != nil {
		return none, err
	}
	b, _, err := s.own(ctx, r.Instance, r.ChatID, r.MessageID)
	if errors.Is(err, errNotYours) {
		return none, err
	}
	if err != nil {
		return none, err
	}
	if err := b.TG.DeleteMessage(ctx, r.ChatID, r.MessageID); err != nil && !goneAlready(err) {
		return none, s.failed(b.ID, err)
	}
	if err := s.Store.Deleted(ctx, r.ChatID, r.MessageID); err != nil {
		return none, err
	}
	return posterv1.Done{OK: true}, nil
}

func goneAlready(err error) bool {
	d := strings.ToLower(err.Error())
	return strings.Contains(d, "message to delete not found") || strings.Contains(d, "message_id_invalid")
}

// Pin pins one of the instance's own posts.
func (s *Service) Pin(ctx context.Context, r posterv1.MessageRequest) (posterv1.Done, error) {
	var none posterv1.Done
	if err := r.Validate(); err != nil {
		return none, invalid(err)
	}
	owner, err := s.asOwner(ctx, r.Auth)
	if err != nil {
		return none, err
	}
	b, _, err := s.own(ctx, r.Instance, r.ChatID, r.MessageID)
	if err != nil {
		return none, err
	}
	if _, _, err := s.allowed(ctx, owner, r.ChatID, b.Username); err != nil {
		return none, err
	}
	if err := b.TG.PinChatMessage(ctx, r.ChatID, r.MessageID, true); err != nil {
		return none, s.failed(b.ID, err)
	}
	return posterv1.Done{OK: true}, nil
}
