package lockverify

import (
	"context"
	"errors"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

type fakeAPI struct {
	chats   map[string]tg.Chat
	members map[int64]tg.ChatMember // chat -> the bot's own standing
	calls   int
}

func (f *fakeAPI) GetChat(_ context.Context, ref string) (tg.Chat, error) {
	f.calls++
	c, ok := f.chats[ref]
	if !ok {
		return tg.Chat{}, &tg.APIError{Code: 400, Description: "Bad Request: chat not found"}
	}
	return c, nil
}
func (f *fakeAPI) GetChatMember(_ context.Context, chat, user int64) (tg.ChatMember, error) {
	if user != 777 {
		return tg.ChatMember{}, errors.New("the bot should ask about itself")
	}
	m, ok := f.members[chat]
	if !ok {
		return tg.ChatMember{}, &tg.APIError{Code: 400, Description: "Bad Request: user not found"}
	}
	return m, nil
}
func (f *fakeAPI) GetMe(context.Context) (tg.User, error) { return tg.User{ID: 777}, nil }

type linkAPI struct{ *fakeAPI }

func (linkAPI) CreateChatInviteLink(context.Context, int64, tg.InviteLinkOpts) (tg.ChatInviteLink, error) {
	return tg.ChatInviteLink{InviteLink: "https://t.me/+made"}, nil
}

func TestVerifyByUsernameAcceptsAnAdminAndUsesThePublicLink(t *testing.T) {
	api := &fakeAPI{
		chats:   map[string]tg.Chat{"@mychannel": {ID: -1001, Type: "channel", Title: "My", Username: "mychannel"}},
		members: map[int64]tg.ChatMember{-1001: {Status: "administrator"}},
	}
	res, err := Verify(context.Background(), api, "@mychannel")
	if err != nil || res.ChatID != -1001 || res.URL != "https://t.me/mychannel" || res.Title != "My" || res.AutoLink {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestVerifyRefusesWhereTheBotIsNotAdmin(t *testing.T) {
	api := &fakeAPI{
		chats:   map[string]tg.Chat{"-1002": {ID: -1002, Type: "supergroup"}, "-1003": {ID: -1003, Type: "supergroup"}},
		members: map[int64]tg.ChatMember{-1002: {Status: "member"}}, // -1003: bot absent
	}
	for _, ref := range []string{"-1002", "-1003"} {
		if _, err := Verify(context.Background(), api, ref); !errors.Is(err, ErrBotNotAdmin) {
			t.Errorf("%v: got %v", ref, err)
		}
	}
}

func TestVerifyRefusesUnknownAndPrivateChats(t *testing.T) {
	api := &fakeAPI{chats: map[string]tg.Chat{"5": {ID: 5, Type: "private"}}}
	if _, err := Verify(context.Background(), api, "@nobodyhere"); !errors.Is(err, ErrNoSuchChat) {
		t.Fatalf("got %v", err)
	}
	if _, err := Verify(context.Background(), api, "5"); !errors.Is(err, ErrNotAGroupOrChannel) {
		t.Fatalf("got %v", err)
	}
}

func TestAPrivateChatGetsAnInviteLinkWhenTheBotMayInvite(t *testing.T) {
	base := &fakeAPI{
		chats:   map[string]tg.Chat{"-1004": {ID: -1004, Type: "channel", Title: "Private"}},
		members: map[int64]tg.ChatMember{-1004: {Status: "administrator", CanInviteUsers: true}},
	}
	res, err := Verify(context.Background(), linkAPI{base}, "-1004")
	if err != nil || res.URL != "https://t.me/+made" || !res.AutoLink {
		t.Fatalf("%+v %v", res, err)
	}
	// Without the right, or without a LinkMaker, the link is left for the renter.
	base.members[-1004] = tg.ChatMember{Status: "administrator"}
	if res, err := Verify(context.Background(), linkAPI{base}, "-1004"); err != nil || res.URL != "" {
		t.Fatalf("%+v %v", res, err)
	}
	base.members[-1004] = tg.ChatMember{Status: "administrator", CanInviteUsers: true}
	if res, err := Verify(context.Background(), base, "-1004"); err != nil || res.URL != "" {
		t.Fatalf("%+v %v", res, err)
	}
}
