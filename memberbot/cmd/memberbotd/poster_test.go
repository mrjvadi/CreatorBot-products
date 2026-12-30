package main

import (
	"context"
	"crypto/ed25519"
	"slices"
	"testing"
	"time"

	creatorv1 "github.com/mrjvadi/platform-contracts/creator/v1"
	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
)

const renter = int64(5_000_000_001)

// fakeCreator says every instance is running and owned by renter.
func fakeCreator(t *testing.T, conn *natsx.Conn) {
	t.Helper()
	err := conn.QueueRespond(creatorv1.SubjInstance, "test-creator", typed(quiet(), "instance",
		func(_ context.Context, r creatorv1.InstanceRequest) (creatorv1.Instance, error) {
			return creatorv1.Instance{ID: r.Instance, User: "user:5000000001", Desired: "running"}, nil
		}))
	if err != nil {
		t.Fatal(err)
	}
}

func TestAPosterBotPostsForAProductAndTheMemberRoleStaysAsItWas(t *testing.T) {
	url := broker(t)
	api := newBotAPI(t)
	api.token, api.pendingFirst, api.adminOf = addable, adminUpdate, renter
	cfg := managedConfig(t, url, api.srv.URL)
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg.PlatformKey, cfg.ServiceKey = pub, "k"
	_, stop := start(t, cfg)
	conn := dial(t, url)
	fakeCreator(t, conn)

	view := func() memberv1.PoolReply {
		return query[memberv1.PoolRequest, memberv1.PoolReply](t, conn, memberv1.SubjAdminPool, memberv1.PoolRequest{Caller: "panel"})
	}
	if _, err := call[memberv1.PoolAddRequest, memberv1.PoolActionReply](t, conn, memberv1.SubjAdminPoolAdd,
		memberv1.PoolAddRequest{Caller: "panel", Actor: 5, Token: addable}); err != nil {
		t.Fatal(err)
	}
	until(t, "the bot covers its chat", func() bool { v := view(); return len(v.Bots) == 1 && v.Bots[0].Chats == 1 })
	if v := view(); !slices.Equal(v.Bots[0].Roles, []string{memberv1.RoleMember}) || !v.PosterOn {
		t.Fatalf("a bot is a member bot until told otherwise: %+v", v)
	}
	enroll := func() (posterv1.EnrollReply, error) {
		token, err := panelv1.Sign(priv, panelv1.Identity{Instance: "inst_a", TelegramID: renter, IssuedAt: time.Now(), ExpiresAt: time.Now().Add(time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		return call[posterv1.EnrollRequest, posterv1.EnrollReply](t, conn, posterv1.SubjEnroll, posterv1.EnrollRequest{Instance: "inst_a", Identity: token})
	}
	if _, err := enroll(); errorsv1.Reason(err) != posterv1.ReasonOff {
		t.Fatalf("with no poster bot the feature is off: %v", err)
	}
	roles := func(member, poster bool) memberv1.PoolBot {
		r, err := call[memberv1.PoolRolesRequest, memberv1.PoolActionReply](t, conn, memberv1.SubjAdminPoolRoles,
			memberv1.PoolRolesRequest{Caller: "panel", Actor: 5, BotID: 1, Member: member, Poster: poster})
		if err != nil {
			t.Fatal(err)
		}
		return r.Bot
	}
	if b := roles(true, true); b.Groups != "unknown" || b.Channels != "unknown" || b.Chats != 1 {
		t.Fatalf("poster added: %+v", b)
	}
	key, err := enroll()
	if err != nil {
		t.Fatal(err)
	}
	got, err := call[posterv1.PostRequest, posterv1.PostReply](t, conn, posterv1.SubjPost, posterv1.PostRequest{
		Auth: posterv1.Auth{Instance: "inst_a", Key: key.Key}, RequestID: "r1", ChatID: -1007, Content: posterv1.Content{Text: "hello"}})
	if err != nil || got.MessageID != 77 || got.Helper != "b" {
		t.Fatalf("post: %+v %v", got, err)
	}
	if r, err := ask(conn, "inst:x", -1007, 41); err != nil || !r.Member {
		t.Fatalf("a member check still works: %+v %v", r, err)
	}

	// Poster only: no longer offered to advertisers, and still so after a restart.
	roles(false, true)
	suggest := func() memberv1.SuggestReply {
		return query[memberv1.SuggestRequest, memberv1.SuggestReply](t, conn, memberv1.SubjSuggest, memberv1.SuggestRequest{Caller: "ads"})
	}
	if s := suggest(); len(s.Bots) != 0 {
		t.Fatalf("suggest=%+v", s)
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	api.again()
	start(t, cfg)
	until(t, "the role survives", func() bool {
		v := view()
		return len(v.Bots) == 1 && v.Bots[0].Healthy && slices.Equal(v.Bots[0].Roles, []string{memberv1.RolePoster})
	})

	off, err := call[memberv1.PoolPosterRequest, memberv1.PoolPosterReply](t, conn, memberv1.SubjAdminPoolPoster,
		memberv1.PoolPosterRequest{Caller: "panel", Actor: 5, On: false})
	if err != nil || off.On || view().PosterOn {
		t.Fatalf("switch: %+v %v", off, err)
	}
	if _, err := enroll(); errorsv1.Reason(err) != posterv1.ReasonOff {
		t.Fatalf("switched off: %v", err)
	}
}
