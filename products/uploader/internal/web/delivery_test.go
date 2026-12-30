package web

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Lane B routes, against a fake store that implements deliveryStore.

type deliveryFake struct {
	*fakeStore
	set       code.DeliverySettings
	previews  []store.PreviewChat
	delivered int
}

func (d *deliveryFake) DeliverySettings(context.Context) (code.DeliverySettings, error) {
	return d.set, nil
}
func (d *deliveryFake) SaveDeliverySettings(_ context.Context, v code.DeliverySettings) error {
	if err := v.Validate(); err != nil {
		return err2(err)
	}
	d.set = v
	return nil
}
func (d *deliveryFake) CodeDeliveries(context.Context, code.ID) (int, error) { return d.delivered, nil }
func (d *deliveryFake) PreviewChats(context.Context) ([]store.PreviewChat, error) {
	return d.previews, nil
}
func (d *deliveryFake) AddPreviewChat(_ context.Context, chat int64, title string) error {
	if chat == 0 {
		return err2(errString("a preview chat needs a chat id"))
	}
	for i, p := range d.previews {
		if p.ChatID == chat {
			d.previews[i].Title = title
			return nil
		}
	}
	d.previews = append(d.previews, store.PreviewChat{ChatID: chat, Title: title})
	return nil
}
func (d *deliveryFake) RemovePreviewChat(_ context.Context, chat int64) error {
	for i, p := range d.previews {
		if p.ChatID == chat {
			d.previews = append(d.previews[:i], d.previews[i+1:]...)
			return nil
		}
	}
	return store.ErrNotFound
}

type errString string

func (e errString) Error() string { return string(e) }
func err2(err error) error        { return &wrapped{err} }

type wrapped struct{ err error }

func (w *wrapped) Error() string { return w.err.Error() + ": " + store.ErrInvalid.Error() }
func (w *wrapped) Unwrap() error { return store.ErrInvalid }

// sendTG is a Messenger that can also send with options.
type sendTG struct {
	*fakeTG
	files  []string
	groups int
	texts  []string
	failOn map[int64]string
}

func (s *sendTG) SendFileOpts(_ context.Context, chat int64, kind, fileID, _ string, _ tg.SendOpts) (tg.Message, error) {
	if d, bad := s.failOn[chat]; bad {
		return tg.Message{}, &tg.APIError{Code: 400, Description: d}
	}
	s.files = append(s.files, kind+":"+fileID)
	return tg.Message{MessageID: 1}, nil
}
func (s *sendTG) SendMessageOpts(_ context.Context, _ int64, text string, _ tg.SendOpts) (tg.Message, error) {
	s.texts = append(s.texts, text)
	return tg.Message{MessageID: 1}, nil
}
func (s *sendTG) SendMediaGroupExt(_ context.Context, chat int64, m []tg.InputMediaExt, _ bool) ([]tg.Message, error) {
	if d, bad := s.failOn[chat]; bad {
		return nil, &tg.APIError{Code: 400, Description: d}
	}
	s.groups++
	return make([]tg.Message, len(m)), nil
}

type deliveryHarness struct {
	*harness
	ds  *deliveryFake
	snd *sendTG
	req []string // cover requests
}

func newDeliveryHarness(t *testing.T) *deliveryHarness {
	t.Helper()
	h := newHarness(t)
	h.st.admins[300] = admin.Admin{TelegramID: 300, Perms: admin.Perms{ManageSettings: true, ViewStats: true}}
	h.st.admins[400] = admin.Admin{TelegramID: 400, Perms: admin.Perms{ViewStats: true}}
	dh := &deliveryHarness{harness: h, ds: &deliveryFake{fakeStore: h.st}, snd: &sendTG{fakeTG: h.tg, failOn: map[int64]string{}}}
	var err error
	dh.harness.h, err = New(Options{Store: dh.ds, Sponsor: h.sp, Key: h.h.key, Instance: instance, TokenFingerprint: "0123456789abcdef",
		Messenger: dh.snd, Now: h.h.now,
		Ext: map[string]any{ExtCoverRequest: CoverRequester(func(_ context.Context, adm int64, id code.ID, slug code.Slug, pos string) error {
			dh.req = append(dh.req, string(slug)+":"+pos)
			return nil
		})}})
	if err != nil {
		t.Fatal(err)
	}
	// A richer code to work on.
	c := h.st.codes["abc"]
	c.Items = []code.Item{
		{Position: 0, Kind: "photo", FileID: "p0", FileUniqueID: "u", TokenFingerprint: "0123456789abcdef", Caption: "one", CaptionEntities: []code.Entity{{Type: "bold", Offset: 0, Length: 3}}},
		{Position: 1, Kind: "video", FileID: "v1", FileUniqueID: "u", TokenFingerprint: "0123456789abcdef"},
		{Position: 2, Kind: "document", FileID: "d2", FileUniqueID: "u", TokenFingerprint: "ffffffffffffffff"},
	}
	h.st.codes["abc"] = c
	return dh
}

func TestCodeDeliveryViewDescribesTheRender(t *testing.T) {
	h := newDeliveryHarness(t)
	h.ds.delivered = 7
	var v codeDeliveryView
	expect(t, h.do(200, "GET", "/api/codes/abc/delivery", nil, &v), http.StatusOK)
	if v.Delivered != 7 || v.Protect || v.Cap != 0 || !v.CoverViaBot {
		t.Fatalf("%+v", v)
	}
	if len(v.Items) != 3 || !v.Items[0].Formatted || !v.Items[0].CanCaptionAbove || v.Items[2].CanCaptionAbove ||
		!v.Items[1].CanCover || v.Items[0].CanCover || !v.Items[2].Stale || v.Items[0].Stale {
		t.Fatalf("items: %+v", v.Items)
	}
	// photo+video are one album; the document is alone.
	if len(v.Plan) != 2 || !v.Plan[0].Album || len(v.Plan[0].Positions) != 2 || v.Plan[1].Album {
		t.Fatalf("plan: %+v", v.Plan)
	}
	expect(t, h.do(200, "GET", "/api/codes/nope/delivery", nil, nil), http.StatusNotFound)
	expect(t, h.do(0, "GET", "/api/codes/abc/delivery", nil, nil), http.StatusForbidden)
}

func TestPutCodeDeliveryPersistsAndGuards(t *testing.T) {
	h := newDeliveryHarness(t)
	yes := true
	body := map[string]any{"protect": yes, "cap": 50, "items": []map[string]any{{"position": 0, "caption_above": true}}}
	var v codeDeliveryView
	expect(t, h.do(200, "PUT", "/api/codes/abc/delivery", body, &v), http.StatusOK)
	c := h.st.codes["abc"]
	if !c.ProtectContent || c.Gates.MaxTotalDeliveries != 50 || !c.Items[0].CaptionAbove {
		t.Fatalf("not saved: %+v", c)
	}
	if !v.Protect || v.Cap != 50 || !v.Items[0].CaptionAbove {
		t.Fatalf("view: %+v", v)
	}
	// An absent field leaves the value alone.
	expect(t, h.do(200, "PUT", "/api/codes/abc/delivery", map[string]any{"cap": 0}, nil), http.StatusOK)
	if c = h.st.codes["abc"]; !c.ProtectContent || c.Gates.MaxTotalDeliveries != 0 {
		t.Fatalf("partial update: %+v", c)
	}

	// Refusals.
	for name, b := range map[string]any{
		"negative cap":           map[string]any{"cap": -1},
		"caption above document": map[string]any{"items": []map[string]any{{"position": 2, "caption_above": true}}},
		"unknown position":       map[string]any{"items": []map[string]any{{"position": 9, "caption_above": true}}},
		"unknown field":          map[string]any{"protect": true, "nope": 1},
	} {
		if w := h.do(200, "PUT", "/api/codes/abc/delivery", b, nil); w.Code != http.StatusBadRequest {
			t.Fatalf("%s: status %d", name, w.Code)
		}
	}

	// Cover is cleared by the panel.
	c = h.st.codes["abc"]
	c.Items[1].Cover = code.Cover{FileID: "cf", FileUniqueID: "cu", TokenFingerprint: "0123456789abcdef"}
	h.st.codes["abc"] = c
	expect(t, h.do(200, "PUT", "/api/codes/abc/delivery", map[string]any{"items": []map[string]any{{"position": 1, "clear_cover": true}}}, nil), http.StatusOK)
	if h.st.codes["abc"].Items[1].Cover.IsSet() {
		t.Fatal("cover not cleared")
	}
}

func TestPutCodeDeliveryNeedsManageCodes(t *testing.T) {
	h := newDeliveryHarness(t)
	for _, user := range []int64{300, 400} { // settings-only and stats-only admins
		expect(t, h.do(user, "PUT", "/api/codes/abc/delivery", map[string]any{"protect": true}, nil), http.StatusForbidden)
		expect(t, h.do(user, "POST", "/api/codes/abc/delivery/cover", map[string]any{}, nil), http.StatusForbidden)
		expect(t, h.do(user, "POST", "/api/codes/abc/preview", nil, nil), http.StatusForbidden)
	}
	if h.st.codes["abc"].ProtectContent {
		t.Fatal("a refused request changed the code")
	}
}

func TestCoverRequest(t *testing.T) {
	h := newDeliveryHarness(t)
	one := 1
	expect(t, h.do(200, "POST", "/api/codes/abc/delivery/cover", map[string]any{"position": one}, nil), http.StatusOK)
	expect(t, h.do(200, "POST", "/api/codes/abc/delivery/cover", map[string]any{}, nil), http.StatusOK)
	if strings.Join(h.req, ",") != "abc:2,abc:all" { // 1-based for the bot
		t.Fatalf("requests = %v", h.req)
	}
	if len(h.tg.sent) != 2 || h.tg.sent[0] != 200 {
		t.Fatalf("the admin must be asked in the bot: %v", h.tg.sent)
	}
	// Not a video.
	expect(t, h.do(200, "POST", "/api/codes/abc/delivery/cover", map[string]any{"position": 0}, nil), http.StatusBadRequest)
	// No videos at all.
	c := h.st.codes["abc"]
	c.Items = c.Items[:1]
	h.st.codes["abc"] = c
	expect(t, h.do(200, "POST", "/api/codes/abc/delivery/cover", map[string]any{}, nil), http.StatusBadRequest)
}

func TestCoverRequestUnavailableWithoutTheHostWiring(t *testing.T) {
	h := newDeliveryHarness(t)
	h2, _ := New(Options{Store: h.ds, Sponsor: h.sp, Key: h.h.key, Instance: instance, Messenger: h.snd, Now: h.h.now})
	h.h = h2
	expect(t, h.do(200, "POST", "/api/codes/abc/delivery/cover", map[string]any{}, nil), http.StatusServiceUnavailable)
	var v codeDeliveryView
	expect(t, h.do(200, "GET", "/api/codes/abc/delivery", nil, &v), http.StatusOK)
	if v.CoverViaBot {
		t.Fatal("the view promises a cover flow that is not wired")
	}
}

func TestDeliverySettingsRoundTripAndPermissions(t *testing.T) {
	h := newDeliveryHarness(t)
	expect(t, h.do(200, "GET", "/api/settings/delivery", nil, nil), http.StatusForbidden) // manage_codes is not manage_settings
	expect(t, h.do(200, "PUT", "/api/settings/delivery", map[string]any{}, nil), http.StatusForbidden)

	body := map[string]any{
		"signature": "via {code}", "signature_on": true, "remove_links": true,
		"default_protect": true, "default_autodelete_seconds": 15,
		"warn_text": "{sec}", "warn_off": false, "warn_keep": true,
	}
	var v deliverySettingsView
	expect(t, h.do(300, "PUT", "/api/settings/delivery", body, &v), http.StatusOK)
	if !v.SignatureOn || v.DefaultAutoDeleteSeconds == nil || *v.DefaultAutoDeleteSeconds != 15 || !v.WarnKeep || v.DefaultWarnText == "" {
		t.Fatalf("%+v", v)
	}
	var got deliverySettingsView
	expect(t, h.do(300, "GET", "/api/settings/delivery", nil, &got), http.StatusOK)
	if got.Signature != "via {code}" || !got.RemoveLinks || !got.DefaultProtect || got.MaxSignature != code.MaxSignatureLen {
		t.Fatalf("%+v", got)
	}

	bad := map[string]any{"default_autodelete_min": 5000}
	w := h.do(300, "PUT", "/api/settings/delivery", bad, nil)
	expect(t, w, http.StatusBadRequest)
	if !strings.Contains(w.Body.String(), "172800 seconds") {
		t.Fatalf("the reason must be shown: %s", w.Body.String())
	}
	if h.ds.set.DefaultAutoDeleteSeconds != 15 {
		t.Fatal("a refused save changed the settings")
	}
	expect(t, h.do(300, "PUT", "/api/settings/delivery", map[string]any{"nope": 1}, nil), http.StatusBadRequest)
}

func TestPreviewChatsRoutes(t *testing.T) {
	h := newDeliveryHarness(t)
	expect(t, h.do(400, "GET", "/api/previews", nil, nil), http.StatusForbidden)
	expect(t, h.do(200, "POST", "/api/previews", map[string]any{"chat_id": -1001}, nil), http.StatusForbidden) // codes-only cannot add
	var list []previewChatView
	expect(t, h.do(300, "POST", "/api/previews", map[string]any{"chat_id": -1001, "title": "Main"}, &list), http.StatusOK)
	if len(list) != 1 || list[0].Title != "Main" {
		t.Fatalf("%+v", list)
	}
	expect(t, h.do(300, "POST", "/api/previews", map[string]any{"chat_id": 0}, nil), http.StatusBadRequest)
	expect(t, h.do(200, "GET", "/api/previews", nil, &list), http.StatusOK) // codes admins may list
	expect(t, h.do(200, "DELETE", "/api/previews/-1001", nil, nil), http.StatusForbidden)
	expect(t, h.do(300, "DELETE", "/api/previews/-1001", nil, nil), http.StatusNoContent)
	expect(t, h.do(300, "DELETE", "/api/previews/-1001", nil, nil), http.StatusNotFound)
	expect(t, h.do(300, "DELETE", "/api/previews/abc", nil, nil), http.StatusBadRequest)
}

func TestPreviewSend(t *testing.T) {
	h := newDeliveryHarness(t)
	expect(t, h.do(200, "POST", "/api/codes/abc/preview", nil, nil), http.StatusBadRequest) // none set up
	_ = h.ds.AddPreviewChat(context.Background(), -1001, "A")
	_ = h.ds.AddPreviewChat(context.Background(), -1002, "B")
	h.snd.failOn[-1002] = "Bad Request: not enough rights to send"
	var res []previewResultView
	expect(t, h.do(200, "POST", "/api/codes/abc/preview", nil, &res), http.StatusOK)
	if len(res) != 2 || !res[0].OK || res[1].OK || !strings.Contains(res[1].Error, "not enough rights") {
		t.Fatalf("%+v", res)
	}
	if h.snd.groups != 1 || len(h.snd.files) != 1 {
		t.Fatalf("chat A should get the album and the document: groups=%d files=%v", h.snd.groups, h.snd.files)
	}
	// An empty code.
	c := h.st.codes["abc"]
	c.Items = nil
	h.st.codes["abc"] = c
	expect(t, h.do(200, "POST", "/api/codes/abc/preview", nil, nil), http.StatusBadRequest)
}

func TestPreviewUnavailableWithAMessengerThatCannotSendFiles(t *testing.T) {
	h := newHarness(t) // fakeTG: SendMessage only
	h.st.admins[100] = admin.Admin{TelegramID: 100, IsOwner: true, Perms: admin.All()}
	ds := &deliveryFake{fakeStore: h.st}
	_ = ds.AddPreviewChat(context.Background(), -1, "x")
	h2, _ := New(Options{Store: ds, Sponsor: h.sp, Key: h.h.key, Instance: instance, Messenger: h.tg, Now: h.h.now})
	h.h = h2
	expect(t, h.do(100, "POST", "/api/codes/abc/preview", nil, nil), http.StatusServiceUnavailable)
}
