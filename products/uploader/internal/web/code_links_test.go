package web

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/codelink"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// linkFake is the named links of one code, in memory.
type linkFake struct {
	*fakeStore
	links []codelink.Link
	only  bool
}

func (s *linkFake) CodeLinks(context.Context, code.ID) ([]codelink.Link, error) { return s.links, nil }
func (s *linkFake) LinkStats(context.Context, code.ID) (map[int64]codelink.Stats, error) {
	return map[int64]codelink.Stats{1: {Opened: 3, Received: 2, Downloads: 4, Taken: 2}}, nil
}
func (s *linkFake) CreateLink(_ context.Context, l codelink.Link) (codelink.Link, error) {
	l.ID, l.Payload, l.Active = int64(len(s.links)+1), "abcdefghijklmnop", true
	if err := l.Validate(); err != nil {
		return codelink.Link{}, store.ErrInvalid
	}
	s.links = append(s.links, l)
	return l, nil
}
func (s *linkFake) PatchLink(_ context.Context, c code.ID, id int64, p store.LinkPatch) (codelink.Link, error) {
	for i, l := range s.links {
		if l.ID != id || l.CodeID != c {
			continue
		}
		if p.Active != nil {
			l.Active = *p.Active
		}
		if p.ExpiresAt != nil {
			l.ExpiresAt = *p.ExpiresAt
		}
		if p.MaxPeople != nil {
			l.MaxPeople = *p.MaxPeople
		}
		s.links[i] = l
		return l, nil
	}
	return codelink.Link{}, store.ErrNotFound
}
func (s *linkFake) DeleteLink(context.Context, code.ID, int64) error { return store.ErrNotFound }
func (s *linkFake) NamedLinksOnly(context.Context, code.ID) (bool, error) {
	return s.only, nil
}
func (s *linkFake) SetNamedLinksOnly(_ context.Context, _ code.ID, only bool) error {
	s.only = only
	return nil
}

func linkHarness(t *testing.T) (*harness, *linkFake) {
	t.Helper()
	h := newHarness(t)
	lf := &linkFake{fakeStore: h.st}
	h2, err := New(Options{Store: lf, Sponsor: h.sp, Key: h.h.key, Instance: instance, Now: h.h.now, Messenger: h.tg})
	if err != nil {
		t.Fatal(err)
	}
	h.h = h2
	return h, lf
}

func TestTheLinksOfACodeAreMadeChangedAndListed(t *testing.T) {
	h, lf := linkHarness(t)
	var made codeLinkView
	expect(t, h.do(200, "POST", "/api/codes/abc/links", map[string]any{"name": "ch", "max_people": 2, "expires_at": "2026-10-01T00:00:00Z"}, &made), http.StatusCreated)
	if made.ExpiresAt == nil || made.MaxPeople != 2 || made.State != "ok" {
		t.Fatalf("%+v", made)
	}
	var got codeLinksView
	expect(t, h.do(200, "GET", "/api/codes/abc/links", nil, &got), http.StatusOK)
	if len(got.Links) != 1 || got.Links[0].State != "full" || got.Links[0].Received != 2 || got.NamedOnly {
		t.Fatalf("%+v", got)
	}
	path := "/api/codes/abc/links/" + strconv.FormatInt(made.ID, 10)
	var changed codeLinkView
	expect(t, h.do(200, "PATCH", path, map[string]any{"active": false, "expires_at": ""}, &changed), http.StatusOK)
	if changed.State != "off" || changed.ExpiresAt != nil || changed.MaxPeople != 2 {
		t.Fatalf("%+v", changed)
	}
	expect(t, h.do(200, "PUT", "/api/codes/abc/links/settings", map[string]any{"named_only": true}, nil), http.StatusOK)
	if !lf.only {
		t.Fatal("not saved")
	}
}

func TestLinkRoutesRefuseBadInputAndStrangers(t *testing.T) {
	h, lf := linkHarness(t)
	h.st.admins[300] = admin.Admin{TelegramID: 300, Perms: admin.Perms{ViewStats: true}}
	expect(t, h.do(300, "GET", "/api/codes/abc/links", nil, nil), http.StatusOK)
	expect(t, h.do(300, "POST", "/api/codes/abc/links", map[string]any{"name": "x"}, nil), http.StatusForbidden)
	expect(t, h.do(300, "PUT", "/api/codes/abc/links/settings", map[string]any{"named_only": true}, nil), http.StatusForbidden)
	expect(t, h.do(999, "GET", "/api/codes/abc/links", nil, nil), http.StatusForbidden)
	expect(t, h.do(200, "POST", "/api/codes/abc/links", map[string]any{"name": "x", "expires_at": "tomorrow"}, nil), http.StatusBadRequest)
	expect(t, h.do(200, "POST", "/api/codes/abc/links", map[string]any{}, nil), http.StatusBadRequest)
	expect(t, h.do(200, "POST", "/api/codes/nothere/links", map[string]any{"name": "x"}, nil), http.StatusNotFound)
	expect(t, h.do(200, "PATCH", "/api/codes/abc/links/9", map[string]any{"active": false}, nil), http.StatusNotFound)
	expect(t, h.do(200, "DELETE", "/api/codes/abc/links/9", nil, nil), http.StatusNotFound)
	if len(lf.links) != 0 || lf.only {
		t.Fatal("a refused request changed something")
	}
}

// inviteTG is a chatTG that can make links and has a settable invite right.
type inviteTG struct {
	*chatTG
	canInvite bool
}

func (c *inviteTG) GetChatMember(ctx context.Context, chat, who int64) (tg.ChatMember, error) {
	m, err := c.chatTG.GetChatMember(ctx, chat, who)
	m.CanInviteUsers = c.canInvite
	return m, err
}
func (c *inviteTG) CreateChatInviteLink(context.Context, int64, tg.InviteLinkOpts) (tg.ChatInviteLink, error) {
	return tg.ChatInviteLink{InviteLink: "https://t.me/+request"}, nil
}

func TestTheRequestSwitchIsSavedOnlyWhereTheBotWillHearRequests(t *testing.T) {
	h := newHarness(t)
	sl := newStoreWithLocks(h.st)
	api := &inviteTG{chatTG: &chatTG{fakeTG: h.tg, admin: map[int64]bool{-100: true, -200: true}}}
	h2, err := New(Options{Store: sl, Sponsor: h.sp, Key: h.h.key, Instance: instance, Now: h.h.now, Messenger: api})
	if err != nil {
		t.Fatal(err)
	}
	h.h = h2
	var private, public libLockView
	expect(t, h.do(100, "POST", "/api/locks", addLockIn{Kind: "chat", Ref: "-200"}, &private), http.StatusCreated)
	expect(t, h.do(100, "POST", "/api/locks", addLockIn{Kind: "chat", Ref: "@mychannel"}, &public), http.StatusCreated)
	on := map[string]any{"join_request": true}
	path := "/api/locks/" + itoa64(private.ID)

	expect(t, h.do(100, "PATCH", path, on, nil), http.StatusUnprocessableEntity) // no invite right
	expect(t, h.do(100, "PATCH", "/api/locks/"+itoa64(public.ID), on, nil), http.StatusUnprocessableEntity)
	if sl.locks[private.ID].JoinRequest || sl.locks[public.ID].JoinRequest {
		t.Fatal("a refused switch was saved")
	}
	api.canInvite = true
	expect(t, h.do(100, "PATCH", path, on, nil), http.StatusOK)
	if got := sl.locks[private.ID]; !got.JoinRequest || got.RequestURL != "https://t.me/+request" {
		t.Fatalf("%+v", got)
	}
}
