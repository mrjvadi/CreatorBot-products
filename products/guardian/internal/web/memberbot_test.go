package web_test

import (
	"context"
	"crypto/ed25519"
	"io"
	"log/slog"
	"strconv"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/guardian/internal/web"
	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/memberlink/memberlinktest"
)

// theMember is a paired ممبر that covers the chats listed in it.
type theMember map[int64]string

func (m theMember) Verifiable(_ context.Context, chat int64) (bool, string) {
	_, ok := m[chat]
	return ok, "member"
}

func (m theMember) Channel(_ context.Context, chat int64) (linkv1.Channel, bool) {
	title, ok := m[chat]
	return linkv1.Channel{ChatID: chat, Title: title, OK: ok}, ok
}

func (m theMember) Channels(context.Context) memberlink.Listing {
	out := memberlink.Listing{Enabled: true, Channels: []memberlink.Channel{}, Unreachable: []string{}}
	for id, title := range m {
		out.Channels = append(out.Channels, memberlink.Channel{Channel: linkv1.Channel{ChatID: id, Title: title, OK: true}, Member: "member_bot"})
	}
	return out
}

// withMember rebuilds the panel API with the member bot and the pairing routes.
func (r *rig) withMember(covered theMember) {
	r.t.Helper()
	h, err := web.New(web.Options{Words: newWords(r.t, r.st), Store: r.st, Key: r.priv.Public().(ed25519.PublicKey), Instance: "inst_G", BotUsername: "my_guard_bot", BotID: botID, Box: r.box,
		Messenger: r.msg, MemberBot: covered, Links: memberlinktest.NewMemStore(), Self: link.Self{Address: link.AddressOf("g"), Product: "guardian"},
		Now: func() time.Time { return r.now }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		r.t.Fatal(err)
	}
	r.h = h
}

func TestALockOnAChatTheMemberCoversIsAccepted(t *testing.T) {
	r := setup(t)
	r.withMember(theMember{-1003: "Not admin", -1009: "Only the member sees it"})

	// The guardian is no admin of -1003, but the ممبر covers it.
	r.ok(ownerU, "POST", "/api/locks", map[string]any{"ref": "@notadmin"})
	// The guardian cannot even see -1009; the ممبر lists it, so its id is enough.
	// The guardian cannot invite there and the chat has no public address: it
	// takes the admin's own link.
	if code, e := r.status(ownerU, "POST", "/api/locks", map[string]any{"ref": "-1009"}); code != 400 || e != "no_invite_right" {
		t.Fatal(code, e)
	}
	got := r.ok(ownerU, "POST", "/api/locks", map[string]any{"ref": "-1009", "url": "https://t.me/+member1009"})["lock"].(map[string]any)
	if got["chat_id"].(float64) != -1009 || got["title"] != "Only the member sees it" {
		t.Fatal(got)
	}
}

func TestALockOnAChatNobodyCanCheckIsRefused(t *testing.T) {
	r := setup(t)
	r.withMember(theMember{-900: "Some other channel"})
	for ref, want := range map[string]string{"@notadmin": "not_admin", "-4004": "no_chat"} {
		if code, e := r.status(ownerU, "POST", "/api/locks", map[string]any{"ref": ref}); code != 400 || e != want {
			t.Errorf("%s: %d %s, want %s", ref, code, e, want)
		}
	}
	if items := r.ok(ownerU, "GET", "/api/locks", nil)["items"].([]any); len(items) != 0 {
		t.Fatalf("a refused lock was saved: %v", items)
	}
}

func TestASavedLockStaysOkWhileTheBotOrTheMemberCanCheckIt(t *testing.T) {
	r := setup(t)
	r.withMember(theMember{-1003: "Not admin"})
	lock := r.ok(ownerU, "POST", "/api/locks", map[string]any{"ref": "@notadmin"})["lock"].(map[string]any)
	id := "/api/locks/" + strconv.FormatInt(int64(lock["id"].(float64)), 10) + "/check"
	if c := r.ok(ownerU, "POST", id, nil); c["ok"] != true {
		t.Fatal(c)
	}
	r.withMember(theMember{}) // the ممبر is disconnected
	if c := r.ok(ownerU, "POST", id, nil); c["ok"] != false || c["result"] != "not_admin" {
		t.Fatal("the live check reports what is true now", c)
	}
}

func TestTheMemberChannelsAndThePairingRoutesHaveTheirOwnPermissions(t *testing.T) {
	r := setup(t)
	r.withMember(theMember{-900: "News"})
	r.ok(ownerU, "PUT", "/api/admins/7", map[string]any{"perms": map[string]bool{"locks": true}}) // may pick channels, may not pair

	list := r.ok(ownerU, "GET", "/api/member/channels", nil)
	if list["enabled"] != true || len(list["channels"].([]any)) != 1 {
		t.Fatal(list)
	}
	r.ok(7, "GET", "/api/member/channels", nil)
	if code, _ := r.status(7, "GET", "/api/links", nil); code != 403 {
		t.Fatalf("pairing needs manage_targets: %d", code)
	}
	r.ok(ownerU, "GET", "/api/links", nil)
}
