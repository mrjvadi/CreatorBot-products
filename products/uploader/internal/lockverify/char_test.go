package lockverify

import (
	"context"
	"errors"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

// What the check answers for each thing Telegram can say, pinned before the
// check moved to kit/forcejoin.

type scripted struct {
	chat                   tg.Chat
	member                 tg.ChatMember
	chatErr, memberErr, me error
	linkErr                error
	made                   []tg.InviteLinkOpts
}

func (s *scripted) GetChat(context.Context, string) (tg.Chat, error) { return s.chat, s.chatErr }
func (s *scripted) GetChatMember(context.Context, int64, int64) (tg.ChatMember, error) {
	return s.member, s.memberErr
}
func (s *scripted) GetMe(context.Context) (tg.User, error) { return tg.User{ID: 777}, s.me }
func (s *scripted) CreateChatInviteLink(_ context.Context, _ int64, o tg.InviteLinkOpts) (tg.ChatInviteLink, error) {
	s.made = append(s.made, o)
	if s.linkErr != nil {
		return tg.ChatInviteLink{}, s.linkErr
	}
	return tg.ChatInviteLink{InviteLink: "https://t.me/+made"}, nil
}

var known = []error{ErrNoSuchChat, ErrNotAGroupOrChannel, ErrBotNotAdmin, ErrPublicChat, ErrNoInviteRight}

// check is err == want; want nil with failed means "an error of none of ours".
func check(t *testing.T, name string, err, want error, failed bool) {
	t.Helper()
	switch {
	case want != nil:
		if !errors.Is(err, want) {
			t.Errorf("%s: got %v, want %v", name, err, want)
		}
	case failed:
		for _, k := range known {
			if errors.Is(err, k) {
				t.Errorf("%s: got %v, want a plain failure", name, err)
			}
		}
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	case err != nil:
		t.Errorf("%s: %v", name, err)
	}
}

func apiErr(code int) error { return &tg.APIError{Code: code, Description: "x"} }

var group = tg.Chat{ID: -9, Type: "supergroup", Title: "G"}

func TestVerifyAnswers(t *testing.T) {
	admin := tg.ChatMember{Status: "administrator", CanInviteUsers: true}
	for _, c := range []struct {
		name   string
		api    scripted
		want   error
		failed bool
		url    string
	}{
		{name: "getChat 400", api: scripted{chatErr: apiErr(400)}, want: ErrNoSuchChat},
		{name: "getChat 404", api: scripted{chatErr: apiErr(404)}, want: ErrNoSuchChat},
		{name: "getChat 403", api: scripted{chatErr: apiErr(403)}, failed: true},
		{name: "getChat network", api: scripted{chatErr: errors.New("down")}, failed: true},
		{name: "getMe", api: scripted{chat: group, me: errors.New("down")}, failed: true},
		{name: "member 400", api: scripted{chat: group, memberErr: apiErr(400)}, want: ErrBotNotAdmin},
		{name: "member 403", api: scripted{chat: group, memberErr: apiErr(403)}, want: ErrBotNotAdmin},
		{name: "member 500", api: scripted{chat: group, memberErr: apiErr(500)}, failed: true},
		{name: "not admin", api: scripted{chat: group, member: tg.ChatMember{Status: "member"}}, want: ErrBotNotAdmin},
		{name: "creator", api: scripted{chat: group, member: tg.ChatMember{Status: "creator"}}, url: "https://t.me/+made"},
		{name: "no link", api: scripted{chat: group, member: admin, linkErr: errors.New("down")}},
	} {
		res, err := Verify(context.Background(), &c.api, "-9")
		check(t, c.name, err, c.want, c.failed)
		if res.URL != c.url || res.AutoLink != (c.url != "") {
			t.Errorf("%s: %+v", c.name, res)
		}
		if c.url != "" && (len(c.api.made) != 1 || c.api.made[0].Name != "lock" || c.api.made[0].CreatesJoinRequest) {
			t.Errorf("%s: links %+v", c.name, c.api.made)
		}
	}
}

func TestRequestLinkAnswers(t *testing.T) {
	admin := tg.ChatMember{Status: "administrator", CanInviteUsers: true}
	public := group
	public.Username = "openchat"
	for _, c := range []struct {
		name   string
		api    scripted
		want   error
		failed bool
	}{
		{name: "getChat 400", api: scripted{chatErr: apiErr(400)}, want: ErrBotNotAdmin},
		{name: "getChat 403", api: scripted{chatErr: apiErr(403)}, want: ErrBotNotAdmin},
		{name: "getChat network", api: scripted{chatErr: errors.New("down")}, failed: true},
		{name: "private", api: scripted{chat: tg.Chat{ID: 5, Type: "private"}}, want: ErrNotAGroupOrChannel},
		{name: "public", api: scripted{chat: public, member: tg.ChatMember{Status: "member"}}, want: ErrPublicChat},
		{name: "member 403", api: scripted{chat: group, memberErr: apiErr(403)}, want: ErrBotNotAdmin},
		{name: "member 500", api: scripted{chat: group, memberErr: apiErr(500)}, failed: true},
		{name: "not admin", api: scripted{chat: group, member: tg.ChatMember{Status: "member"}}, want: ErrBotNotAdmin},
		{name: "no right", api: scripted{chat: group, member: tg.ChatMember{Status: "administrator"}}, want: ErrNoInviteRight},
		{name: "link fails", api: scripted{chat: group, member: admin, linkErr: errors.New("down")}, failed: true},
		{name: "ok", api: scripted{chat: group, member: admin}},
		{name: "creator", api: scripted{chat: group, member: tg.ChatMember{Status: "creator"}}},
	} {
		url, err := RequestLink(context.Background(), &c.api, -9)
		check(t, c.name, err, c.want, c.failed)
		if c.want == nil && !c.failed && (url != "https://t.me/+made" || len(c.api.made) != 1 ||
			c.api.made[0].Name != "lock-request" || !c.api.made[0].CreatesJoinRequest) {
			t.Errorf("%s: %q %+v", c.name, url, c.api.made)
		}
	}
}
