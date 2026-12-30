package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/secretbox"

	"github.com/mrjvadi/products/promo/internal/helper"
	"github.com/mrjvadi/products/promo/internal/helper/helpertest"
	"github.com/mrjvadi/products/promo/internal/worldtest"
)

// fakeComposer is the bot sending a preview to the admin.
type fakeComposer struct {
	mu      sync.Mutex
	next    int64
	to      []int64
	uploads []tg.Upload
	opts    []tg.SendOpts
	copies  []tg.CopyOpts
}

func (f *fakeComposer) SendMessageOpts(_ context.Context, chat int64, text string, o tg.SendOpts) (tg.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	f.to, f.opts = append(f.to, chat), append(f.opts, o)
	return tg.Message{MessageID: f.next, Text: text}, nil
}

func (f *fakeComposer) SendUpload(_ context.Context, chat int64, u tg.Upload) (tg.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	f.to, f.uploads = append(f.to, chat), append(f.uploads, u)
	return tg.Message{MessageID: f.next, Photo: []tg.FileRef{{FileID: "small"}, {FileID: "big"}}}, nil
}

func (f *fakeComposer) CopyMessage(_ context.Context, chat, _, _ int64, o tg.CopyOpts) (tg.MessageID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	f.to, f.copies = append(f.to, chat), append(f.copies, o)
	return tg.MessageID{MessageID: f.next}, nil
}

func (f *fakeComposer) DownloadFile(_ context.Context, fileID string, _ int64) ([]byte, error) {
	return []byte("bytes of " + fileID), nil
}

func composeRig(t *testing.T) (*rig, *fakeComposer) {
	t.Helper()
	r := bannerRig(t)
	c := &fakeComposer{next: 100}
	r.h.Composer = c
	return r, c
}

func (r *rig) compose(user int64, method, path string, banner any, file []byte) (int, map[string]any) {
	r.t.Helper()
	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	b, _ := json.Marshal(banner)
	_ = m.WriteField("banner", string(b))
	if file != nil {
		w, _ := m.CreateFormFile("file", "f")
		_, _ = w.Write(file)
	}
	_ = m.Close()
	req := httptest.NewRequest(method, path, &body)
	req.Header.Set("Content-Type", m.FormDataContentType())
	tok, err := panelv1.Sign(r.priv, panelv1.Identity{Instance: "promo", TelegramID: user, IssuedAt: r.now, ExpiresAt: r.now.Add(time.Minute)})
	if err != nil {
		r.t.Fatal(err)
	}
	req.Header.Set(panelv1.HeaderIdentity, tok)
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (r *rig) composed(banner map[string]any, file []byte) int {
	r.t.Helper()
	code, out := r.compose(uBanners, "POST", "/api/banners/compose", banner, file)
	if code != 201 {
		r.t.Fatal(code, out)
	}
	return int(out["banner"].(map[string]any)["id"].(float64))
}

func TestABannerIsWrittenInThePanelAndPreviewedToWhoWritesIt(t *testing.T) {
	r, c := composeRig(t)
	id := r.composed(map[string]any{"name": "new", "text": "hi 👍", "premium": true,
		"entities": []map[string]any{{"type": "custom_emoji", "offset": 3, "length": 2, "custom_emoji_id": "5368324170671202286"}},
		"buttons":  [][]map[string]string{{{"text": "Go", "url": "https://t.me/x", "style": "primary", "icon_custom_emoji_id": "77"}}}}, nil)
	if len(c.to) != 1 || c.to[0] != uBanners || c.opts[0].ReplyMarkup.InlineKeyboard[0][0].IconCustomEmojiID != "77" {
		t.Fatalf("%+v", c)
	}
	b, err := r.w.Store.Banner(context.Background(), int32(id))
	if err != nil {
		t.Fatal(err)
	}
	if b.Source != uBanners || b.Main != 101 || !b.Content.HasCustomEmoji() || b.Buttons[0][0].Style != "primary" {
		t.Fatalf("%+v", b)
	}
	code, out := r.compose(uBanners, "PUT", path("/api/banners/%d/content", id),
		map[string]any{"name": "new", "text": "cap", "kind": "photo", "version": b.Version}, []byte("jpg"))
	if code != 200 {
		t.Fatal(code, out)
	}
	b, _ = r.w.Store.Banner(context.Background(), int32(id))
	if !b.Content.Caption || b.Content.Media == nil || b.Content.Media.FileID != "big" || b.Main != 102 {
		t.Fatalf("%+v", b.Content)
	}
	if code, out = r.compose(uBanners, "PUT", path("/api/banners/%d/content", id), map[string]any{"name": "new", "text": "x", "version": 1}, nil); code != 409 {
		t.Fatal("a stale editor", code, out)
	}
}

func TestAComposedBannerIsCheckedBeforeAnythingIsSent(t *testing.T) {
	r, c := composeRig(t)
	for name, in := range map[string]struct {
		body  map[string]any
		file  []byte
		field string
	}{
		"empty":     {map[string]any{"name": "a"}, nil, "text"},
		"no name":   {map[string]any{"text": "t"}, nil, "name"},
		"kind":      {map[string]any{"name": "a", "kind": "sticker"}, []byte("x"), "kind"},
		"url":       {map[string]any{"name": "a", "text": "t", "buttons": [][]map[string]string{{{"text": "a", "url": "javascript:1"}}}}, nil, "buttons"},
		"style":     {map[string]any{"name": "a", "text": "t", "buttons": [][]map[string]string{{{"text": "a", "url": "https://t.me/x", "style": "loud"}}}}, nil, "buttons"},
		"too large": {map[string]any{"name": "a", "kind": "photo"}, []byte(strings.Repeat("x", posterv1.MaxMediaSize+1)), "file"},
		"unknown":   {map[string]any{"name": "a", "text": "t", "url": "https://evil"}, nil, "banner"},
	} {
		code, out := r.compose(uBanners, "POST", "/api/banners/compose", in.body, in.file)
		if code != 400 || out["field"] != in.field {
			t.Fatal(name, code, out)
		}
	}
	if code, _ := r.compose(uChannels, "POST", "/api/banners/compose", map[string]any{"name": "a", "text": "t"}, nil); code != 403 {
		t.Fatal("needs the banners permission", code)
	}
	if len(c.to) != 0 {
		t.Fatal("nothing may be sent for a refused banner", c.to)
	}
}

func TestWithNoHelperServiceTheRoutesSayUnavailable(t *testing.T) {
	r := bannerRig(t)
	out := r.ok(uBanners, "GET", "/api/helper", nil)
	if out["available"] != false || len(out["helpers"].([]any)) != 0 || len(out["chats"].([]any)) != 0 {
		t.Fatal(out)
	}
	r.refused(uBanners, "POST", "/api/helper/check", map[string]any{"chat_id": -100}, 501, "unavailable")
	r.refused(uBanners, "DELETE", "/api/helper/posts/-100/5", nil, 501, "unavailable")
	r.refused(uNone, "GET", "/api/helper", nil, 403, "")
}

func helperRig(t *testing.T) (*rig, *helpertest.Service) {
	t.Helper()
	conn := helpertest.Broker(t)
	svc := helpertest.Serve(t, conn)
	r, _ := composeRig(t)
	box, err := secretbox.New(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	cl := helper.NewClient(conn, helpertest.Instance, r.w.Store, box, worldtest.Quiet())
	if !cl.Ensure(context.Background(), helpertest.Identity) {
		t.Fatal("not enrolled")
	}
	r.h.Helper = helper.NewEngine(cl, nil, func(context.Context) bool { return true }, worldtest.Quiet())
	return r, svc
}

func TestABannerIsPublishedByAHelperRecordedAndDeleted(t *testing.T) {
	r, svc := helperRig(t)
	id := r.composed(map[string]any{"name": "now", "text": "hi"}, nil)
	p := path("/api/helper/banners/%d/publish", id)
	r.refused(uBanners, "POST", p, map[string]any{"chat_id": -100}, 400, "invalid")
	r.refused(uBanners, "POST", p, map[string]any{"request_id": "a", "chat_id": 5}, 400, "invalid")
	out := r.ok(uBanners, "POST", p, map[string]any{"request_id": "a", "chat_id": -100})
	if out["message_id"].(float64) != 501 || svc.Posts[0].RequestID != "now:a" || svc.Posts[0].Content.Text != "hi" {
		t.Fatal(out, svc.Posts)
	}
	items := r.ok(uBanners, "GET", "/api/helper/posts", nil)["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["banner_id"].(float64) != float64(id) {
		t.Fatal(items)
	}
	r.ok(uBanners, "DELETE", "/api/helper/posts/-100/501", nil)
	if len(svc.Deleted) != 1 || len(r.ok(uBanners, "GET", "/api/helper/posts", nil)["items"].([]any)) != 0 {
		t.Fatal("the post must be deleted and forgotten", svc.Deleted)
	}
}
