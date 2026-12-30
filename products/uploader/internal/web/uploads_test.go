package web

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/upload"
)

// upFake is an in-memory store for the upload routes on top of the shared
// fakeStore. It keeps the real store's rules that matter to the routes: one
// decision per request, the wrong-token refusal, the file removed on rejection.
type upFake struct {
	*fakeStore
	mu    sync.Mutex
	reqs  map[int64]upload.Request
	bans  map[int64]upload.Ban
	nextU int64
	items map[string][2]int64 // code id -> storage ref
}

func newUpFake(f *fakeStore) *upFake {
	return &upFake{fakeStore: f, reqs: map[int64]upload.Request{}, bans: map[int64]upload.Ban{}, items: map[string][2]int64{}}
}

func (f *upFake) add(r upload.Request) upload.Request {
	f.nextU++
	r.ID = f.nextU
	if r.Status == "" {
		r.Status = upload.Pending
	}
	if r.TokenFingerprint == "" {
		r.TokenFingerprint = "fp-current-token"
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Date(2026, 9, 21, 11, 0, 0, 0, time.UTC).Add(time.Duration(r.ID) * time.Minute)
	}
	f.reqs[r.ID] = r
	return r
}

func (f *upFake) UploadRequest(_ context.Context, id int64) (upload.Request, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.reqs[id]
	if !ok {
		return r, store.ErrNotFound
	}
	return r, nil
}

func (f *upFake) UploadRequests(_ context.Context, st upload.Status, before int64, limit int) ([]upload.Request, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var all []upload.Request
	for _, r := range f.reqs {
		if r.Status == st && (before == 0 || r.ID < before) {
			all = append(all, r)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ID > all[j].ID })
	var next int64
	if len(all) > limit {
		all = all[:limit]
		next = all[len(all)-1].ID
	}
	return all, next, nil
}

func (f *upFake) PendingUploads(context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.reqs {
		if r.Status == upload.Pending {
			n++
		}
	}
	return n, nil
}

func (f *upFake) UploadSettings(ctx context.Context) (upload.Settings, error) {
	m := map[string]string{}
	for _, k := range upload.Keys() {
		m[k], _ = f.Setting(ctx, k)
	}
	return upload.FromValues(m), nil
}

func (f *upFake) SaveUploadSettings(_ context.Context, v upload.Settings, _ int64) error {
	if err := v.Validate(); err != nil {
		return store.ErrInvalid
	}
	for k, val := range v.Values() {
		f.settings[k] = val
	}
	return nil
}

func (f *upFake) ApproveUpload(_ context.Context, id int64, o upload.ApproveOptions) (upload.Request, code.Code, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.reqs[id]
	if !ok {
		return r, code.Code{}, store.ErrNotFound
	}
	if r.Status != upload.Pending {
		return r, code.Code{}, &upload.DecidedError{Request: r}
	}
	if r.TokenFingerprint != o.Fingerprint {
		return r, code.Code{}, upload.ErrWrongToken
	}
	slug := code.Slug("up" + string(rune('a'+id)))
	c, _ := code.New(code.ID("c-"+string(slug)), slug, "from upload", o.By, o.Now)
	c.Items = []code.Item{{Kind: r.Kind, FileID: r.FileID, FileUniqueID: r.FileUniqueID, TokenFingerprint: r.TokenFingerprint}}
	f.codes[slug] = c
	r.Status, r.CodeID, r.CodeSlug, r.DecidedBy, r.DecidedAt = upload.Approved, c.ID, slug, o.By, o.Now
	f.reqs[id] = r
	return r, c, nil
}

func (f *upFake) RejectUpload(_ context.Context, id, by int64, reason string, now time.Time) (upload.Request, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.reqs[id]
	if !ok {
		return r, store.ErrNotFound
	}
	if !upload.ValidReason(reason) {
		return r, store.ErrInvalid
	}
	if r.Status != upload.Pending {
		return r, &upload.DecidedError{Request: r}
	}
	r.Status, r.FileID, r.RejectReason, r.DecidedBy, r.DecidedAt = upload.Rejected, "", reason, by, now
	f.reqs[id] = r
	return r, nil
}

func (f *upFake) UploadBans(context.Context) ([]upload.Ban, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []upload.Ban{}
	for _, b := range f.bans {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TelegramID < out[j].TelegramID })
	return out, nil
}

func (f *upFake) BanUploader(_ context.Context, id, by int64, reason string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bans[id] = upload.Ban{TelegramID: id, BannedBy: by, Reason: reason, CreatedAt: time.Now()}
	return nil
}

func (f *upFake) UnbanUploader(_ context.Context, id, _ int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.bans[id]; !ok {
		return store.ErrNotFound
	}
	delete(f.bans, id)
	return nil
}

// upTG records messages and files, and can fail on demand.
type upTG struct {
	mu      sync.Mutex
	texts   []string
	to      []int64
	files   []string
	blocked map[int64]bool
	failOpt bool // SendFileOpts (the storage channel copy) fails
}

func (t *upTG) SendFileOpts(_ context.Context, chat int64, kind, fileID, _ string, _ tg.SendOpts) (tg.Message, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.failOpt {
		return tg.Message{}, &tg.APIError{Code: 400, Description: "Bad Request: chat not found"}
	}
	t.files = append(t.files, "storage:"+strings.Join([]string{kind, fileID}, ":"))
	return tg.Message{MessageID: 77}, nil
}

func (t *upTG) SendMessage(_ context.Context, chat int64, text string, _ *tg.InlineKeyboardMarkup) (tg.Message, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.blocked[chat] {
		return tg.Message{}, &tg.APIError{Code: 403, Description: "Forbidden: bot was blocked by the user"}
	}
	t.to, t.texts = append(t.to, chat), append(t.texts, text)
	return tg.Message{MessageID: 1}, nil
}

func (t *upTG) SendFile(_ context.Context, chat int64, kind, fileID, _ string) (tg.Message, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.blocked[chat] {
		return tg.Message{}, &tg.APIError{Code: 403, Description: "Forbidden: bot was blocked by the user"}
	}
	t.files = append(t.files, strings.Join([]string{kind, fileID}, ":"))
	return tg.Message{MessageID: 2}, nil
}

func newUploadHarness(t *testing.T) (*harness, *upFake, *upTG) {
	t.Helper()
	h := newHarness(t)
	uf := newUpFake(h.st)
	mt := &upTG{blocked: map[int64]bool{}}
	var err error
	h.h, err = New(Options{Store: uf, Sponsor: h.sp, Key: h.h.key, Instance: instance, TokenFingerprint: "fp-current-token",
		BotUsername: "mybot", Messenger: mt, Status: status.New(nil, "test", func() time.Time { return h.now }), Now: func() time.Time { return h.now }})
	if err != nil {
		t.Fatal(err)
	}
	// 100 owner; 200 codes+stats; 300 users only; 400 settings only; 500 stats only.
	h.st.admins[300] = admin.Admin{TelegramID: 300, Perms: admin.Perms{ManageUsers: true}}
	h.st.admins[400] = admin.Admin{TelegramID: 400, Perms: admin.Perms{ManageSettings: true}}
	h.st.admins[500] = admin.Admin{TelegramID: 500, Perms: admin.Perms{ViewStats: true}}
	return h, uf, mt
}

func TestUploadRoutesFollowThePermissionMatrix(t *testing.T) {
	h, uf, _ := newUploadHarness(t)
	uf.add(upload.Request{TelegramID: 7, Kind: code.KindDocument, FileID: "f", FileUniqueID: "u", FileSize: 5})
	body := map[string]any{"on": true}

	type route struct {
		method, path string
		body         any
		who          int64 // the one non-owner admin who may
	}
	routes := []route{
		{"GET", "/api/uploads", nil, 200},
		{"POST", "/api/uploads/1/approve", nil, 200},
		{"POST", "/api/uploads/1/reject", nil, 200},
		{"POST", "/api/uploads/1/send-me", nil, 200},
		{"GET", "/api/uploads/settings", nil, 400},
		{"PUT", "/api/uploads/settings", body, 400},
		{"GET", "/api/uploads/bans", nil, 300},
		{"POST", "/api/uploads/bans", map[string]any{"telegram_id": 9}, 300},
		{"DELETE", "/api/uploads/bans/9", nil, 300},
	}
	for _, rt := range routes {
		for _, who := range []int64{200, 300, 400, 500} {
			if who == rt.who {
				continue
			}
			if w := h.do(who, rt.method, rt.path, rt.body, nil); w.Code != http.StatusForbidden {
				t.Fatalf("%s %s as %d: %d, want 403", rt.method, rt.path, who, w.Code)
			}
		}
		if w := h.do(0, rt.method, rt.path, rt.body, nil); w.Code != http.StatusForbidden {
			t.Fatalf("%s %s without identity: %d", rt.method, rt.path, w.Code)
		}
	}
	// Nothing above decided anything.
	if n, _ := uf.PendingUploads(context.Background()); n != 1 {
		t.Fatalf("a refused call changed the queue: %d pending", n)
	}
	// And the owner is allowed everywhere (a pending request, so approve once).
	expect(t, h.do(100, "GET", "/api/uploads", nil, nil), http.StatusOK)
	expect(t, h.do(100, "GET", "/api/uploads/settings", nil, nil), http.StatusOK)
	expect(t, h.do(100, "GET", "/api/uploads/bans", nil, nil), http.StatusOK)
	// There is no bulk approve.
	expect(t, h.do(100, "POST", "/api/uploads/approve", nil, nil), http.StatusNotFound)
	expect(t, h.do(100, "POST", "/api/uploads/approve-all", nil, nil), http.StatusNotFound)
}

func TestTheQueueIsNewestFirstWithNamesAndAPendingTotal(t *testing.T) {
	h, uf, _ := newUploadHarness(t)
	for i := 0; i < 3; i++ {
		uf.add(upload.Request{TelegramID: int64(10 + i), Name: "Ali", Username: "ali", Kind: code.KindPhoto, FileID: "f", FileUniqueID: "u", FileSize: 1000, Caption: "cap"})
	}
	uf.add(upload.Request{TelegramID: 99, Kind: code.KindVideo, FileID: "", FileUniqueID: "u", FileSize: 1, Status: upload.Rejected, RejectReason: "spam", DecidedBy: 100})
	uf.add(upload.Request{TelegramID: 98, Kind: code.KindVideo, FileID: "old", FileUniqueID: "u", FileSize: 1, TokenFingerprint: "another-token-x"})

	var out struct {
		Enabled      bool
		Status       string
		PendingTotal int `json:"pending_total"`
		Items        []uploadView
		Next         string
	}
	expect(t, h.do(200, "GET", "/api/uploads", nil, &out), http.StatusOK)
	if out.Status != "pending" || out.PendingTotal != 4 || len(out.Items) != 4 || out.Enabled {
		t.Fatalf("%+v", out)
	}
	if out.Items[0].ID != 5 || !out.Items[0].ForeignToken || out.Items[1].ID != 3 || out.Items[1].Name != "Ali" || out.Items[1].Username != "ali" || !out.Items[1].CanPreview {
		t.Fatalf("order or fields: %+v", out.Items)
	}
	if strings.Contains(h.do(200, "GET", "/api/uploads", nil, nil).Body.String(), `"file_id"`) {
		t.Fatal("the queue exposes file ids")
	}
	var rej struct{ Items []uploadView }
	expect(t, h.do(200, "GET", "/api/uploads?status=rejected", nil, &rej), http.StatusOK)
	if len(rej.Items) != 1 || rej.Items[0].Reason != "spam" || rej.Items[0].CanPreview {
		t.Fatalf("%+v", rej.Items)
	}
	expect(t, h.do(200, "GET", "/api/uploads?status=bogus", nil, nil), http.StatusBadRequest)
	expect(t, h.do(200, "GET", "/api/uploads?cursor=x", nil, nil), http.StatusBadRequest)
	// A cursor continues from where the page ended.
	var after struct{ Items []uploadView }
	expect(t, h.do(200, "GET", "/api/uploads?cursor=3", nil, &after), http.StatusOK)
	if len(after.Items) != 2 || after.Items[0].ID != 2 {
		t.Fatalf("%+v", after.Items)
	}
}

func TestApproveMakesTheCodeTellsTheUploaderAndAReplayIs409(t *testing.T) {
	h, uf, mt := newUploadHarness(t)
	uf.add(upload.Request{TelegramID: 7, Kind: code.KindDocument, FileID: "f", FileUniqueID: "u", FileSize: 5})

	var out struct {
		Request  uploadView
		Code     map[string]string
		Archived bool
		Notified bool
	}
	expect(t, h.do(200, "POST", "/api/uploads/1/approve", nil, &out), http.StatusOK)
	if out.Request.Status != "approved" || out.Code["slug"] == "" || out.Request.DecidedBy != 200 || !out.Notified || out.Archived {
		t.Fatalf("%+v", out)
	}
	if _, ok := h.st.codes[code.Slug(out.Code["slug"])]; !ok {
		t.Fatal("no code")
	}
	if len(mt.to) != 1 || mt.to[0] != 7 || !strings.Contains(mt.texts[0], out.Code["slug"]) || !strings.Contains(mt.texts[0], "https://t.me/mybot?start="+out.Code["slug"]) {
		t.Fatalf("the uploader was told %v %q", mt.to, mt.texts)
	}
	var again struct {
		Error   string
		Reason  string
		Request uploadView
	}
	w := h.do(100, "POST", "/api/uploads/1/approve", nil, &again)
	if w.Code != http.StatusConflict {
		t.Fatalf("%d", w.Code)
	}
	// 409 carries the request so the page can say who decided.
	if err := jsonDecode(w.Body.Bytes(), &again); err != nil || again.Reason != "already_decided" || again.Request.DecidedBy != 200 {
		t.Fatalf("%+v %v", again, err)
	}
	if len(h.st.codes) != 2 { // the harness's own + the one
		t.Fatalf("a replay made a code: %d", len(h.st.codes))
	}
	expect(t, h.do(200, "POST", "/api/uploads/77/approve", nil, nil), http.StatusNotFound)
	expect(t, h.do(200, "POST", "/api/uploads/x/approve", nil, nil), http.StatusBadRequest)
}

func TestApprovingAFileFromAnotherTokenIs409WrongToken(t *testing.T) {
	h, uf, mt := newUploadHarness(t)
	uf.add(upload.Request{TelegramID: 7, Kind: code.KindDocument, FileID: "f", FileUniqueID: "u", FileSize: 5, TokenFingerprint: "another-token-x"})
	var e struct{ Error, Reason string }
	w := h.do(200, "POST", "/api/uploads/1/approve", nil, nil)
	if w.Code != http.StatusConflict || jsonDecode(w.Body.Bytes(), &e) != nil || e.Reason != "wrong_token" {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if len(mt.to) != 0 || len(h.st.codes) != 1 {
		t.Fatal("the refusal had side effects")
	}
	expect(t, h.do(200, "POST", "/api/uploads/1/send-me", nil, nil), http.StatusConflict)
}

func TestRejectTakesAFixedReasonRemovesTheFileAndIsFinal(t *testing.T) {
	h, uf, mt := newUploadHarness(t)
	uf.add(upload.Request{TelegramID: 7, Kind: code.KindDocument, FileID: "f", FileUniqueID: "u", FileSize: 5})
	uf.add(upload.Request{TelegramID: 8, Kind: code.KindDocument, FileID: "g", FileUniqueID: "v", FileSize: 5})

	expect(t, h.do(200, "POST", "/api/uploads/1/reject", map[string]any{"reason": "because"}, nil), http.StatusBadRequest)
	expect(t, h.do(200, "POST", "/api/uploads/1/reject", map[string]any{"why": "x"}, nil), http.StatusBadRequest)
	var out struct {
		Request  uploadView
		Notified bool
	}
	expect(t, h.do(200, "POST", "/api/uploads/1/reject", map[string]any{"reason": "spam"}, &out), http.StatusOK)
	if out.Request.Status != "rejected" || out.Request.Reason != "spam" || out.Request.CanPreview || !out.Notified {
		t.Fatalf("%+v", out)
	}
	if uf.reqs[1].FileID != "" {
		t.Fatal("the file_id was kept")
	}
	if !strings.Contains(mt.texts[0], "هرزنامه") {
		t.Fatalf("the uploader: %q", mt.texts[0])
	}
	// Final.
	expect(t, h.do(200, "POST", "/api/uploads/1/approve", nil, nil), http.StatusConflict)
	expect(t, h.do(200, "POST", "/api/uploads/1/reject", nil, nil), http.StatusConflict)
	expect(t, h.do(200, "POST", "/api/uploads/1/send-me", nil, nil), http.StatusConflict)
	// No body at all means no reason.
	expect(t, h.do(200, "POST", "/api/uploads/2/reject", nil, &out), http.StatusOK)
	if out.Request.Reason != "" || out.Request.Status != "rejected" {
		t.Fatalf("%+v", out)
	}
}

func TestADecisionIsNotUndoneByAFailedNotification(t *testing.T) {
	h, uf, mt := newUploadHarness(t)
	uf.add(upload.Request{TelegramID: 7, Kind: code.KindDocument, FileID: "f", FileUniqueID: "u", FileSize: 5})
	mt.blocked[7] = true
	var out struct {
		Request  uploadView
		Notified bool
	}
	expect(t, h.do(200, "POST", "/api/uploads/1/approve", nil, &out), http.StatusOK)
	if out.Request.Status != "approved" || out.Notified {
		t.Fatalf("%+v", out)
	}
}

func TestSendMeSendsThePendingFileToTheAdminOnly(t *testing.T) {
	h, uf, mt := newUploadHarness(t)
	uf.add(upload.Request{TelegramID: 7, Kind: code.KindVideo, FileID: "vid", FileUniqueID: "u", FileSize: 5})
	var out map[string]bool
	expect(t, h.do(200, "POST", "/api/uploads/1/send-me", nil, &out), http.StatusOK)
	if !out["sent"] || len(mt.files) != 1 || mt.files[0] != "video:vid" || uf.reqs[1].Status != upload.Pending {
		t.Fatalf("%v %v", out, mt.files)
	}
	expect(t, h.do(200, "POST", "/api/uploads/9/send-me", nil, nil), http.StatusNotFound)
	mt.blocked[200] = true // this admin never pressed Start
	expect(t, h.do(200, "POST", "/api/uploads/1/send-me", nil, nil), http.StatusConflict)
}

func TestUploadSettingsAreValidatedAndPartialUpdatesKeepTheRest(t *testing.T) {
	h, _, _ := newUploadHarness(t)
	var s uploadSettingsView
	expect(t, h.do(400, "GET", "/api/uploads/settings", nil, &s), http.StatusOK)
	if s.On || s.DailyCap != 5 || s.MaxMB != 50 || s.QueueMax != 500 || s.MaxDailyCap != 100 || s.MaxMaxMB != 2000 {
		t.Fatalf("defaults: %+v", s)
	}
	expect(t, h.do(400, "PUT", "/api/uploads/settings", map[string]any{"on": true, "daily_cap": 3}, &s), http.StatusOK)
	if !s.On || s.DailyCap != 3 || s.MaxMB != 50 {
		t.Fatalf("%+v", s)
	}
	for _, bad := range []map[string]any{{"daily_cap": 0}, {"daily_cap": 101}, {"max_mb": 0}, {"max_mb": 2001}, {"nope": 1}, {"on": "yes"}} {
		if w := h.do(400, "PUT", "/api/uploads/settings", bad, nil); w.Code != http.StatusBadRequest {
			t.Fatalf("%v: %d", bad, w.Code)
		}
	}
	expect(t, h.do(400, "GET", "/api/uploads/settings", nil, &s), http.StatusOK)
	if s.DailyCap != 3 {
		t.Fatalf("a refused update changed settings: %+v", s)
	}
	// The queue page learns the switch without needing manage_settings.
	var q struct{ Enabled bool }
	expect(t, h.do(200, "GET", "/api/uploads", nil, &q), http.StatusOK)
	if !q.Enabled {
		t.Fatal("enabled should be true")
	}
}

func TestUploadBansListAddAndRemove(t *testing.T) {
	h, _, _ := newUploadHarness(t)
	var list struct{ Bans []uploadBanView }
	expect(t, h.do(300, "GET", "/api/uploads/bans", nil, &list), http.StatusOK)
	if list.Bans == nil || len(list.Bans) != 0 {
		t.Fatalf("an empty list is []: %+v", list)
	}
	var b uploadBanView
	expect(t, h.do(300, "POST", "/api/uploads/bans", map[string]any{"telegram_id": 9, "reason": " spam "}, &b), http.StatusCreated)
	if b.TelegramID != 9 || b.BannedBy != 300 || b.Reason != "spam" {
		t.Fatalf("%+v", b)
	}
	expect(t, h.do(300, "POST", "/api/uploads/bans", map[string]any{"telegram_id": 0}, nil), http.StatusBadRequest)
	expect(t, h.do(300, "POST", "/api/uploads/bans", map[string]any{"telegram_id": 5, "reason": strings.Repeat("x", 201)}, nil), http.StatusBadRequest)
	expect(t, h.do(300, "GET", "/api/uploads/bans", nil, &list), http.StatusOK)
	if len(list.Bans) != 1 || list.Bans[0].TelegramID != 9 {
		t.Fatalf("%+v", list)
	}
	expect(t, h.do(300, "DELETE", "/api/uploads/bans/9", nil, nil), http.StatusNoContent)
	expect(t, h.do(300, "DELETE", "/api/uploads/bans/9", nil, nil), http.StatusNotFound)
	expect(t, h.do(300, "DELETE", "/api/uploads/bans/abc", nil, nil), http.StatusBadRequest)
}

func TestWithoutTheStoreInterfaceThereAreNoUploadRoutes(t *testing.T) {
	h := newHarness(t) // the plain fake store has none of the lane's methods
	expect(t, h.do(100, "GET", "/api/uploads", nil, nil), http.StatusNotFound)
}

func jsonDecode(b []byte, v any) error { return json.Unmarshal(b, v) }

// archived:false alone cannot tell "no storage channel" (normal) from "the copy
// failed" (worth a warning), so the answer carries the state.
func TestApproveSaysWhetherTheStorageCopyWasOffMadeOrFailed(t *testing.T) {
	for _, tc := range []struct {
		name     string
		chat     int64
		fail     bool
		want     string
		archived bool
	}{
		{"no storage channel", 0, false, "off", false},
		{"copied", -100123, false, "ok", true},
		{"channel set but the copy failed", -100123, true, "failed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, uf, mt := newUploadHarness(t)
			h.st.storageChat = tc.chat
			mt.failOpt = tc.fail
			uf.add(upload.Request{TelegramID: 7, Kind: code.KindDocument, FileID: "f", FileUniqueID: "u", FileSize: 5})
			var out struct {
				Archive  string
				Archived bool
			}
			expect(t, h.do(200, "POST", "/api/uploads/1/approve", nil, &out), http.StatusOK)
			if out.Archive != tc.want || out.Archived != tc.archived {
				t.Fatalf("archive=%q archived=%v, want %q %v", out.Archive, out.Archived, tc.want, tc.archived)
			}
		})
	}
}

func TestStatsCarryThePendingUploadsOnlyForAdminsWhoHoldTheQueue(t *testing.T) {
	h, uf, _ := newUploadHarness(t)
	uf.add(upload.Request{TelegramID: 7, Kind: code.KindDocument, FileID: "f", FileUniqueID: "u", FileSize: 5})
	uf.add(upload.Request{TelegramID: 8, Kind: code.KindPhoto, FileID: "g", FileUniqueID: "v", FileSize: 5})
	_ = uf.SaveUploadSettings(context.Background(), upload.Settings{On: true, DailyCap: 5, MaxMB: 50}, 1)
	var st statsView
	expect(t, h.do(200, "GET", "/api/stats", nil, &st), http.StatusOK)
	if st.PendingUploads != 2 || !st.UploadsOn {
		t.Fatalf("codes admin: %+v", st)
	}
	st = statsView{}
	expect(t, h.do(500, "GET", "/api/stats", nil, &st), http.StatusOK) // stats only, no manage_codes
	if st.PendingUploads != 0 || st.UploadsOn {
		t.Fatalf("an admin without manage_codes must not learn the queue: %+v", st)
	}
}
