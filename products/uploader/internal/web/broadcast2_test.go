package web

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net/http"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// v2Store is the fake store with the broadcast v2 methods.
type v2Store struct {
	*fakeStore
	deleteRequests []int64
}

func (s *v2Store) CreateBroadcast(_ context.Context, b store.Broadcast) (store.Broadcast, error) {
	if b.Status == "" {
		b.Status = store.BroadcastQueued
	}
	if b.Kind == store.KindText && b.Text == "" {
		return store.Broadcast{}, store.ErrInvalid
	}
	b.ID = int64(len(s.broadcasts) + 1)
	if b.Kind == store.KindCode {
		b.CodeSlug = "abc"
	}
	s.broadcasts = append(s.broadcasts, b)
	return b, nil
}

func (s *v2Store) Broadcast(_ context.Context, id int64) (store.Broadcast, error) {
	for _, b := range s.broadcasts {
		if b.ID == id {
			return b, nil
		}
	}
	return store.Broadcast{}, store.ErrNotFound
}

func (s *v2Store) ConfirmBroadcast(_ context.Context, id int64) (store.Broadcast, error) {
	for i, b := range s.broadcasts {
		if b.ID == id && b.Status == store.BroadcastReady {
			s.broadcasts[i].Status = store.BroadcastQueued
			return s.broadcasts[i], nil
		}
	}
	return store.Broadcast{}, store.ErrNotFound
}

func (s *v2Store) RequestBroadcastDelete(_ context.Context, id int64) (int, error) {
	for i, b := range s.broadcasts {
		if b.ID == id && !b.Draft() {
			s.broadcasts[i].DeleteRequestedAt = time.Now()
			s.deleteRequests = append(s.deleteRequests, id)
			return 1, nil
		}
	}
	return 0, store.ErrNotFound
}

func newV2Harness(t *testing.T) (*harness, *v2Store) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	fs := newFakeStore()
	st := &v2Store{fakeStore: fs}
	now := time.Date(2026, 9, 21, 12, 0, 0, 0, time.UTC)
	hs := &harness{t: t, st: fs, sp: &fakeSponsor{}, key: priv, now: now, owner: 100, tg: &fakeTG{}}
	h, err := New(Options{Store: st, Sponsor: hs.sp, Key: pub, Instance: instance, TokenFingerprint: "fp-current-token",
		Messenger: hs.tg, Status: status.New(nil, "test", func() time.Time { return hs.now }), Now: func() time.Time { return hs.now }})
	if err != nil {
		t.Fatal(err)
	}
	hs.h = h
	fs.admins[100] = admin.Admin{TelegramID: 100, IsOwner: true, Perms: admin.All()}
	fs.admins[200] = admin.Admin{TelegramID: 200, Perms: admin.Perms{ManageCodes: true, ViewStats: true}}
	c, _ := code.New("id-abc", "abc", "First", 100, now)
	c.Items = []code.Item{{Position: 0, Kind: "document", FileID: "f", FileUniqueID: "u", TokenFingerprint: "fp-current-token"}}
	fs.codes["abc"] = c
	locked, _ := code.New("id-sec", "sec", "Locked", 100, now)
	locked.Items = c.Items
	locked.Gates.PasswordHash = []byte("hash")
	fs.codes["sec"] = locked
	return hs, st
}

func TestBroadcastV2Routes(t *testing.T) {
	h, st := newV2Harness(t)

	// A code broadcast: allowed for a free code, refused for a gated one.
	var b broadcastView
	expect(t, h.do(100, "POST", "/api/broadcasts", broadcastCreate{Kind: "code", Code: "abc", Pin: true, AutoDeleteMinutes: 5}, &b), http.StatusCreated)
	if b.Kind != "code" || !b.Pin || b.AutoDeleteMinutes != 5 || b.CodeSlug != "abc" || b.Status != "queued" {
		t.Fatalf("code broadcast: %+v", b)
	}
	expect(t, h.do(100, "POST", "/api/broadcasts", broadcastCreate{Kind: "code", Code: "sec"}, nil), http.StatusConflict)
	expect(t, h.do(100, "POST", "/api/broadcasts", broadcastCreate{Kind: "code", Code: "nope"}, nil), http.StatusNotFound)
	expect(t, h.do(100, "POST", "/api/broadcasts", broadcastCreate{Kind: "code"}, nil), http.StatusBadRequest)
	expect(t, h.do(100, "POST", "/api/broadcasts", broadcastCreate{Kind: "copy", Text: "x"}, nil), http.StatusBadRequest)
	expect(t, h.do(100, "POST", "/api/broadcasts", broadcastCreate{Kind: "album", Text: "x"}, nil), http.StatusBadRequest)
	expect(t, h.do(200, "POST", "/api/broadcasts", broadcastCreate{Kind: "code", Code: "abc"}, nil), http.StatusForbidden)

	// A draft for copy/forward; only those kinds, only with permission.
	var d broadcastView
	expect(t, h.do(100, "POST", "/api/broadcasts/draft", draftCreate{Kind: "copy", Pin: true}, &d), http.StatusCreated)
	if d.Kind != "copy" || d.Status != "awaiting" || !d.Pin {
		t.Fatalf("draft: %+v", d)
	}
	expect(t, h.do(100, "POST", "/api/broadcasts/draft", draftCreate{Kind: "text"}, nil), http.StatusBadRequest)
	expect(t, h.do(200, "POST", "/api/broadcasts/draft", draftCreate{Kind: "copy"}, nil), http.StatusForbidden)

	// Confirming a draft that has no message yet is refused; once the bot has
	// it (ready) it is queued.
	expect(t, h.do(100, "POST", "/api/broadcasts/2/confirm", nil, nil), http.StatusConflict)
	st.broadcasts[1].Status = store.BroadcastReady
	expect(t, h.do(100, "POST", "/api/broadcasts/2/confirm", nil, &d), http.StatusOK)
	if d.Status != "queued" {
		t.Fatalf("confirmed: %+v", d)
	}
	expect(t, h.do(200, "POST", "/api/broadcasts/2/confirm", nil, nil), http.StatusForbidden)

	// One broadcast, live.
	expect(t, h.do(200, "GET", "/api/broadcasts/1", nil, &b), http.StatusOK)
	expect(t, h.do(200, "GET", "/api/broadcasts/99", nil, nil), http.StatusNotFound)

	// Delete-now.
	expect(t, h.do(200, "POST", "/api/broadcasts/1/delete-messages", nil, nil), http.StatusForbidden)
	expect(t, h.do(100, "POST", "/api/broadcasts/1/delete-messages", nil, &b), http.StatusOK)
	if b.DeleteRequestedAt == nil || len(st.deleteRequests) != 1 {
		t.Fatalf("delete-now: %+v", b)
	}
	expect(t, h.do(100, "POST", "/api/broadcasts/99/delete-messages", nil, nil), http.StatusConflict)

	// The picker marks what cannot be broadcast.
	var codes []broadcastCodeView
	expect(t, h.do(100, "GET", "/api/broadcasts/codes", nil, &codes), http.StatusOK)
	byslug := map[string]string{}
	for _, c := range codes {
		byslug[c.Slug] = c.Blocker
	}
	if len(codes) != 2 || byslug["abc"] != "" || byslug["sec"] != "password" {
		t.Fatalf("picker: %+v", codes)
	}
	expect(t, h.do(100, "GET", "/api/broadcasts/codes?q=fir", nil, &codes), http.StatusOK)
	if len(codes) != 1 || codes[0].Slug != "abc" {
		t.Fatalf("picker search: %+v", codes)
	}
	expect(t, h.do(200, "GET", "/api/broadcasts/codes", nil, nil), http.StatusForbidden)
}
