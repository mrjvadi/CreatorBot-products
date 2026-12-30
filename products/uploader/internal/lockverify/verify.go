// Package lockverify turns "this chat" into a chat the bot can really enforce
// a lock on: it resolves the reference and checks, with Telegram, that the bot
// is an administrator there. Both the bot's /gl add and the panel's add form
// use it, so the two refuse exactly the same things.
//
// Why admin: getChatMember is only guaranteed to answer about other people
// when the bot is an administrator of the chat, and chat_member updates (the
// leave notice) arrive only to an administrator (BOTAPI_FACTS.md). A lock on a
// chat where the bot is not admin would fail every membership check and lock
// every user out, so it is refused before it is saved.
package lockverify

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/forcejoin"
)

// API is the part of the Bot API the check needs. *tg.Client implements it.
type API interface {
	GetChat(ctx context.Context, ref string) (tg.Chat, error)
	GetChatMember(ctx context.Context, chatID, userID int64) (tg.ChatMember, error)
	GetMe(ctx context.Context) (tg.User, error)
}

// LinkMaker is optional: when the API has it and the chat has no public
// username, the check makes an invite link for the join button.
type LinkMaker interface {
	CreateChatInviteLink(ctx context.Context, chatID int64, o tg.InviteLinkOpts) (tg.ChatInviteLink, error)
}

// Members is the renter's paired ممبر bot, which can check a chat the bot
// itself cannot (the renter made the ممبر an admin there, not this bot). It
// is optional: a nil Members is the bot alone. memberlink.Hub implements it.
type Members interface {
	// Verifiable says whether membership of chat can be checked at all.
	Verifiable(ctx context.Context, chat int64) (ok bool, how string)
	// Channel is the ممبر's own entry for chat, when it has one.
	Channel(ctx context.Context, chat int64) (linkv1.Channel, bool)
}

// What can be wrong, each a sentence the caller maps to its own language.
var (
	// ErrNoSuchChat: Telegram does not know the chat, or the bot cannot see it.
	ErrNoSuchChat = errors.New("lockverify: no such chat, or the bot cannot see it")
	// ErrNotAGroupOrChannel: a private chat or a user, not something to join.
	ErrNotAGroupOrChannel = errors.New("lockverify: not a channel or a group")
	// ErrBotNotAdmin: the bot is in the chat but is not an administrator (or is
	// not in it at all).
	ErrBotNotAdmin = errors.New("lockverify: the bot is not an administrator of this chat")
)

// Result is a verified chat.
type Result struct {
	ChatID int64
	Type   string // group, supergroup, channel
	Title  string
	// URL is the join link: the public t.me link, or a fresh invite link, or
	// "" when neither could be had and the renter must give one.
	URL string
	// AutoLink is true when URL was made by the bot (an invite link).
	AutoLink bool
}

// Verify resolves ref and checks the bot's rights.
func Verify(ctx context.Context, api API, ref string) (Result, error) {
	return VerifyVia(ctx, api, nil, ref)
}

// VerifyVia is Verify where a paired ممبر may stand in for the bot: a chat the
// bot is no admin of, or cannot even see, is accepted when the ممبر covers it.
func VerifyVia(ctx context.Context, api API, via Members, ref string) (Result, error) {
	chat, err := api.GetChat(ctx, ref)
	if err != nil {
		if !isChatNotFound(err) {
			return Result{}, fmt.Errorf("lockverify: getChat: %w", err)
		}
		id, _ := strconv.ParseInt(ref, 10, 64) // 0 for an @name
		if res, ok := byMember(ctx, via, id); ok {
			return res, nil
		}
		return Result{}, ErrNoSuchChat
	}
	return VerifyChatVia(ctx, api, via, chat)
}

// VerifyChat is Verify for a chat already in hand (a forwarded channel post
// carries the chat).
func VerifyChat(ctx context.Context, api API, chat tg.Chat) (Result, error) {
	return VerifyChatVia(ctx, api, nil, chat)
}

// VerifyChatVia is VerifyChat with the ممبر allowed to stand in for the bot.
func VerifyChatVia(ctx context.Context, api API, via Members, chat tg.Chat) (Result, error) {
	res, err := verifyAdmin(ctx, api, chat)
	if !errors.Is(err, ErrBotNotAdmin) || via == nil {
		return res, err
	}
	if ok, _ := via.Verifiable(ctx, chat.ID); !ok {
		return res, err
	}
	out := Result{ChatID: chat.ID, Type: chat.Type, Title: chat.Title, URL: forcejoin.PublicURL(chat.Username)}
	if c, found := via.Channel(ctx, chat.ID); found && out.URL == "" {
		out.URL = c.URL
	}
	return out, nil
}

// byMember is a chat only the ممبر can see, named by its numeric id.
func byMember(ctx context.Context, via Members, id int64) (Result, bool) {
	if via == nil || id == 0 {
		return Result{}, false
	}
	c, ok := via.Channel(ctx, id)
	if !ok {
		return Result{}, false
	}
	return Result{ChatID: c.ChatID, Type: "channel", Title: c.Title, URL: c.URL}, true
}

// verifyAdmin is the check with the bot's own token.
func verifyAdmin(ctx context.Context, api API, chat tg.Chat) (Result, error) {
	switch chat.Type {
	case "group", "supergroup", "channel":
	default:
		return Result{}, ErrNotAGroupOrChannel
	}
	v, err := verifier(ctx, api)
	if err != nil {
		return Result{}, err
	}
	code, m := v.Standing(ctx, chat)
	if code != forcejoin.CheckOK {
		return Result{}, refused(forcejoin.Refusal(code))
	}
	res := Result{ChatID: chat.ID, Type: chat.Type, Title: chat.Title, URL: forcejoin.PublicURL(chat.Username)}
	if res.URL == "" && (m.CanInviteUsers || m.Status == "creator") {
		if l, err := v.API.CreateChatInviteLink(ctx, chat.ID, tg.InviteLinkOpts{Name: "lock"}); err == nil && l.InviteLink != "" {
			res.URL, res.AutoLink = l.InviteLink, true
		}
	}
	return res, nil
}

// verifier is kit/forcejoin's check of this bot's own place in a chat.
func verifier(ctx context.Context, api API) (forcejoin.Verifier, error) {
	me, err := api.GetMe(ctx)
	if err != nil {
		return forcejoin.Verifier{}, fmt.Errorf("lockverify: getMe: %w", err)
	}
	return forcejoin.Verifier{API: kitAPI{api}, BotID: me.ID}, nil
}

// kitAPI gives a bot that cannot make invite links a way to say so.
type kitAPI struct{ API }

func (a kitAPI) CreateChatInviteLink(ctx context.Context, chat int64, o tg.InviteLinkOpts) (tg.ChatInviteLink, error) {
	m, ok := a.API.(LinkMaker)
	if !ok {
		return tg.ChatInviteLink{}, errors.New("lockverify: this bot cannot make invite links")
	}
	return m.CreateChatInviteLink(ctx, chat, o)
}

// refused says a kit refusal in this package's errors.
func refused(err error) error {
	switch {
	case errors.Is(err, forcejoin.Refusal(forcejoin.CheckNotAdmin)):
		return ErrBotNotAdmin
	case errors.Is(err, forcejoin.Refusal(forcejoin.CheckNotAChat)):
		return ErrNotAGroupOrChannel
	case errors.Is(err, forcejoin.ErrPublicChat):
		return ErrPublicChat
	case errors.Is(err, forcejoin.ErrNoInviteRight):
		return ErrNoInviteRight
	}
	return fmt.Errorf("lockverify: telegram: %w", err)
}

func isChatNotFound(err error) bool {
	var e *tg.APIError
	return errors.As(err, &e) && (e.Code == 400 || e.Code == 404)
}

func isForbidden(err error) bool {
	var e *tg.APIError
	return errors.As(err, &e) && e.Code == 403
}

// The real client satisfies the check, so the panel (which holds it as a
// Messenger) and the bot can both use it.
var _ API = (*tg.Client)(nil)
var _ LinkMaker = (*tg.Client)(nil)
