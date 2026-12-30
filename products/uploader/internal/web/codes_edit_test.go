package web

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// ── fakes for the authoring routes ─────────────────────────────────────────

// editStore is the fake store plus the authoring capabilities, which the real
// store has and a plain fakeStore does not (so the routes degrade there).
type editStore struct {
	*fakeStore
	slugs    []string // slugs NextFreeSlug hands out, in order
	numbers  store.CodeDeliveries
	failSave error
}

func (e *editStore) SaveCode(ctx context.Context, c code.Code) error {
	if e.failSave != nil {
		return e.failSave
	}
	if old, ok := e.codes[c.Slug]; ok && old.ID != c.ID {
		return store.ErrConflict
	}
	return e.fakeStore.SaveCode(ctx, c)
}

func (e *editStore) NextFreeSlug(_ context.Context, prefix string) (code.Slug, error) {
	s := "rnd"
	if len(e.slugs) > 0 {
		s, e.slugs = e.slugs[0], e.slugs[1:]
	}
	return code.Slug(prefix + s), nil
}

func (e *editStore) RenameCode(_ context.Context, id code.ID, to code.Slug) error {
	c, ok := e.byID(id)
	if !ok {
		return store.ErrNotFound
	}
	if _, taken := e.codes[to]; taken {
		return store.ErrConflict
	}
	delete(e.codes, c.Slug)
	c.Slug = to
	e.codes[to] = c
	return nil
}

func (e *editStore) byID(id code.ID) (code.Code, bool) {
	for _, c := range e.codes {
		if c.ID == id {
			return c, true
		}
	}
	return code.Code{}, false
}

func (e *editStore) RemoveItem(_ context.Context, id code.ID, pos int) error {
	c, ok := e.byID(id)
	if !ok || pos >= len(c.Items) {
		return store.ErrNotFound
	}
	c.Items = append(append([]code.Item(nil), c.Items[:pos]...), c.Items[pos+1:]...)
	for i := range c.Items {
		c.Items[i].Position = i
	}
	e.codes[c.Slug] = c
	return nil
}

func (e *editStore) ReorderItems(_ context.Context, id code.ID, order []int) error {
	c, ok := e.byID(id)
	if !ok {
		return store.ErrNotFound
	}
	if len(order) != len(c.Items) {
		return fmt.Errorf("store: reorder items: the code has %d files, the new order lists %d: %w", len(c.Items), len(order), store.ErrInvalid)
	}
	seen := map[int]bool{}
	items := make([]code.Item, len(order))
	for i, p := range order {
		if p < 0 || p >= len(order) || seen[p] {
			return fmt.Errorf("store: reorder items: not a permutation of the current positions: %w", store.ErrInvalid)
		}
		seen[p] = true
		items[i] = c.Items[p]
		items[i].Position = i
	}
	c.Items = items
	e.codes[c.Slug] = c
	return nil
}

func (e *editStore) SetItemCaption(_ context.Context, id code.ID, pos int, caption string) error {
	c, ok := e.byID(id)
	if !ok || pos >= len(c.Items) {
		return store.ErrNotFound
	}
	c.Items = append([]code.Item(nil), c.Items...)
	c.Items[pos].Caption = caption
	e.codes[c.Slug] = c
	return nil
}

func (e *editStore) DeliveriesForCode(_ context.Context, _ code.ID, days int) (store.CodeDeliveries, error) {
	d := e.numbers
	d.Daily = make([]store.DayCount, days)
	for i := range d.Daily {
		d.Daily[i] = store.DayCount{Day: time.Date(2026, 9, 1+i, 0, 0, 0, 0, time.UTC)}
	}
	return d, nil
}

// CodesPage pages by position in slug order; the cursor is the next offset.
func (e *editStore) CodesPage(_ context.Context, query, after string, limit int) (store.CodesPageResult, error) {
	var all []code.Code
	for _, c := range e.codes {
		if query == "" || strings.Contains(string(c.Slug), strings.ToLower(query)) || strings.Contains(strings.ToLower(c.Title), strings.ToLower(query)) {
			all = append(all, c)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Slug < all[j].Slug })
	start := 0
	if after != "" {
		n, err := strconv.Atoi(after)
		if err != nil {
			return store.CodesPageResult{}, store.ErrInvalid
		}
		start = n
	}
	if limit <= 0 {
		limit = 30
	}
	res := store.CodesPageResult{Total: len(all)}
	end := min(start+limit, len(all))
	if start < len(all) {
		res.Codes = all[start:end]
	}
	if end < len(all) {
		res.Next = strconv.Itoa(end)
	}
	return res, nil
}

type fakeBridge struct {
	waiting map[int64]code.Slug
	err     error
}

func (f *fakeBridge) Request(_ context.Context, user int64, _ code.ID, slug code.Slug) error {
	if f.err != nil {
		return f.err
	}
	f.waiting[user] = slug
	return nil
}
func (f *fakeBridge) Waiting(_ context.Context, user int64, slug code.Slug) (bool, error) {
	return f.waiting[user] == slug, nil
}
func (f *fakeBridge) Cancel(_ context.Context, user int64) error { delete(f.waiting, user); return nil }

// fileTG is a Messenger that can also send files.
type fileTG struct {
	messages []int64
	files    []string // chat:kind:file_id:caption
	failWith error
	blocked  bool
}

func (f *fileTG) SendMessage(_ context.Context, chat int64, _ string, _ *tg.InlineKeyboardMarkup) (tg.Message, error) {
	if f.blocked {
		return tg.Message{}, &tg.APIError{Code: 403, Description: "Forbidden: bot was blocked by the user"}
	}
	f.messages = append(f.messages, chat)
	return tg.Message{MessageID: 1}, nil
}
func (f *fileTG) SendFile(_ context.Context, chat int64, kind, fileID, caption string) (tg.Message, error) {
	if f.blocked {
		return tg.Message{}, &tg.APIError{Code: 403, Description: "Forbidden: bot was blocked by the user"}
	}
	if f.failWith != nil {
		return tg.Message{}, f.failWith
	}
	f.files = append(f.files, fmt.Sprintf("%d:%s:%s:%s", chat, kind, fileID, caption))
	return tg.Message{MessageID: 1}, nil
}

type editRig struct {
	*harness
	es     *editStore
	bridge *fakeBridge
	files  *fileTG
}

// newEditRig is the standard harness with the authoring capabilities wired.
func newEditRig(t *testing.T) *editRig {
	t.Helper()
	base := newHarness(t)
	es := &editStore{fakeStore: base.st}
	// More admins: one with only manage_codes, one with only view_stats.
	base.st.admins[300] = admin.Admin{TelegramID: 300, Perms: admin.Perms{ManageCodes: true}}
	base.st.admins[400] = admin.Admin{TelegramID: 400, Perms: admin.Perms{ViewStats: true}}
	br := &fakeBridge{waiting: map[int64]code.Slug{}}
	ft := &fileTG{}
	h, err := New(Options{Store: es, Sponsor: base.sp, Key: base.h.key, Instance: instance, TokenFingerprint: "fp-current-token",
		Messenger: ft, Now: base.h.now, Ext: map[string]any{ExtAttach: br}})
	if err != nil {
		t.Fatal(err)
	}
	base.h = h
	// A three-file code to edit.
	c, _ := code.New("id-three", "three", "Three", 100, base.now)
	for i, name := range []string{"A", "B", "C"} {
		c.Items = append(c.Items, code.Item{Position: i, Kind: "document", FileID: name, FileUniqueID: "u" + name, TokenFingerprint: "fp-current-token", Caption: "cap " + name})
	}
	base.st.codes["three"] = c
	return &editRig{harness: base, es: es, bridge: br, files: ft}
}

func captions(c codeView) string {
	var out []string
	for _, it := range c.ItemList {
		out = append(out, it.Caption)
	}
	return strings.Join(out, ",")
}

// ── create ─────────────────────────────────────────────────────────────────

func TestCreateACodeWithAGivenSlug(t *testing.T) {
	r := newEditRig(t)
	var got createdCode
	expect(t, r.do(100, "POST", "/api/codes", map[string]any{"slug": " MY-Code ", "title": "Hello"}, &got), http.StatusCreated)
	if got.Slug != "my-code" || got.Title != "Hello" || got.Items != 0 || got.Attach != nil {
		t.Fatalf("got %+v", got)
	}
	saved := r.st.codes["my-code"]
	if saved.CreatedBy != 100 || !saved.Enabled || saved.ID == "" {
		t.Fatalf("saved %+v", saved)
	}
	// The title defaults to the slug.
	expect(t, r.do(100, "POST", "/api/codes", map[string]any{"slug": "plain"}, &got), http.StatusCreated)
	if got.Title != "plain" {
		t.Fatalf("title %q", got.Title)
	}
	expect(t, r.do(100, "POST", "/api/codes", map[string]any{"slug": "my-code"}, nil), http.StatusConflict)
	expect(t, r.do(100, "POST", "/api/codes", map[string]any{"slug": "bad slug!"}, nil), http.StatusBadRequest)
	expect(t, r.do(100, "POST", "/api/codes", map[string]any{"slug": "x", "title": strings.Repeat("ب", 201)}, nil), http.StatusBadRequest)
	expect(t, r.do(100, "POST", "/api/codes", map[string]any{"slug": "x", "extra": 1}, nil), http.StatusBadRequest)
}

func TestCreateARandomCodeUsesThePrefix(t *testing.T) {
	r := newEditRig(t)
	r.st.settings["code_prefix"] = "ux_"
	r.es.slugs = []string{"abc12345"}
	var got createdCode
	expect(t, r.do(100, "POST", "/api/codes", map[string]any{}, &got), http.StatusCreated)
	if got.Slug != "ux_abc12345" || got.Title != "ux_abc12345" {
		t.Fatalf("got %+v", got)
	}
}

func TestCreateCanStartAttachingAndTellsTheAdmin(t *testing.T) {
	r := newEditRig(t)
	var got createdCode
	expect(t, r.do(200, "POST", "/api/codes", map[string]any{"slug": "fresh", "attach": true}, &got), http.StatusCreated)
	if got.Attach == nil || !got.Attach.Waiting || !got.Attach.Notified || !got.Attach.Available {
		t.Fatalf("attach %+v", got.Attach)
	}
	if r.bridge.waiting[200] != "fresh" || len(r.files.messages) != 1 || r.files.messages[0] != 200 {
		t.Fatalf("bridge %v, messages %v", r.bridge.waiting, r.files.messages)
	}
	// An admin who never started the bot: the code is made, the panel is told.
	r.files.blocked = true
	expect(t, r.do(200, "POST", "/api/codes", map[string]any{"slug": "fresh2", "attach": true}, &got), http.StatusCreated)
	if got.Attach == nil || !got.Attach.Waiting || got.Attach.Notified {
		t.Fatalf("attach %+v", got.Attach)
	}
}

func TestCreateNeedsManageCodes(t *testing.T) {
	r := newEditRig(t)
	expect(t, r.do(400, "POST", "/api/codes", map[string]any{"slug": "nope"}, nil), http.StatusForbidden)
	expect(t, r.do(0, "POST", "/api/codes", map[string]any{"slug": "nope"}, nil), http.StatusForbidden)
	if _, ok := r.st.codes["nope"]; ok {
		t.Fatal("a forbidden create saved something")
	}
}

// ── list ───────────────────────────────────────────────────────────────────

func TestListIsPagedAndSearchedOnTheServer(t *testing.T) {
	r := newEditRig(t)
	for i := 0; i < 7; i++ {
		c, _ := code.New(code.ID(fmt.Sprintf("id%d", i)), code.Slug(fmt.Sprintf("item-%d", i)), "T", 100, r.now)
		r.st.codes[c.Slug] = c
	}
	var p1, p2 codePageView
	expect(t, r.do(100, "GET", "/api/codes?limit=5", nil, &p1), http.StatusOK)
	if len(p1.Items) != 5 || p1.Next == "" || p1.Total != 9 { // 7 + abc + three
		t.Fatalf("page 1: %+v", p1)
	}
	expect(t, r.do(100, "GET", "/api/codes?limit=5&after="+p1.Next, nil, &p2), http.StatusOK)
	if len(p2.Items) != 4 || p2.Next != "" {
		t.Fatalf("page 2: %+v", p2)
	}
	var hit codePageView
	expect(t, r.do(100, "GET", "/api/codes?q=item-3", nil, &hit), http.StatusOK)
	if len(hit.Items) != 1 || hit.Items[0].Slug != "item-3" || hit.Total != 1 {
		t.Fatalf("search: %+v", hit)
	}
	expect(t, r.do(100, "GET", "/api/codes?after=garbage", nil, nil), http.StatusBadRequest)
	// A view-only admin may list.
	expect(t, r.do(400, "GET", "/api/codes", nil, nil), http.StatusOK)
}

func TestListKeepsTheOldShapeForAStoreWithoutPaging(t *testing.T) {
	h := newHarness(t) // plain fakeStore
	var list []codeView
	expect(t, h.do(100, "GET", "/api/codes", nil, &list), http.StatusOK)
	if len(list) != 1 {
		t.Fatalf("got %+v", list)
	}
}

// ── attach ─────────────────────────────────────────────────────────────────

func TestAttachRequestStatusAndCancel(t *testing.T) {
	r := newEditRig(t)
	var st attachStatusView
	expect(t, r.do(200, "GET", "/api/codes/three/attach-status", nil, &st), http.StatusOK)
	if st.Waiting || !st.Available || st.Items != 3 {
		t.Fatalf("before: %+v", st)
	}
	var res attachResult
	expect(t, r.do(200, "POST", "/api/codes/three/items/attach-request", nil, &res), http.StatusOK)
	if !res.Waiting || !res.Notified {
		t.Fatalf("request: %+v", res)
	}
	expect(t, r.do(200, "GET", "/api/codes/three/attach-status", nil, &st), http.StatusOK)
	if !st.Waiting {
		t.Fatalf("after: %+v", st)
	}
	// Waiting is per admin: another admin is not waiting for this code.
	expect(t, r.do(100, "GET", "/api/codes/three/attach-status", nil, &st), http.StatusOK)
	if st.Waiting {
		t.Fatal("one admin's wait leaked to another")
	}
	expect(t, r.do(200, "DELETE", "/api/codes/three/items/attach-request", nil, nil), http.StatusNoContent)
	expect(t, r.do(200, "GET", "/api/codes/three/attach-status", nil, &st), http.StatusOK)
	if st.Waiting {
		t.Fatal("still waiting after cancel")
	}

	expect(t, r.do(200, "POST", "/api/codes/nope/items/attach-request", nil, nil), http.StatusNotFound)
	expect(t, r.do(400, "POST", "/api/codes/three/items/attach-request", nil, nil), http.StatusForbidden)
	expect(t, r.do(400, "GET", "/api/codes/three/attach-status", nil, nil), http.StatusForbidden)
	expect(t, r.do(400, "DELETE", "/api/codes/three/items/attach-request", nil, nil), http.StatusForbidden)
}

func TestAttachIsUnavailableWithoutABridge(t *testing.T) {
	h := newHarness(t) // no Ext
	h.st.admins[200] = admin.Admin{TelegramID: 200, Perms: admin.Perms{ManageCodes: true}}
	expect(t, h.do(200, "POST", "/api/codes/abc/items/attach-request", nil, nil), http.StatusServiceUnavailable)
	var st attachStatusView
	expect(t, h.do(200, "GET", "/api/codes/abc/attach-status", nil, &st), http.StatusOK)
	if st.Available {
		t.Fatal("reported available without a bridge")
	}
}

// ── items ──────────────────────────────────────────────────────────────────

func TestReorderCaptionAndRemove(t *testing.T) {
	r := newEditRig(t)
	var v codeView
	expect(t, r.do(200, "PUT", "/api/codes/three/items/order", map[string]any{"order": []int{2, 0, 1}}, &v), http.StatusOK)
	if captions(v) != "cap C,cap A,cap B" || v.ItemList[0].Position != 0 {
		t.Fatalf("after reorder: %+v", v.ItemList)
	}
	expect(t, r.do(200, "PUT", "/api/codes/three/items/1", map[string]any{"caption": "New one"}, &v), http.StatusOK)
	if captions(v) != "cap C,New one,cap B" {
		t.Fatalf("after caption: %s", captions(v))
	}
	expect(t, r.do(200, "DELETE", "/api/codes/three/items/0", nil, &v), http.StatusOK)
	if captions(v) != "New one,cap B" || v.Items != 2 {
		t.Fatalf("after remove: %s", captions(v))
	}
}

func TestItemEditsRefuseBadInputAndChangeNothing(t *testing.T) {
	r := newEditRig(t)
	for _, order := range [][]int{{0, 1}, {0, 0, 1}, {0, 1, 5}, {}} {
		expect(t, r.do(200, "PUT", "/api/codes/three/items/order", map[string]any{"order": order}, nil), http.StatusBadRequest)
	}
	expect(t, r.do(200, "PUT", "/api/codes/three/items/9", map[string]any{"caption": "x"}, nil), http.StatusNotFound)
	expect(t, r.do(200, "DELETE", "/api/codes/three/items/9", nil, nil), http.StatusNotFound)
	expect(t, r.do(200, "DELETE", "/api/codes/three/items/-1", nil, nil), http.StatusNotFound)
	expect(t, r.do(200, "DELETE", "/api/codes/three/items/abc", nil, nil), http.StatusNotFound)
	expect(t, r.do(200, "PUT", "/api/codes/nope/items/0", map[string]any{"caption": "x"}, nil), http.StatusNotFound)
	expect(t, r.do(200, "PUT", "/api/codes/three/items/0", map[string]any{"caption": "x", "extra": 1}, nil), http.StatusBadRequest)
	var v codeView
	expect(t, r.do(200, "GET", "/api/codes/three", nil, &v), http.StatusOK)
	if captions(v) != "cap A,cap B,cap C" {
		t.Fatalf("a refused edit changed the code: %s", captions(v))
	}
}

func TestItemEditsNeedManageCodes(t *testing.T) {
	r := newEditRig(t)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"PUT", "/api/codes/three/items/order", map[string]any{"order": []int{2, 1, 0}}},
		{"PUT", "/api/codes/three/items/0", map[string]any{"caption": "x"}},
		{"DELETE", "/api/codes/three/items/0", nil},
		{"POST", "/api/codes/three/send-me", nil},
		{"PUT", "/api/codes/three/slug", map[string]any{"slug": "renamed"}},
		{"PUT", "/api/settings/code-prefix", map[string]any{"prefix": "x"}},
	} {
		expect(t, r.do(400, c.method, c.path, c.body, nil), http.StatusForbidden) // view_stats only
		expect(t, r.do(0, c.method, c.path, c.body, nil), http.StatusForbidden)   // no token
	}
	var v codeView
	expect(t, r.do(100, "GET", "/api/codes/three", nil, &v), http.StatusOK)
	if captions(v) != "cap A,cap B,cap C" {
		t.Fatalf("a forbidden edit changed the code: %s", captions(v))
	}
}

// ── send me ────────────────────────────────────────────────────────────────

func TestSendMeSendsToTheAskingAdminOnly(t *testing.T) {
	r := newEditRig(t)
	// A password and a cap must not matter: the admin is checking their work.
	c := r.st.codes["three"]
	c.Gates.PasswordHash = make([]byte, 32)
	c.Gates.MaxDownloadsPerUser = 1
	c.Items[2].TokenFingerprint = "an-old-token"
	r.st.codes["three"] = c

	var out sendMeView
	expect(t, r.do(200, "POST", "/api/codes/three/send-me", nil, &out), http.StatusOK)
	if out.Sent != 2 || out.Skipped != 1 || out.Failed != 0 {
		t.Fatalf("got %+v", out)
	}
	if len(r.files.files) != 2 || r.files.files[0] != "200:document:A:cap A" || r.files.files[1] != "200:document:B:cap B" {
		t.Fatalf("sent %v", r.files.files)
	}
}

func TestSendMeFailureModes(t *testing.T) {
	r := newEditRig(t)
	r.st.codes["empty"], _ = code.New("id-empty", "empty", "E", 100, r.now)
	expect(t, r.do(100, "POST", "/api/codes/empty/send-me", nil, nil), http.StatusBadRequest)
	expect(t, r.do(100, "POST", "/api/codes/nope/send-me", nil, nil), http.StatusNotFound)

	r.files.blocked = true // the admin never pressed Start
	w := r.do(100, "POST", "/api/codes/three/send-me", nil, nil)
	expect(t, w, http.StatusConflict)

	// A messenger that cannot send files.
	plain := newHarness(t)
	expect(t, plain.do(100, "POST", "/api/codes/abc/send-me", nil, nil), http.StatusNotImplemented)
}

// ── stats ──────────────────────────────────────────────────────────────────

func TestCodeStatsNeedViewStatsAndCarryRealNumbers(t *testing.T) {
	r := newEditRig(t)
	c := r.st.codes["three"]
	c.Gates.RequireMembership = []int64{-100}
	r.st.codes["three"] = c
	r.st.lockStats = map[int64]store.LockStats{-100: {Sent: 5, Joined: 4, Inside: 3}}
	r.es.numbers = store.CodeDeliveries{Total: 12, UniqueUsers: 7, Last24h: 2, Last7d: 6, Last30d: 11, LastAt: r.now}

	var v codeNumbersView
	expect(t, r.do(400, "GET", "/api/codes/three/stats?days=5", nil, &v), http.StatusOK)
	if v.Total != 12 || v.UniqueUsers != 7 || v.Last24h != 2 || v.Last7d != 6 || v.Last30d != 11 || v.LastAt == nil || v.FirstAt != nil {
		t.Fatalf("got %+v", v)
	}
	if len(v.Daily) != 5 || v.Daily[0].Day != "2026-09-01" {
		t.Fatalf("daily %+v", v.Daily)
	}
	if len(v.Locks) != 1 || v.Locks[0].Stats == nil || v.Locks[0].Stats.Left != 1 {
		t.Fatalf("locks %+v", v.Locks)
	}
	expect(t, r.do(300, "GET", "/api/codes/three/stats", nil, nil), http.StatusForbidden) // manage_codes alone is not enough
	expect(t, r.do(0, "GET", "/api/codes/three/stats", nil, nil), http.StatusForbidden)
	expect(t, r.do(100, "GET", "/api/codes/nope/stats", nil, nil), http.StatusNotFound)
}

// ── prefix ─────────────────────────────────────────────────────────────────

func TestCodePrefix(t *testing.T) {
	r := newEditRig(t)
	var p prefixBody
	expect(t, r.do(400, "GET", "/api/settings/code-prefix", nil, &p), http.StatusOK) // anyone who is an admin may read
	if p.Prefix != "" {
		t.Fatalf("got %q", p.Prefix)
	}
	expect(t, r.do(200, "PUT", "/api/settings/code-prefix", map[string]any{"prefix": " UX_ "}, &p), http.StatusOK)
	if p.Prefix != "ux_" || r.st.settings["code_prefix"] != "ux_" {
		t.Fatalf("got %q / %q", p.Prefix, r.st.settings["code_prefix"])
	}
	for _, bad := range []string{"has space", "a/b", "ü", strings.Repeat("a", 21)} {
		expect(t, r.do(200, "PUT", "/api/settings/code-prefix", map[string]any{"prefix": bad}, nil), http.StatusBadRequest)
	}
	if r.st.settings["code_prefix"] != "ux_" {
		t.Fatal("a refused prefix replaced the stored one")
	}
	expect(t, r.do(200, "PUT", "/api/settings/code-prefix", map[string]any{"prefix": ""}, &p), http.StatusOK)
	if r.st.settings["code_prefix"] != "" {
		t.Fatal("not cleared")
	}
}

func TestRenameACode(t *testing.T) {
	r := newEditRig(t)
	var v codeView
	expect(t, r.do(200, "PUT", "/api/codes/three/slug", map[string]any{"slug": " New-Name "}, &v), http.StatusOK)
	if v.Slug != "new-name" || v.Items != 3 {
		t.Fatalf("got %+v", v)
	}
	if _, ok := r.st.codes["three"]; ok {
		t.Fatal("the old slug still exists")
	}
	expect(t, r.do(200, "GET", "/api/codes/three", nil, nil), http.StatusNotFound)
	expect(t, r.do(200, "PUT", "/api/codes/new-name/slug", map[string]any{"slug": "abc"}, nil), http.StatusConflict)
	expect(t, r.do(200, "PUT", "/api/codes/new-name/slug", map[string]any{"slug": "bad slug"}, nil), http.StatusBadRequest)
	expect(t, r.do(200, "PUT", "/api/codes/nope/slug", map[string]any{"slug": "x"}, nil), http.StatusNotFound)
	// Renaming to itself changes nothing and is not an error.
	expect(t, r.do(200, "PUT", "/api/codes/new-name/slug", map[string]any{"slug": "new-name"}, &v), http.StatusOK)
}

func (e *editStore) AddItem(_ context.Context, id code.ID, it code.Item) (int, error) {
	c, ok := e.byID(id)
	if !ok {
		return 0, store.ErrNotFound
	}
	it.Position = len(c.Items)
	c.Items = append(append([]code.Item(nil), c.Items...), it)
	e.codes[c.Slug] = c
	return it.Position, nil
}

func TestAddALinkItemFromThePanel(t *testing.T) {
	r := newEditRig(t)
	path := "/api/codes/three/items/link"
	var v codeView
	expect(t, r.do(200, "POST", path, map[string]any{"url": "https://youtu.be/abc?si=1", "caption": "Episode 1"}, &v), http.StatusOK)
	last := v.ItemList[len(v.ItemList)-1]
	if last.Kind != "link" || last.URL != "https://youtu.be/abc?si=1" || last.ButtonText != code.LinkTextYouTube || last.Caption != "Episode 1" || last.Stale {
		t.Fatalf("link item: %+v", last)
	}
	expect(t, r.do(200, "POST", path, map[string]any{"url": "https://example.com/course", "text": "Open course"}, &v), http.StatusOK)
	if got := v.ItemList[len(v.ItemList)-1]; got.ButtonText != "Open course" {
		t.Fatalf("explicit text: %+v", got)
	}
	// Only https, nothing that runs code; and only with manage_codes.
	for _, bad := range []string{"http://youtu.be/x", "javascript:alert(1)", "youtu.be/x", ""} {
		expect(t, r.do(200, "POST", path, map[string]any{"url": bad}, nil), http.StatusBadRequest)
	}
	expect(t, r.do(400, "POST", path, map[string]any{"url": "https://youtu.be/x"}, nil), http.StatusForbidden)
	expect(t, r.do(200, "POST", "/api/codes/nope/items/link", map[string]any{"url": "https://youtu.be/x"}, nil), http.StatusNotFound)
}
