package web

import (
	"context"
	"net/http"
	"testing"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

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

// memberHarness is locksHarness with the member bot and its pairing routes wired.
func memberHarness(t *testing.T, covered theMember) (*harness, *storeWithLocks, *memberlinktest.MemStore) {
	t.Helper()
	h := newHarness(t)
	sl := newStoreWithLocks(h.st)
	links := memberlinktest.NewMemStore()
	h2, err := New(Options{Store: sl, Sponsor: h.sp, Key: h.h.key, Instance: instance, Now: h.h.now,
		Messenger: &chatTG{fakeTG: h.tg, admin: map[int64]bool{-100: true}},
		Ext: map[string]any{
			ExtMemberBot:   covered,
			ExtMemberLinks: MemberLinks{Store: links, Self: link.Self{Address: link.AddressOf("up"), Product: "uploader"}},
		}})
	if err != nil {
		t.Fatal(err)
	}
	h.h = h2
	return h, sl, links
}

func TestTheMemberChannelsAreListedForTheLockPicker(t *testing.T) {
	h, _, _ := memberHarness(t, theMember{-900: "News"})
	var got memberlink.Listing
	expect(t, h.do(100, "GET", "/api/member/channels", nil, &got), http.StatusOK)
	if !got.Enabled || len(got.Channels) != 1 || got.Channels[0].Title != "News" || got.Channels[0].Member != "member_bot" {
		t.Fatalf("%+v", got)
	}
	expect(t, h.do(300, "GET", "/api/member/channels", nil, nil), http.StatusForbidden) // not an admin of this bot
}

func TestPairingRoutesNeedThePermissionToChangeSettings(t *testing.T) {
	h, _, _ := memberHarness(t, theMember{})
	expect(t, h.do(100, "GET", "/api/links", nil, nil), http.StatusOK)
	expect(t, h.do(200, "GET", "/api/links", nil, nil), http.StatusForbidden) // codes and stats only
}

func TestACodeCannotGetALockOnAChatNobodyCanCheck(t *testing.T) {
	h, _, _ := memberHarness(t, theMember{-900: "News"})
	put := func(chats ...int64) int {
		locks := []lockView{}
		for _, c := range chats {
			locks = append(locks, lockView{ChatID: c})
		}
		return h.do(100, "PUT", "/api/codes/abc", codeUpdate{Title: "First", Enabled: true, Locks: locks}, nil).Code
	}
	if got := put(-777); got != http.StatusUnprocessableEntity {
		t.Fatalf("a chat nobody covers: %d", got)
	}
	if got := put(-900); got != http.StatusOK {
		t.Fatalf("a chat the ممبر covers: %d", got)
	}
	// The ممبر now covers nothing; the lock already saved is not re-judged.
	h2, _, _ := memberHarness(t, theMember{})
	h2.st.codes["abc"] = h.st.codes["abc"]
	if got := h2.do(100, "PUT", "/api/codes/abc", codeUpdate{Title: "Renamed", Enabled: true, Locks: []lockView{{ChatID: -900}}}, nil).Code; got != http.StatusOK {
		t.Fatalf("a saved lock must keep saving: %d", got)
	}
}

func TestTheLockLibraryAcceptsAChatOnlyTheMemberCovers(t *testing.T) {
	h, sl, _ := memberHarness(t, theMember{-200: "Group"}) // chatTG: the bot is no admin of -200
	var got libLockView
	expect(t, h.do(100, "POST", "/api/locks", addLockIn{Kind: "chat", Ref: "-200"}, &got), http.StatusCreated)
	if got.ChatID != -200 || len(sl.locks) != 1 {
		t.Fatalf("%+v", got)
	}
}
