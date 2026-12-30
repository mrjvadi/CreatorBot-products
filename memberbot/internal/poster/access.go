package poster

import (
	"context"
	"errors"
	"strconv"
	"strings"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

var (
	errNotAdmin  = refuse(errorsv1.CodePermissionDenied, posterv1.ReasonNotAdmin, "the owner does not administer that chat")
	errNotInChat = refuse(errorsv1.CodeFailedPrecondition, posterv1.ReasonNotInChat, "the helper cannot post in that chat")
)

// scope is which capability a chat of this type needs.
func scope(chatType string) posterv1.Target {
	if chatType == "channel" {
		return posterv1.Channel
	}
	return posterv1.Group
}

// canPost is the bot's own right to post.
func canPost(chatType string, m tg.ChatMember) bool {
	switch m.Status {
	case "creator":
		return true
	case "administrator":
		return chatType != "channel" || m.CanPostMessages
	case "member":
		return chatType != "channel"
	}
	return false
}

// mayPostFor is whether the owner may have a helper post there: only an
// administrator, and in a channel only one who may post.
func mayPostFor(chatType string, m tg.ChatMember) bool {
	switch m.Status {
	case "creator":
		return true
	case "administrator":
		return chatType != "channel" || m.CanPostMessages
	}
	return false
}

// answered reports an error that is Telegram's answer about the chat, not a
// failure to answer.
func answered(err error) bool {
	var api *tg.APIError
	if !errors.As(err, &api) {
		return false
	}
	d := strings.ToLower(api.Description)
	return api.Code == 403 || api.Code == 400 && (strings.Contains(d, "chat not found") ||
		strings.Contains(d, "user not found") || strings.Contains(d, "participant_id_invalid") ||
		strings.Contains(d, "not a member") || strings.Contains(d, "chat_admin_required") ||
		strings.Contains(d, "member list is inaccessible"))
}

// standing is what one bot and the owner are in a chat, right now.
type standing struct {
	chatType, title, username string
	botCanPost, ownerAdmin    bool
}

// look asks Telegram with this bot. An error means Telegram did not say.
func look(ctx context.Context, b Bot, chat, owner int64) (standing, error) {
	var out standing
	c, err := b.TG.GetChat(ctx, strconv.FormatInt(chat, 10))
	if err != nil {
		return out, silence(err)
	}
	out.chatType, out.title, out.username = c.Type, c.Title, c.Username
	me, err := b.TG.GetChatMember(ctx, chat, b.ID)
	if err != nil {
		return out, silence(err)
	}
	out.botCanPost = canPost(c.Type, me)
	om, err := b.TG.GetChatMember(ctx, chat, owner)
	if err != nil {
		return out, silence(err)
	}
	out.ownerAdmin = mayPostFor(c.Type, om)
	return out, nil
}

// silence keeps an error only when Telegram did not answer the question.
func silence(err error) error {
	if answered(err) {
		return nil
	}
	return err
}

// maxTries bounds how many bots one request asks Telegram with.
const maxTries = 4

// allowed picks the bot that may post in chat for owner: the wanted one, or
// the best of those in it.
func (s *Service) allowed(ctx context.Context, owner, chat int64, want string) (Bot, standing, error) {
	bots, err := s.candidates(ctx, chat, want)
	if err != nil {
		return Bot{}, standing{}, err
	}
	notAdmin, silent := false, false
	for _, b := range bots {
		st, err := look(ctx, b, chat, owner)
		switch {
		case err != nil:
			s.Log.Warn("asking Telegram about a chat", "bot", b.ID, "chat", chat, "err", err)
			silent = true
		case st.botCanPost && st.ownerAdmin:
			return b, st, nil
		case st.botCanPost:
			notAdmin = true
		}
	}
	switch {
	case notAdmin:
		return Bot{}, standing{}, errNotAdmin
	case silent:
		return Bot{}, standing{}, unavailable("Telegram did not answer")
	}
	return Bot{}, standing{}, errNotInChat
}

// candidates are the helpers to try, those known to be in the chat first; the
// others are tried too, because a bot added before it had the role is not
// recorded.
func (s *Service) candidates(ctx context.Context, chat int64, want string) ([]Bot, error) {
	posters := s.ranked(ctx)
	if want != "" {
		for _, b := range posters {
			if strings.EqualFold(b.Username, want) {
				return []Bot{b.Bot}, nil
			}
		}
		return nil, errNoHelper
	}
	if len(posters) == 0 {
		return nil, errNoHelper
	}
	known, err := s.Store.BotsIn(ctx, chat)
	if err != nil {
		return nil, err
	}
	in := map[int64]bool{}
	for _, c := range known {
		in[c.Bot] = c.CanPost
	}
	var first, rest []Bot
	for _, b := range posters {
		if in[b.ID] {
			first = append(first, b.Bot)
		} else {
			rest = append(rest, b.Bot)
		}
	}
	out := append(first, rest...)
	return out[:min(len(out), maxTries)], nil
}
