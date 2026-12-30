package web

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/backup"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/sponsor"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// ── fakes ──────────────────────────────────────────────────────────────────

type fakeStore struct {
	lockStats  map[int64]store.LockStats
	codes      map[code.Slug]code.Code
	admins     map[int64]admin.Admin
	settings   map[string]string
	users      []store.User
	broadcasts []store.Broadcast

	// Lane G (backup_test.go): the storage channel and backup/restore
	// history. Everything else backup.go needs (stats, unarchived items,
	// the export itself) is computed from the fields above.
	storageChat   int64
	missingCopies int
	activeLocks   []forcejoin.Lock
	backupRuns    []store.BackupRun
	restoreRuns   []store.RestoreRun
}

func newFakeStore() *fakeStore {
	return &fakeStore{codes: map[code.Slug]code.Code{}, admins: map[int64]admin.Admin{}, settings: map[string]string{}}
}

func (f *fakeStore) UserStats(context.Context) (store.UserStats, error) {
	var s store.UserStats
	for _, u := range f.users {
		s.Total++
		if u.Blocked() {
			s.Blocked++
		}
	}
	return s, nil
}
func (f *fakeStore) Users(_ context.Context, q string, filter store.UserFilter, limit, offset int) ([]store.User, int, error) {
	var all []store.User
	for _, u := range f.users {
		if (q == "" || strings.HasPrefix(fmt.Sprint(u.TelegramID), q)) &&
			(filter == store.UsersAll || (filter == store.UsersBanned && u.Banned()) || (filter == store.UsersBlocked && u.Blocked())) {
			all = append(all, u)
		}
	}
	total := len(all)
	if offset > len(all) {
		offset = len(all)
	}
	all = all[offset:]
	if len(all) > limit {
		all = all[:limit]
	}
	return all, total, nil
}
func (f *fakeStore) User(_ context.Context, id int64) (store.User, error) {
	for _, u := range f.users {
		if u.TelegramID == id {
			return u, nil
		}
	}
	return store.User{}, store.ErrNotFound
}
func (f *fakeStore) BanUser(_ context.Context, id, by int64, reason string) error {
	if _, ok := f.admins[id]; ok {
		return fmt.Errorf("this person is an admin: %w", store.ErrInvalid)
	}
	for i, u := range f.users {
		if u.TelegramID == id {
			f.users[i].BannedAt, f.users[i].BannedBy, f.users[i].BanReason = time.Now(), by, reason
			return nil
		}
	}
	f.users = append(f.users, store.User{TelegramID: id, BannedAt: time.Now(), BannedBy: by, BanReason: reason})
	return nil
}
func (f *fakeStore) UnbanUser(_ context.Context, id int64) error {
	for i, u := range f.users {
		if u.TelegramID == id && u.Banned() {
			f.users[i].BannedAt, f.users[i].BannedBy, f.users[i].BanReason = time.Time{}, 0, ""
			return nil
		}
	}
	return store.ErrNotFound
}
func (f *fakeStore) MarkBlocked(_ context.Context, id int64) error {
	for i, u := range f.users {
		if u.TelegramID == id {
			f.users[i].BlockedAt = time.Now()
		}
	}
	return nil
}
func (f *fakeStore) PendingCounts(context.Context) (store.PendingCounts, error) {
	n := 0
	for _, b := range f.broadcasts {
		if b.Open() {
			n++
		}
	}
	return store.PendingCounts{AutoDeletes: 2, OpenBroadcasts: n}, nil
}
func (f *fakeStore) DeliveryStats(context.Context) (store.DeliveryStats, error) {
	return store.DeliveryStats{Today: 1, D7: 2, D30: 3, Total: 4}, nil
}
func (f *fakeStore) DeliveriesByDay(_ context.Context, days int) ([]store.DayCount, error) {
	out := make([]store.DayCount, days)
	for i := range out {
		out[i] = store.DayCount{Day: time.Date(2026, 9, 1+i, 0, 0, 0, 0, time.UTC), Count: i}
	}
	return out, nil
}
func (f *fakeStore) TopCodes(context.Context, int, int) ([]store.CodeCount, error) {
	return []store.CodeCount{{Slug: "abc", Title: "First", Count: 4}}, nil
}
func (f *fakeStore) CodeStats(context.Context) (store.CodeStats, error) {
	return store.CodeStats{Total: len(f.codes), Enabled: len(f.codes)}, nil
}
func (f *fakeStore) Broadcasts(context.Context, int) ([]store.Broadcast, error) {
	out := make([]store.Broadcast, len(f.broadcasts))
	copy(out, f.broadcasts)
	return out, nil
}
func (f *fakeStore) CreateBroadcast(_ context.Context, b store.Broadcast) (store.Broadcast, error) {
	if b.Text == "" || (b.ButtonTitle == "") != (b.ButtonURL == "") {
		return store.Broadcast{}, fmt.Errorf("a button needs both a title and a link: %w", store.ErrInvalid)
	}
	b.ID = int64(len(f.broadcasts) + 1)
	b.Status = store.BroadcastQueued
	f.broadcasts = append(f.broadcasts, b)
	return b, nil
}
func (f *fakeStore) CancelBroadcast(_ context.Context, id int64) error {
	for i, b := range f.broadcasts {
		if b.ID == id && b.Open() {
			f.broadcasts[i].Status = store.BroadcastCancelled
			return nil
		}
	}
	return store.ErrNotFound
}

func (f *fakeStore) Codes(_ context.Context, _ int) ([]code.Code, error) {
	var out []code.Code
	for _, c := range f.codes {
		out = append(out, c)
	}
	return out, nil
}
func (f *fakeStore) CodeBySlug(_ context.Context, s code.Slug) (code.Code, error) {
	c, ok := f.codes[s]
	if !ok {
		return code.Code{}, store.ErrNotFound
	}
	return c, nil
}
func (f *fakeStore) SaveCode(_ context.Context, c code.Code) error { f.codes[c.Slug] = c; return nil }
func (f *fakeStore) DeleteCode(_ context.Context, id code.ID) error {
	for s, c := range f.codes {
		if c.ID == id {
			delete(f.codes, s)
			return nil
		}
	}
	return store.ErrNotFound
}
func (f *fakeStore) Admin(_ context.Context, id int64) (admin.Admin, error) {
	a, ok := f.admins[id]
	if !ok {
		return admin.Admin{}, store.ErrNotFound
	}
	return a, nil
}
func (f *fakeStore) SaveAdmin(_ context.Context, a admin.Admin, _ int64) error {
	f.admins[a.TelegramID] = a
	return nil
}
func (f *fakeStore) RemoveAdmin(_ context.Context, id int64) error {
	a, ok := f.admins[id]
	if !ok || a.IsOwner {
		return store.ErrNotFound
	}
	delete(f.admins, id)
	return nil
}
func (f *fakeStore) Admins(_ context.Context) ([]admin.Admin, error) {
	var out []admin.Admin
	for _, a := range f.admins {
		out = append(out, a)
	}
	return out, nil
}
func (f *fakeStore) Setting(_ context.Context, k string) (string, error) { return f.settings[k], nil }
func (f *fakeStore) LockStatsFor(_ context.Context, chats []int64) (map[int64]store.LockStats, error) {
	out := map[int64]store.LockStats{}
	for _, c := range chats {
		out[c] = f.lockStats[c]
	}
	return out, nil
}
func (f *fakeStore) SetSetting(_ context.Context, k, v string) error { f.settings[k] = v; return nil }

type fakeSponsor struct {
	offered int
	seats   []sponsor.PlatformSlot
	free    bool
}

func (f *fakeSponsor) Platform() []sponsor.PlatformSlot { return f.seats }
func (f *fakeSponsor) Free() bool                       { return f.free }

func (s *fakeSponsor) Offered() int { return s.offered }
func (s *fakeSponsor) SetOffered(n int) error {
	if n < 0 || n > 10 {
		return fmt.Errorf("sponsor: offered slots must be between 0 and 10")
	}
	s.offered = n
	return nil
}
func (s *fakeSponsor) Sold() []sponsor.Slot { return nil }

// ── harness ────────────────────────────────────────────────────────────────

const instance = "inst-1"

type harness struct {
	t     *testing.T
	h     *Handler
	st    *fakeStore
	sp    *fakeSponsor
	tg    *fakeTG
	key   ed25519.PrivateKey
	now   time.Time
	owner int64
}

// fakeTG records direct messages; ids in blocked answer 403.
type fakeTG struct {
	sent    []int64
	blocked map[int64]bool
}

func (f *fakeTG) SendMessage(_ context.Context, chat int64, _ string, _ *tg.InlineKeyboardMarkup) (tg.Message, error) {
	if f.blocked[chat] {
		return tg.Message{}, &tg.APIError{Code: 403, Description: "Forbidden: bot was blocked by the user"}
	}
	f.sent = append(f.sent, chat)
	return tg.Message{MessageID: 1}, nil
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	st := newFakeStore()
	sp := &fakeSponsor{}
	now := time.Date(2026, 9, 21, 12, 0, 0, 0, time.UTC)
	hs := &harness{t: t, st: st, sp: sp, key: priv, now: now, owner: 100, tg: &fakeTG{}}
	h, err := New(Options{Store: st, Sponsor: sp, Key: pub, Instance: instance, TokenFingerprint: "fp-current-token",
		Messenger: hs.tg, Status: status.New(nil, "test", func() time.Time { return hs.now }),
		Deps: []Dependency{{Name: "postgres", Check: func(context.Context) error { return nil }}, {Name: "nats", Check: func(context.Context) error { return errors.New("down") }}},
		Now:  func() time.Time { return hs.now }})
	if err != nil {
		t.Fatal(err)
	}
	hs.h = h
	st.admins[100] = admin.Admin{TelegramID: 100, IsOwner: true, Perms: admin.All()}
	st.admins[200] = admin.Admin{TelegramID: 200, Perms: admin.Perms{ManageCodes: true, ViewStats: true}}
	c, _ := code.New("id-abc", "abc", "First", 100, now)
	c.Items = []code.Item{{Position: 0, Kind: "document", FileID: "f", FileUniqueID: "u", TokenFingerprint: "fp-current-token"}}
	st.codes["abc"] = c
	return hs
}

func (h *harness) token(user int64) string {
	tok, err := panelv1.Sign(h.key, panelv1.Identity{Instance: instance, TelegramID: user, IssuedAt: h.now, ExpiresAt: h.now.Add(panelv1.TokenTTL)})
	if err != nil {
		h.t.Fatal(err)
	}
	return tok
}

// do sends a request as user (0 = no token) and decodes a JSON reply into out.
func (h *harness) do(user int64, method, path string, body any, out any) *httptest.ResponseRecorder {
	h.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	r := httptest.NewRequest(method, path, &buf)
	if user != 0 {
		r.Header.Set(panelv1.HeaderIdentity, h.token(user))
	}
	w := httptest.NewRecorder()
	h.h.ServeHTTP(w, r)
	if out != nil && w.Code < 300 && w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			h.t.Fatalf("%s %s: bad json %q: %v", method, path, w.Body.String(), err)
		}
	}
	return w
}

func expect(t *testing.T, w *httptest.ResponseRecorder, code int) {
	t.Helper()
	if w.Code != code {
		t.Fatalf("status %d, want %d: %s", w.Code, code, w.Body.String())
	}
}

// ── tests ──────────────────────────────────────────────────────────────────

func TestRefusesWithoutHubToken(t *testing.T) {
	h := newHarness(t)
	expect(t, h.do(0, "GET", "/api/me", nil, nil), http.StatusForbidden)
	expect(t, h.do(0, "GET", "/", nil, nil), http.StatusForbidden)

	// A token for another instance is a token for nobody here.
	other, err := panelv1.Sign(h.key, panelv1.Identity{Instance: "other", TelegramID: 100, IssuedAt: h.now, ExpiresAt: h.now.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/api/me", nil)
	r.Header.Set(panelv1.HeaderIdentity, other)
	w := httptest.NewRecorder()
	h.h.ServeHTTP(w, r)
	expect(t, w, http.StatusForbidden)
}

func TestNonAdminIsRefusedEvenWithValidToken(t *testing.T) {
	h := newHarness(t)
	w := h.do(999, "GET", "/api/me", nil, nil)
	expect(t, w, http.StatusForbidden)
	if !strings.Contains(w.Body.String(), "not an admin") {
		t.Fatalf("body: %s", w.Body.String())
	}
}

func TestNilKeyRefusesEverything(t *testing.T) {
	h := newHarness(t)
	noKey, err := New(Options{Store: h.st, Sponsor: h.sp, Key: nil, Instance: instance, TokenFingerprint: "fp"})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/api/me", nil)
	r.Header.Set(panelv1.HeaderIdentity, h.token(100))
	w := httptest.NewRecorder()
	noKey.ServeHTTP(w, r)
	expect(t, w, http.StatusForbidden)
}

func TestServesTheApp(t *testing.T) {
	h := newHarness(t)
	w := h.do(100, "GET", "/", nil, nil)
	expect(t, w, http.StatusOK)
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("content-type %q", ct)
	}
	if !strings.Contains(w.Body.String(), `<div id="root">`) {
		t.Fatalf("not the app: %s", w.Body.String())
	}
	if w.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("index must refuse framing")
	}

	// Assets are referenced relatively, so the app works under any prefix.
	if strings.Contains(w.Body.String(), `src="/assets`) {
		t.Fatal("index references assets by absolute path; the hub's prefix would break it")
	}

	// ETag revalidation.
	w = h.do(100, "GET", "/assets/app.js", nil, nil)
	expect(t, w, http.StatusOK)
	etag := w.Header().Get("ETag")
	if etag == "" {
		t.Fatal("no etag")
	}
	r := httptest.NewRequest("GET", "/assets/app.js", nil)
	r.Header.Set(panelv1.HeaderIdentity, h.token(100))
	r.Header.Set("If-None-Match", etag)
	w2 := httptest.NewRecorder()
	h.h.ServeHTTP(w2, r)
	expect(t, w2, http.StatusNotModified)

	expect(t, h.do(100, "GET", "/no-such-file.js", nil, nil), http.StatusNotFound)
	expect(t, h.do(100, "GET", "/api/nope", nil, nil), http.StatusNotFound)
}

func TestMeReportsPermissions(t *testing.T) {
	h := newHarness(t)
	var me meView
	expect(t, h.do(200, "GET", "/api/me", nil, &me), http.StatusOK)
	if me.Instance != instance || me.TelegramID != 200 || me.Owner || !me.Perms.Codes || me.Perms.Admins {
		t.Fatalf("me: %+v", me)
	}
	expect(t, h.do(100, "GET", "/api/me", nil, &me), http.StatusOK)
	if !me.Owner || !me.Perms.Admins {
		t.Fatalf("owner: %+v", me)
	}
}

func TestCodeRoundTrip(t *testing.T) {
	h := newHarness(t)

	var list []codeView
	expect(t, h.do(100, "GET", "/api/codes", nil, &list), http.StatusOK)
	if len(list) != 1 || list[0].Slug != "abc" || list[0].Items != 1 || list[0].HasPassword {
		t.Fatalf("list: %+v", list)
	}

	exp := h.now.Add(48 * time.Hour)
	var got codeView
	w := h.do(100, "PUT", "/api/codes/abc", codeUpdate{
		Title: " Renamed ", Enabled: false, Limit: 3, AutoDeleteSeconds: testInt(15), ExpiresAt: &exp,
		Locks:    []lockView{{ChatID: -1001, Title: "Chan", URL: "https://t.me/+abc"}},
		Password: "hunter2",
	}, &got)
	expect(t, w, http.StatusOK)
	if got.Title != "Renamed" || got.Enabled || got.Limit != 3 || got.AutoDeleteSeconds != 15 || !got.HasPassword {
		t.Fatalf("saved: %+v", got)
	}
	if got.ExpiresAt == nil || !got.ExpiresAt.Equal(exp) {
		t.Fatalf("expires: %v", got.ExpiresAt)
	}
	if len(got.Locks) != 1 || got.Locks[0].Title != "Chan" || got.Locks[0].URL != "https://t.me/+abc" {
		t.Fatalf("locks: %+v", got.Locks)
	}
	if h.st.settings["lock.-1001"] != "Chan\nhttps://t.me/+abc" {
		t.Fatalf("lock setting: %q", h.st.settings["lock.-1001"])
	}
	if !h.st.codes["abc"].Gates.HasPassword() {
		t.Fatal("password not stored")
	}

	// The hash is never on the wire.
	raw := h.do(100, "GET", "/api/codes/abc", nil, nil).Body.String()
	if strings.Contains(strings.ToLower(raw), "hash") || strings.Contains(raw, "argon2") {
		t.Fatalf("hash leaked: %s", raw)
	}

	// An update without a password field leaves the password alone; one
	// with remove_password clears it.
	expect(t, h.do(100, "PUT", "/api/codes/abc", codeUpdate{Title: "Renamed", Locks: []lockView{}}, &got), http.StatusOK)
	if !got.HasPassword || got.ExpiresAt != nil || got.LockCount != 0 {
		t.Fatalf("after neutral update: %+v", got)
	}
	expect(t, h.do(100, "PUT", "/api/codes/abc", codeUpdate{Title: "Renamed", RemovePassword: true}, &got), http.StatusOK)
	if got.HasPassword {
		t.Fatal("password not removed")
	}
}

func TestCodeValidation(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		name string
		body any
		want int
	}{
		{"empty title", codeUpdate{Title: "  "}, http.StatusBadRequest},
		{"auto-delete past telegram's limit", codeUpdate{Title: "x", AutoDeleteMinutes: testInt(49 * 60)}, http.StatusBadRequest},
		{"lock without chat id", codeUpdate{Title: "x", Locks: []lockView{{Title: "no id"}}}, http.StatusBadRequest},
		{"lock with a non-telegram url", codeUpdate{Title: "x", Locks: []lockView{{ChatID: 1, URL: "https://evil.example/"}}}, http.StatusBadRequest},
		{"unknown field", map[string]any{"title": "x", "password_hash": "AAAA"}, http.StatusBadRequest},
		{"negative limit", codeUpdate{Title: "x", Limit: -1}, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expect(t, h.do(100, "PUT", "/api/codes/abc", tc.body, nil), tc.want)
		})
	}
	expect(t, h.do(100, "GET", "/api/codes/nope", nil, nil), http.StatusNotFound)
	expect(t, h.do(100, "PUT", "/api/codes/nope", codeUpdate{Title: "x"}, nil), http.StatusNotFound)
}

func TestStaleItemsAreFlagged(t *testing.T) {
	h := newHarness(t)
	c := h.st.codes["abc"]
	c.Items = append(c.Items, code.Item{Position: 1, Kind: "photo", FileID: "f2", FileUniqueID: "u2", TokenFingerprint: "fp-old-token"})
	h.st.codes["abc"] = c
	var got codeView
	expect(t, h.do(100, "GET", "/api/codes/abc", nil, &got), http.StatusOK)
	if !got.Stale || len(got.ItemList) != 2 || got.ItemList[0].Stale || !got.ItemList[1].Stale {
		t.Fatalf("stale: %+v", got)
	}
}

func TestPermissionsGateWrites(t *testing.T) {
	h := newHarness(t)
	// 200 manages codes only.
	expect(t, h.do(200, "PUT", "/api/codes/abc", codeUpdate{Title: "ok"}, nil), http.StatusOK)
	expect(t, h.do(200, "PUT", "/api/settings", settingsUpdate{}, nil), http.StatusForbidden)
	expect(t, h.do(200, "PUT", "/api/admins/300", map[string]any{"perms": permsView{}}, nil), http.StatusForbidden)
	expect(t, h.do(200, "DELETE", "/api/admins/100", nil, nil), http.StatusForbidden)
	// Reading is open to any admin.
	expect(t, h.do(200, "GET", "/api/settings", nil, nil), http.StatusOK)
	expect(t, h.do(200, "GET", "/api/admins", nil, nil), http.StatusOK)
}

func TestDeleteCode(t *testing.T) {
	h := newHarness(t)
	expect(t, h.do(100, "DELETE", "/api/codes/abc", nil, nil), http.StatusNoContent)
	expect(t, h.do(100, "GET", "/api/codes/abc", nil, nil), http.StatusNotFound)
	expect(t, h.do(100, "DELETE", "/api/codes/abc", nil, nil), http.StatusNotFound)
}

func TestSettings(t *testing.T) {
	h := newHarness(t)
	welcome, offered := "سلام", 3
	var s settingsView
	expect(t, h.do(100, "PUT", "/api/settings", settingsUpdate{Welcome: &welcome, Offered: &offered}, &s), http.StatusOK)
	if s.Welcome != "سلام" || s.Offered != 3 || s.MaxOffered != 10 || s.Sold == nil {
		t.Fatalf("settings: %+v", s)
	}
	if h.st.settings[sponsor.SettingOffered] != "3" {
		t.Fatal("offered not persisted")
	}
	// Only the field sent changes.
	expect(t, h.do(100, "PUT", "/api/settings", settingsUpdate{Welcome: &welcome}, &s), http.StatusOK)
	if s.Offered != 3 {
		t.Fatal("offered changed by a welcome-only update")
	}
	over := 11
	expect(t, h.do(100, "PUT", "/api/settings", settingsUpdate{Offered: &over}, nil), http.StatusBadRequest)
	if h.sp.offered != 3 {
		t.Fatal("rejected value applied")
	}
}

func TestAdminsMayGrantOnlyWhatTheyHold(t *testing.T) {
	h := newHarness(t)
	// 300 may manage admins and codes, nothing else.
	h.st.admins[300] = admin.Admin{TelegramID: 300, Perms: admin.Perms{ManageAdmins: true, ManageCodes: true, ViewStats: true}}

	var list []adminView
	expect(t, h.do(300, "PUT", "/api/admins/400", map[string]any{"perms": permsView{Codes: true}}, &list), http.StatusOK)
	if _, ok := h.st.admins[400]; !ok {
		t.Fatal("admin not added")
	}
	// Granting settings, which 300 lacks, is refused — even to an existing admin.
	expect(t, h.do(300, "PUT", "/api/admins/400", map[string]any{"perms": permsView{Codes: true, Settings: true}}, nil), http.StatusForbidden)
	// The owner may grant anything.
	expect(t, h.do(100, "PUT", "/api/admins/400", map[string]any{"perms": permsView{Codes: true, Settings: true}}, nil), http.StatusOK)
	if !h.st.admins[400].Perms.ManageSettings {
		t.Fatal("owner's grant not applied")
	}
	// Stats is always on: the list would be useless without it.
	if !h.st.admins[400].Perms.ViewStats {
		t.Fatal("view_stats should always be granted")
	}

	expect(t, h.do(100, "DELETE", "/api/admins/400", nil, nil), http.StatusNoContent)
	expect(t, h.do(100, "DELETE", "/api/admins/100", nil, nil), http.StatusBadRequest) // the owner
	expect(t, h.do(100, "DELETE", "/api/admins/abc", nil, nil), http.StatusBadRequest)
}

func TestOwnerAlwaysShowsEveryPermission(t *testing.T) {
	h := newHarness(t)
	h.st.admins[100] = admin.Admin{TelegramID: 100, IsOwner: true} // flags all false
	var me meView
	expect(t, h.do(100, "GET", "/api/me", nil, &me), http.StatusOK)
	if !me.Perms.Codes || !me.Perms.Admins || !me.Perms.Settings {
		t.Fatalf("owner shown as limited: %+v", me.Perms)
	}
}

func TestBodyLimit(t *testing.T) {
	h := newHarness(t)
	big := strings.Repeat("x", maxBody+1)
	expect(t, h.do(100, "PUT", "/api/codes/abc", codeUpdate{Title: big}, nil), http.StatusBadRequest)
}

// ── members, stats, broadcasts, backup ─────────────────────────────────────

func TestStatsAndMembers(t *testing.T) {
	h := newHarness(t)
	h.st.users = []store.User{
		{TelegramID: 5001, Downloads: 2}, {TelegramID: 5002}, {TelegramID: 6003, BlockedAt: h.now},
	}
	var st statsView
	expect(t, h.do(200, "GET", "/api/stats", nil, &st), http.StatusOK) // any admin may read
	if st.Users.Total != 3 || st.Users.Blocked != 1 || st.Deliveries.Total != 4 || len(st.Daily) != 14 || st.Daily[0].Day != "2026-09-01" || len(st.TopCodes) != 1 {
		t.Fatalf("stats: %+v", st)
	}

	var page usersPage
	expect(t, h.do(200, "GET", "/api/users", nil, &page), http.StatusOK)
	if page.Total != 3 || len(page.Items) != 3 || page.Pages != 1 || page.Stats.Total != 3 {
		t.Fatalf("users: %+v", page)
	}
	if !page.Items[2].Blocked || page.Items[0].Downloads != 2 {
		t.Fatalf("user rows: %+v", page.Items)
	}
	expect(t, h.do(200, "GET", "/api/users?q=50", nil, &page), http.StatusOK)
	if page.Total != 2 {
		t.Fatalf("search: %+v", page)
	}
	expect(t, h.do(200, "GET", "/api/users?page=9", nil, &page), http.StatusOK)
	if len(page.Items) != 0 || page.Page != 9 {
		t.Fatalf("past the end: %+v", page)
	}
}

func TestBroadcasts(t *testing.T) {
	h := newHarness(t)
	// 200 has no broadcast permission.
	expect(t, h.do(200, "POST", "/api/broadcasts", broadcastCreate{Text: "hi"}, nil), http.StatusForbidden)
	expect(t, h.do(200, "GET", "/api/broadcasts", nil, nil), http.StatusOK) // reading is fine

	var b broadcastView
	expect(t, h.do(100, "POST", "/api/broadcasts", broadcastCreate{Text: "  hello  ", ButtonTitle: "go", ButtonURL: "https://t.me/x", AutoDeleteMinutes: 30}, &b), http.StatusCreated)
	if b.ID != 1 || b.Text != "hello" || b.Status != "queued" || b.AutoDeleteMinutes != 30 || b.CreatedBy != 100 {
		t.Fatalf("created: %+v", b)
	}
	expect(t, h.do(100, "POST", "/api/broadcasts", broadcastCreate{Text: "x", ButtonTitle: "only title"}, nil), http.StatusBadRequest)
	expect(t, h.do(100, "POST", "/api/broadcasts", broadcastCreate{Text: "x", AutoDeleteMinutes: -1}, nil), http.StatusBadRequest)
	expect(t, h.do(100, "POST", "/api/broadcasts", map[string]any{"text": "x", "parse_mode": "html"}, nil), http.StatusBadRequest)

	var list []broadcastView
	expect(t, h.do(100, "POST", "/api/broadcasts/1/cancel", nil, &list), http.StatusOK)
	if len(list) != 1 || list[0].Status != "cancelled" {
		t.Fatalf("after cancel: %+v", list)
	}
	expect(t, h.do(100, "POST", "/api/broadcasts/1/cancel", nil, nil), http.StatusConflict)
	expect(t, h.do(100, "POST", "/api/broadcasts/x/cancel", nil, nil), http.StatusBadRequest)
	expect(t, h.do(200, "POST", "/api/broadcasts/1/cancel", nil, nil), http.StatusForbidden)
}

// TestBackup covers the plain happy path of the Lane G export through the
// shared harness; backup_test.go has the format and restore edge cases.
func TestBackup(t *testing.T) {
	h := newHarness(t)
	c := h.st.codes["abc"]
	c.Gates.RequireMembership = []int64{-1001}
	c.Gates.PasswordHash = bytes.Repeat([]byte{1}, 40)
	h.st.codes["abc"] = c
	h.st.settings["welcome"] = "hi"
	h.st.settings["lock.-1001"] = "Chan\nhttps://t.me/+x"

	expect(t, h.do(200, "GET", "/api/backup", nil, nil), http.StatusForbidden) // settings permission

	w := h.do(100, "GET", "/api/backup", nil, nil)
	expect(t, w, http.StatusOK)
	if !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("disposition %q", w.Header().Get("Content-Disposition"))
	}
	doc, err := backup.ParseBytes(w.Body.Bytes())
	if err != nil {
		t.Fatalf("not a valid backup: %v", err)
	}
	if doc.Format != backup.Format2 || doc.Instance != instance || len(doc.Codes) != 1 || len(doc.AdminList()) != 2 {
		t.Fatalf("backup: %+v", doc)
	}
	bc := doc.Codes[0]
	if bc.Slug != "abc" || len(bc.Items) != 1 || bc.Items[0].FileID != "f" || len(bc.PasswordHash) != 40 || len(bc.Locks) != 1 {
		t.Fatalf("code: %+v", bc)
	}
	if doc.Settings["welcome"] != "hi" || doc.Settings["lock.-1001"] == "" {
		t.Fatalf("settings: %+v", doc.Settings)
	}
	if !strings.Contains(doc.Note, "file_id") {
		t.Fatal("the backup must say files are not in it")
	}
}

// ── status, pause, one user ────────────────────────────────────────────────

func TestStatusPage(t *testing.T) {
	h := newHarness(t)
	var p statusPage
	expect(t, h.do(200, "GET", "/api/status", nil, &p), http.StatusOK)
	if !p.Bot.Signal || p.Bot.Version != "test" || p.Bot.GoVersion == "" || p.Paused {
		t.Fatalf("bot: %+v", p.Bot)
	}
	if len(p.Deps) != 2 || !p.Deps[0].OK || p.Deps[1].OK || p.Deps[1].Error != "down" {
		t.Fatalf("deps: %+v", p.Deps)
	}
	if p.Queues.AutoDeletes != 2 {
		t.Fatalf("queues: %+v", p.Queues)
	}

	expect(t, h.do(200, "PUT", "/api/settings", settingsUpdate{}, nil), http.StatusForbidden)
	expect(t, h.do(200, "POST", "/api/status/pause", map[string]bool{"paused": true}, nil), http.StatusForbidden)
	expect(t, h.do(100, "POST", "/api/status/pause", map[string]bool{"paused": true}, nil), http.StatusOK)
	if h.st.settings["bot.paused"] != "1" {
		t.Fatal("pause not saved")
	}
	expect(t, h.do(100, "GET", "/api/status", nil, &p), http.StatusOK)
	if !p.Paused {
		t.Fatal("status should show paused")
	}
	expect(t, h.do(100, "POST", "/api/status/pause", map[string]bool{"paused": false}, nil), http.StatusOK)
	if h.st.settings["bot.paused"] != "0" {
		t.Fatal("unpause not saved")
	}
}

func TestBanUnbanAndMessage(t *testing.T) {
	h := newHarness(t)
	h.st.users = []store.User{{TelegramID: 5001, Downloads: 1}}
	// 200 lacks manage_users.
	expect(t, h.do(200, "POST", "/api/users/5001/ban", map[string]string{"reason": "x"}, nil), http.StatusForbidden)
	expect(t, h.do(200, "POST", "/api/users/5001/message", map[string]string{"text": "x"}, nil), http.StatusForbidden)
	expect(t, h.do(200, "GET", "/api/users/5001", nil, nil), http.StatusOK) // reading is fine

	var u userView
	expect(t, h.do(100, "POST", "/api/users/5001/ban", map[string]string{"reason": "spam"}, &u), http.StatusOK)
	if !u.Banned || u.BanReason != "spam" || u.BannedBy != 100 || u.BannedAt == nil {
		t.Fatalf("banned: %+v", u)
	}
	// Someone never seen can be banned by id; an admin cannot.
	expect(t, h.do(100, "POST", "/api/users/7777/ban", nil, &u), http.StatusOK)
	if !u.Banned {
		t.Fatalf("new row: %+v", u)
	}
	expect(t, h.do(100, "POST", "/api/users/200/ban", nil, nil), http.StatusBadRequest)
	expect(t, h.do(100, "POST", "/api/users/abc/ban", nil, nil), http.StatusBadRequest)

	var page usersPage
	expect(t, h.do(100, "GET", "/api/users?filter=banned", nil, &page), http.StatusOK)
	if page.Total != 2 {
		t.Fatalf("banned filter: %+v", page)
	}
	expect(t, h.do(100, "GET", "/api/users?filter=nope", nil, nil), http.StatusBadRequest)

	expect(t, h.do(100, "POST", "/api/users/5001/unban", nil, &u), http.StatusOK)
	if u.Banned {
		t.Fatal("still banned")
	}
	expect(t, h.do(100, "POST", "/api/users/5001/unban", nil, nil), http.StatusConflict)
	expect(t, h.do(100, "GET", "/api/users/99", nil, nil), http.StatusNotFound)

	// Direct message.
	expect(t, h.do(100, "POST", "/api/users/5001/message", map[string]string{"text": "  "}, nil), http.StatusBadRequest)
	expect(t, h.do(100, "POST", "/api/users/5001/message", map[string]string{"text": "hi"}, nil), http.StatusNoContent)
	if len(h.tg.sent) != 1 || h.tg.sent[0] != 5001 {
		t.Fatalf("sent: %v", h.tg.sent)
	}
	h.tg.blocked = map[int64]bool{5001: true}
	expect(t, h.do(100, "POST", "/api/users/5001/message", map[string]string{"text": "hi"}, nil), http.StatusConflict)
	if !h.st.users[0].Blocked() {
		t.Fatal("a 403 should mark the user blocked")
	}
}

func TestAdminsCarryTheUsersPermission(t *testing.T) {
	h := newHarness(t)
	var list []adminView
	expect(t, h.do(100, "PUT", "/api/admins/300", map[string]any{"perms": permsView{Users: true}}, &list), http.StatusOK)
	if !h.st.admins[300].Perms.ManageUsers {
		t.Fatal("users permission not saved")
	}
	// 300 may now ban but not grant.
	expect(t, h.do(300, "POST", "/api/users/5001/ban", nil, nil), http.StatusOK)
	expect(t, h.do(300, "PUT", "/api/admins/301", map[string]any{"perms": permsView{Users: true}}, nil), http.StatusForbidden)
}

// UP-11: the platform's seats are on every code's detail and on the settings
// page, and a PUT that omits them changes nothing about them — they are not
// the renter's to edit.
func TestPlatformSeatsAreShownAndNotEditable(t *testing.T) {
	h := newHarness(t)
	h.sp.free = true
	h.sp.seats = []sponsor.PlatformSlot{
		{Slot: sponsor.Slot{ChatID: -9, JoinURL: "https://t.me/+m", Title: "Main sponsor", Main: true}, Main: true},
		{Reserved: true},
	}
	var got codeView
	expect(t, h.do(100, "GET", "/api/codes/abc", nil, &got), http.StatusOK)
	if len(got.Platform) != 2 || !got.Platform[0].Main || got.Platform[0].Title != "Main sponsor" || !got.Platform[1].Reserved {
		t.Fatalf("platform seats on the code: %+v", got.Platform)
	}
	// Saving the renter's locks touches only the renter's locks.
	expect(t, h.do(100, "PUT", "/api/codes/abc", codeUpdate{Title: "x", Locks: []lockView{}}, &got), http.StatusOK)
	if len(got.Platform) != 2 || len(got.Locks) != 0 {
		t.Fatalf("after save: platform %+v locks %+v", got.Platform, got.Locks)
	}
	var s settingsView
	expect(t, h.do(100, "GET", "/api/settings", nil, &s), http.StatusOK)
	if !s.Free || len(s.Platform) != 2 {
		t.Fatalf("settings: %+v", s)
	}
}

func testInt(n int) *int { return &n }

func TestCodeAutoDeleteSecondsAndLegacyWrites(t *testing.T) {
	h := newHarness(t)
	for _, tc := range []struct {
		seconds, minutes *int
		want             int
	}{
		{testInt(30), nil, 30},
		{nil, testInt(1), 30}, // echo rounded legacy response
		{nil, nil, 30},        // edit without a delay field
		{nil, testInt(2), 120},
		{testInt(0), testInt(2), 0},
	} {
		var got codeView
		expect(t, h.do(100, "PUT", "/api/codes/abc", codeUpdate{
			Title: "First", Enabled: true, AutoDeleteSeconds: tc.seconds, AutoDeleteMinutes: tc.minutes,
		}, &got), http.StatusOK)
		if got.AutoDeleteSeconds != tc.want {
			t.Fatalf("delay = %d, want %d seconds", got.AutoDeleteSeconds, tc.want)
		}
	}
}
