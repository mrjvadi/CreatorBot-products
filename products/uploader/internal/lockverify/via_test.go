package lockverify

import (
	"context"
	"errors"
	"testing"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

// covering is a ممبر that covers the listed chats.
type covering map[int64]linkv1.Channel

func (c covering) Verifiable(_ context.Context, chat int64) (bool, string) {
	_, ok := c[chat]
	return ok, "member"
}

func (c covering) Channel(_ context.Context, chat int64) (linkv1.Channel, bool) {
	ch, ok := c[chat]
	return ch, ok
}

func TestAChatTheMemberCoversIsAcceptedWhereTheBotIsNoAdmin(t *testing.T) {
	api := &fakeAPI{
		chats:   map[string]tg.Chat{"-1002": {ID: -1002, Type: "channel", Title: "News"}},
		members: map[int64]tg.ChatMember{-1002: {Status: "member"}},
	}
	via := covering{-1002: {ChatID: -1002, URL: "https://t.me/+news", OK: true}}
	res, err := VerifyVia(context.Background(), api, via, "-1002")
	if err != nil || res.ChatID != -1002 || res.URL != "https://t.me/+news" || res.AutoLink {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := Verify(context.Background(), api, "-1002"); !errors.Is(err, ErrBotNotAdmin) {
		t.Fatalf("the bot alone still refuses: %v", err)
	}
}

func TestAChatOnlyTheMemberCanSeeIsAcceptedByItsId(t *testing.T) {
	api := &fakeAPI{chats: map[string]tg.Chat{}}
	via := covering{-1009: {ChatID: -1009, Title: "Private", URL: "https://t.me/+p", OK: true}}
	res, err := VerifyVia(context.Background(), api, via, "-1009")
	if err != nil || res.ChatID != -1009 || res.Title != "Private" {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := VerifyVia(context.Background(), api, via, "-1010"); !errors.Is(err, ErrNoSuchChat) {
		t.Fatalf("a chat nobody has: %v", err)
	}
}

func TestAChatNobodyCoversIsStillRefused(t *testing.T) {
	api := &fakeAPI{
		chats:   map[string]tg.Chat{"-1002": {ID: -1002, Type: "channel"}},
		members: map[int64]tg.ChatMember{-1002: {Status: "member"}},
	}
	if _, err := VerifyVia(context.Background(), api, covering{}, "-1002"); !errors.Is(err, ErrBotNotAdmin) {
		t.Fatalf("got %v", err)
	}
}
