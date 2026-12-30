package web_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/promo/internal/banner"
)

func TestContentIsReadBackAndItsFileKeptOnAnEdit(t *testing.T) {
	r, c := composeRig(t)
	id := r.composed(map[string]any{"name": "a", "text": "one", "kind": "photo"}, []byte("jpg"))

	content := r.ok(uBanners, "GET", path("/api/banners/%d", id), nil)["banner"].(map[string]any)["content"].(map[string]any)
	if content["text"] != "one" || content["media_kind"] != "photo" || len(content["entities"].([]any)) != 0 {
		t.Fatal(content)
	}
	code, out := r.compose(uBanners, "PUT", path("/api/banners/%d/content", id),
		map[string]any{"name": "b", "text": "two", "keep_file": true, "version": 1,
			"buttons": [][]map[string]string{{{"text": "Go", "url": "https://t.me/x"}}}}, nil)
	if code != 200 || len(c.copies) != 1 || c.copies[0].Caption != "two" || !c.copies[0].CaptionSet {
		t.Fatal(code, out, c.copies)
	}
	b, err := r.w.Store.Banner(context.Background(), int32(id))
	if err != nil || b.Content.Media == nil || b.Content.Media.FileID != "big" || b.Content.Text != "two" || b.Main != 102 || b.Name != "b" || b.Buttons[0][0].Text != "Go" {
		t.Fatal(err, b.Content, b.Main)
	}
	rec := r.raw(uBanners, path("/api/banners/%d/file", id))
	if rec.Code != 200 || rec.Body.String() != "bytes of big" || rec.Header().Get("Content-Type") != "image/jpeg" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal(rec.Code, rec.Body.String(), rec.Header())
	}
	if rec = r.raw(uChannels, path("/api/banners/%d/file", id)); rec.Code != 403 {
		t.Fatal("the file needs the banners permission", rec.Code)
	}
}

func TestThereIsNoFileToKeepOrReadOnATextBanner(t *testing.T) {
	r, c := composeRig(t)
	id := r.composed(map[string]any{"name": "a", "text": "one"}, nil)
	code, out := r.compose(uBanners, "PUT", path("/api/banners/%d/content", id),
		map[string]any{"name": "a", "text": "two", "keep_file": true, "version": 1}, nil)
	if code != 400 || out["field"] != "file" || len(c.copies) != 0 {
		t.Fatal(code, out)
	}
	if rec := r.raw(uBanners, path("/api/banners/%d/file", id)); rec.Code != 404 {
		t.Fatal(rec.Code)
	}
}

// Replies are messages of the source chat: another admin's edit would move the
// source and lose them.
func TestContentOfABannerWithRepliesIsOnlyChangedByWhoSentThem(t *testing.T) {
	r, c := composeRig(t)
	b, err := r.w.Store.CreateBanner(context.Background(), owner, 7,
		banner.Spec{Name: "a", StayFullCycle: true, Replies: []banner.ReplySpec{{Message: 8, Minutes: 5}}}, owner)
	if err != nil {
		t.Fatal(err)
	}
	code, out := r.compose(uBanners, "PUT", path("/api/banners/%d/content", int(b.ID)),
		map[string]any{"name": "a", "text": "x", "version": b.Version}, nil)
	if code != 409 || out["error"] != "replies_elsewhere" || len(c.to) != 0 {
		t.Fatal(code, out, c.to)
	}
}
