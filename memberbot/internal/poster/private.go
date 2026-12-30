package poster

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/memberbot/internal/store"
)

// Send delivers content privately to the person in the identity token, or
// answers the one-time link that will.
func (s *Service) Send(ctx context.Context, r posterv1.SendRequest) (posterv1.SendReply, error) {
	var none posterv1.SendReply
	if err := r.Validate(); err != nil {
		return none, invalid(err)
	}
	if err := s.authenticate(ctx, r.Auth); err != nil {
		return none, err
	}
	person, err := s.identity(r.Instance, r.Identity)
	if err != nil {
		return none, err
	}
	bots, err := s.candidatesForSend(ctx, r.Helper, person)
	if err != nil {
		return none, err
	}
	return once(ctx, s, r.Instance, r.RequestID, func() (posterv1.SendReply, error) {
		for _, b := range bots.started {
			if err := s.limits.take(r.Instance, b.ID); err != nil {
				return none, err
			}
			out, err := s.deliver(ctx, b, "private", r.Instance, person, r.Content, 0)
			if blocked(err) {
				continue // they blocked this one: offer a new Start
			}
			return posterv1.SendReply{Sent: err == nil, Helper: b.Username, Emoji: out.Emoji, Icon: out.Icon}, err
		}
		return s.startLink(ctx, bots.first, r, person)
	})
}

type sendBots struct {
	started []Bot
	first   Bot // the one to offer a link of
}

func (s *Service) candidatesForSend(ctx context.Context, want string, person int64) (sendBots, error) {
	var out sendBots
	for _, b := range s.ranked(ctx) {
		if want != "" && !strings.EqualFold(want, b.Username) {
			continue
		}
		if out.first.ID == 0 {
			out.first = b.Bot
		}
		ok, err := s.Store.HasStarted(ctx, b.ID, person)
		if err != nil {
			return out, err
		}
		if ok {
			out.started = append(out.started, b.Bot)
		}
	}
	if out.first.ID == 0 {
		return out, errNoHelper
	}
	return out, nil
}

func blocked(err error) bool {
	var we *errorsv1.Error
	if !errors.As(err, &we) || we.Details[errorsv1.DetailReason] != posterv1.ReasonRefused {
		return false
	}
	d := strings.ToLower(we.Message)
	return strings.Contains(d, "blocked") || strings.Contains(d, "can't initiate") || strings.Contains(d, "deactivated")
}

// startLink keeps the content for the person and answers the link.
func (s *Service) startLink(ctx context.Context, b Bot, r posterv1.SendRequest, person int64) (posterv1.SendReply, error) {
	var none posterv1.SendReply
	if r.Content.Media != nil {
		if _, err := s.media.get(r.Instance, *r.Content.Media); err != nil {
			return none, err
		}
	}
	code, err := secret(24)
	if err != nil {
		return none, err
	}
	raw, err := json.Marshal(r.Content)
	if err != nil {
		return none, err
	}
	expires := s.Now().Add(posterv1.CodeTTL)
	err = s.Store.SaveCode(ctx, hashOf(code), store.Code{Instance: r.Instance, User: person, Bot: b.ID, Content: raw, Expires: expires})
	if err != nil {
		return none, err
	}
	return posterv1.SendReply{Helper: b.Username, StartURL: "https://t.me/" + b.Username + "?start=" + code, ExpiresAt: expires}, nil
}

// OnStart is a private message to a helper: /start, with or without a code.
func (s *Service) OnStart(ctx context.Context, b Bot, m tg.Message) {
	if m.From == nil || m.Chat.Type != "private" || !strings.HasPrefix(m.Text, "/start") {
		return
	}
	user := m.From.ID
	if err := s.Store.Started(ctx, b.ID, user); err != nil {
		s.Log.Warn("recording a start", "err", err)
	}
	code := strings.TrimSpace(strings.TrimPrefix(m.Text, "/start"))
	if code == "" {
		s.welcome(ctx, b, user)
		return
	}
	c, err := s.Store.TakeCode(ctx, hashOf(code), user, b.ID, s.Now())
	if errors.Is(err, store.ErrNotFound) {
		s.say(ctx, b, user, "bad_link")
		return
	}
	if err != nil {
		s.Log.Warn("taking a start code", "err", err)
		s.say(ctx, b, user, "try_again")
		return
	}
	var content posterv1.Content
	if err := json.Unmarshal(c.Content, &content); err != nil {
		s.say(ctx, b, user, "expired")
		return
	}
	if _, err := s.deliver(ctx, b, "private", c.Instance, user, content, 0); err != nil {
		s.Log.Warn("delivering after a start", "err", err)
		s.say(ctx, b, user, "expired")
	}
}

// OnMyChatMember records where a helper is.
func (s *Service) OnMyChatMember(ctx context.Context, bot int64, u tg.ChatMemberUpdated) {
	if u.Chat.Type == "private" {
		return
	}
	var err error
	switch m := u.NewChatMember; m.Status {
	case "left", "kicked":
		err = s.Store.ForgetChat(ctx, bot, u.Chat.ID)
	default:
		err = s.Store.SaveChat(ctx, store.Chat{Bot: bot, ID: u.Chat.ID, Type: u.Chat.Type, Title: u.Chat.Title,
			Username: u.Chat.Username, CanPost: canPost(u.Chat.Type, m), AddedBy: u.From.ID})
	}
	if err != nil {
		s.Log.Warn("recording a helper's chat", "bot", bot, "chat", u.Chat.ID, "err", err)
	}
}
