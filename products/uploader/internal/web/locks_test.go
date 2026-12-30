package web

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// storeWithLocks adds an in-memory lock library to the shared fake store.
type storeWithLocks struct {
	*fakeStore
	locks map[int64]forcejoin.Lock
	next  int64
	joins map[int64]int
}

func newStoreWithLocks(f *fakeStore) *storeWithLocks {
	return &storeWithLocks{fakeStore: f, locks: map[int64]forcejoin.Lock{}, joins: map[int64]int{}}
}

func (s *storeWithLocks) LockLibrary(context.Context) ([]forcejoin.Lock, error) {
	var out []forcejoin.Lock
	for id := int64(1); id <= s.next; id++ {
		if l, ok := s.locks[id]; ok {
			out = append(out, l)
		}
	}
	return out, nil
}
func (s *storeWithLocks) Lock(_ context.Context, id int64) (forcejoin.Lock, error) {
	l, ok := s.locks[id]
	if !ok {
		return forcejoin.Lock{}, store.ErrNotFound
	}
	return l, nil
}
func (s *storeWithLocks) UpsertLock(_ context.Context, l forcejoin.Lock) (forcejoin.Lock, error) {
	if err := l.Validate(); err != nil {
		return forcejoin.Lock{}, err2invalid(err)
	}
	for id, have := range s.locks {
		if l.Kind == forcejoin.KindChat && have.ChatID == l.ChatID {
			l.ID, l.Active = id, true
			s.locks[id] = l
			return l, nil
		}
	}
	s.next++
	l.ID, l.Active = s.next, true
	s.locks[l.ID] = l
	return l, nil
}
func err2invalid(err error) error { return &invalidErr{err.Error()} }

type invalidErr struct{ msg string }

func (e *invalidErr) Error() string { return e.msg + ": invalid" }
func (e *invalidErr) Unwrap() error { return store.ErrInvalid }

func (s *storeWithLocks) PatchLock(_ context.Context, id int64, p store.LockPatch) (forcejoin.Lock, error) {
	l, ok := s.locks[id]
	if !ok {
		return forcejoin.Lock{}, store.ErrNotFound
	}
	if p.Mode != nil {
		l.Mode = *p.Mode
	}
	if p.Title != nil {
		l.Title = *p.Title
	}
	if p.URL != nil {
		l.URL = *p.URL
	}
	if p.MemberCap != nil {
		l.MemberCap = *p.MemberCap
	}
	if p.JoinRequest != nil {
		l.JoinRequest = *p.JoinRequest
	}
	if p.RequestURL != nil {
		l.RequestURL = *p.RequestURL
	}
	if p.ResetProgress {
		s.joins[id] = 0
	}
	if p.Active != nil {
		if *p.Active && l.MemberCap > 0 && s.joins[id] >= l.MemberCap {
			return forcejoin.Lock{}, store.ErrLockCapReached
		}
		l.Active = *p.Active
	}
	if err := l.Validate(); err != nil {
		return forcejoin.Lock{}, err2invalid(err)
	}
	s.locks[id] = l
	return l, nil
}
func (s *storeWithLocks) DeleteLock(_ context.Context, id int64) error {
	if _, ok := s.locks[id]; !ok {
		return store.ErrNotFound
	}
	delete(s.locks, id)
	return nil
}
func (s *storeWithLocks) LockJoins(context.Context) (map[int64]int, error) { return s.joins, nil }
func (s *storeWithLocks) UsageCounts(_ context.Context, chats []int64) (map[int64]int, error) {
	out := map[int64]int{}
	for _, c := range chats {
		for _, cd := range s.codes {
			for _, have := range cd.Gates.RequireMembership {
				if have == c {
					out[c]++
				}
			}
		}
	}
	return out, nil
}

// chatTG is a Messenger that can also resolve chats, like *tg.Client.
type chatTG struct {
	*fakeTG
	admin map[int64]bool
}

func (c *chatTG) GetChat(_ context.Context, ref string) (tg.Chat, error) {
	switch ref {
	case "@mychannel":
		return tg.Chat{ID: -100, Type: "channel", Title: "My Channel", Username: "mychannel"}, nil
	case "-200":
		return tg.Chat{ID: -200, Type: "supergroup", Title: "Group"}, nil
	case "@somebody":
		return tg.Chat{ID: 5, Type: "private"}, nil
	}
	return tg.Chat{}, &tg.APIError{Code: 400, Description: "Bad Request: chat not found"}
}
func (c *chatTG) GetChatMember(_ context.Context, chat, _ int64) (tg.ChatMember, error) {
	if c.admin[chat] {
		return tg.ChatMember{Status: "administrator"}, nil
	}
	return tg.ChatMember{Status: "left"}, nil
}
func (c *chatTG) GetMe(context.Context) (tg.User, error) { return tg.User{ID: 9000}, nil }

func locksHarness(t *testing.T) (*harness, *storeWithLocks) {
	t.Helper()
	h := newHarness(t)
	sl := newStoreWithLocks(h.st)
	h2, err := New(Options{Store: sl, Sponsor: h.sp, Key: h.h.key, Instance: instance, Now: h.h.now,
		Messenger: &chatTG{fakeTG: h.tg, admin: map[int64]bool{-100: true}}})
	if err != nil {
		t.Fatal(err)
	}
	h.h = h2
	return h, sl
}

func TestLockRoutesExistOnlyWithALibraryStore(t *testing.T) {
	h := newHarness(t) // plain fake: no library
	expect(t, h.do(100, "GET", "/api/locks", nil, nil), http.StatusNotFound)
}

func TestAddingAChatLockChecksTheBotIsAdmin(t *testing.T) {
	h, sl := locksHarness(t)
	var got libLockView
	w := h.do(100, "POST", "/api/locks", addLockIn{Kind: "chat", Ref: "@mychannel", MemberCap: 5}, &got)
	expect(t, w, http.StatusCreated)
	if got.ChatID != -100 || got.Title != "My Channel" || got.URL != "https://t.me/mychannel" || got.Mode != "mandatory" || got.MemberCap != 5 || !got.Active {
		t.Fatalf("%+v", got)
	}
	if len(sl.locks) != 1 {
		t.Fatal("not saved")
	}
	// Not admin there, unknown, private and malformed refs are refused and save nothing.
	for ref, want := range map[string]int{"-200": 422, "@nosuchchannel": 422, "@somebody": 422, "junk": 400} {
		expect(t, h.do(100, "POST", "/api/locks", addLockIn{Kind: "chat", Ref: ref}, nil), want)
	}
	if len(sl.locks) != 1 {
		t.Fatalf("a refused add saved: %d", len(sl.locks))
	}
	var chk checkedChat
	expect(t, h.do(100, "POST", "/api/locks/check", map[string]string{"ref": "@mychannel"}, &chk), http.StatusOK)
	if chk.ChatID != -100 || chk.Type != "channel" {
		t.Fatalf("%+v", chk)
	}
	if w := h.do(100, "POST", "/api/locks/check", map[string]string{"ref": "-200"}, nil); w.Code != 422 || !strings.Contains(w.Body.String(), "not an admin") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestLinkLocksAreOptionalOnlyAndNeedNoCheck(t *testing.T) {
	h, _ := locksHarness(t)
	var got libLockView
	expect(t, h.do(100, "POST", "/api/locks", addLockIn{Kind: "link", Title: "Site", URL: "https://example.com", Mode: "mandatory", MemberCap: 9}, &got), http.StatusCreated)
	if got.Kind != "link" || got.Mode != "optional" || got.MemberCap != 0 {
		t.Fatalf("a link is optional and uncapped: %+v", got)
	}
	expect(t, h.do(100, "POST", "/api/locks", addLockIn{Kind: "link", URL: "javascript:alert(1)"}, nil), http.StatusBadRequest)
	expect(t, h.do(100, "POST", "/api/locks", addLockIn{Kind: "link"}, nil), http.StatusBadRequest)
	expect(t, h.do(100, "POST", "/api/locks", addLockIn{Kind: "bot"}, nil), http.StatusBadRequest)
}

func TestListShowsUsageProgressAndTheLeaveNoticeSetting(t *testing.T) {
	h, sl := locksHarness(t)
	var l libLockView
	expect(t, h.do(100, "POST", "/api/locks", addLockIn{Kind: "chat", Ref: "@mychannel", MemberCap: 10}, &l), http.StatusCreated)
	sl.joins[l.ID] = 4
	sl.lockStats = map[int64]store.LockStats{-100: {Sent: 9, Joined: 6, Inside: 5}}

	var lib libraryView
	expect(t, h.do(100, "GET", "/api/locks", nil, &lib), http.StatusOK)
	if len(lib.Locks) != 1 || lib.Locks[0].Joins != 4 || lib.Locks[0].Progress != 0.4 || lib.Locks[0].Stats == nil ||
		lib.Locks[0].Stats.Sent != 9 || lib.Locks[0].Stats.Left != 1 || !lib.LeaveNotice || !lib.CanCheck {
		t.Fatalf("%+v", lib)
	}
	expect(t, h.do(100, "PUT", "/api/locks/settings", map[string]bool{"leave_notice": false}, nil), http.StatusOK)
	expect(t, h.do(100, "GET", "/api/locks", nil, &lib), http.StatusOK)
	if lib.LeaveNotice {
		t.Fatal("leave notice should be off")
	}
}

func TestPatchingAndDeletingALock(t *testing.T) {
	h, sl := locksHarness(t)
	var l libLockView
	expect(t, h.do(100, "POST", "/api/locks", addLockIn{Kind: "chat", Ref: "@mychannel", MemberCap: 3}, &l), http.StatusCreated)
	path := "/api/locks/" + itoa64(l.ID)

	opt, ttl, off := "optional", "New title", false
	var got libLockView
	expect(t, h.do(100, "PATCH", path, patchLockIn{Mode: &opt, Title: &ttl, Active: &off}, &got), http.StatusOK)
	if got.Mode != "optional" || got.Title != "New title" || got.Active {
		t.Fatalf("%+v", got)
	}
	bad := "sometimes"
	expect(t, h.do(100, "PATCH", path, patchLockIn{Mode: &bad}, nil), http.StatusBadRequest)
	badURL := "ftp://x"
	expect(t, h.do(100, "PATCH", path, patchLockIn{URL: &badURL}, nil), http.StatusBadRequest)
	expect(t, h.do(100, "PATCH", "/api/locks/9999", patchLockIn{Mode: &opt}, nil), http.StatusNotFound)

	// Switching on a lock whose cap is reached is a conflict, not a silent no-op.
	sl.joins[l.ID] = 3
	on := true
	expect(t, h.do(100, "PATCH", path, patchLockIn{Active: &on}, nil), http.StatusConflict)
	expect(t, h.do(100, "PATCH", path, patchLockIn{Active: &on, ResetProgress: true}, nil), http.StatusOK)

	expect(t, h.do(100, "DELETE", path, nil, nil), http.StatusOK)
	expect(t, h.do(100, "DELETE", path, nil, nil), http.StatusNotFound)
	expect(t, h.do(100, "DELETE", "/api/locks/abc", nil, nil), http.StatusBadRequest)
}

func TestLockPermissions(t *testing.T) {
	h, _ := locksHarness(t)
	// 200 holds codes and stats, not settings: may look, not change.
	expect(t, h.do(200, "GET", "/api/locks", nil, nil), http.StatusOK)
	expect(t, h.do(200, "POST", "/api/locks", addLockIn{Kind: "link", URL: "https://x.y"}, nil), http.StatusForbidden)
	expect(t, h.do(200, "POST", "/api/locks/check", map[string]string{"ref": "@mychannel"}, nil), http.StatusForbidden)
	expect(t, h.do(200, "PATCH", "/api/locks/1", patchLockIn{}, nil), http.StatusForbidden)
	expect(t, h.do(200, "DELETE", "/api/locks/1", nil, nil), http.StatusForbidden)
	expect(t, h.do(200, "PUT", "/api/locks/settings", map[string]bool{"leave_notice": true}, nil), http.StatusForbidden)
	// Nobody without a hub token.
	expect(t, h.do(0, "GET", "/api/locks", nil, nil), http.StatusForbidden)
}

func TestWithoutTelegramAChatLockIsRefusedRatherThanSavedUnchecked(t *testing.T) {
	h, sl := locksHarness(t)
	h2, err := New(Options{Store: sl, Sponsor: h.sp, Key: h.h.key, Instance: instance, Now: h.h.now, Messenger: h.tg})
	if err != nil {
		t.Fatal(err)
	}
	h.h = h2
	expect(t, h.do(100, "POST", "/api/locks", addLockIn{Kind: "chat", Ref: "@mychannel"}, nil), http.StatusServiceUnavailable)
	var lib libraryView
	expect(t, h.do(100, "GET", "/api/locks", nil, &lib), http.StatusOK)
	if lib.CanCheck {
		t.Fatal("can_check should be false")
	}
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }
