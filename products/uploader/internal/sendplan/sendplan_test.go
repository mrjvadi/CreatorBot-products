package sendplan_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/sendplan"
)

const (
	token = "7654321:AAH-secret"
	fp    = "0123456789abcdef"
)

type call struct {
	method string
	params map[string]any
}

// botAPI is a fake Bot API (HTTP) recording what the real tg.Client sends, so
// the tests check the actual request bodies, protect_content included.
type botAPI struct {
	mu    sync.Mutex
	calls []call
	next  int
	// fail maps a method (or "method:file_id") to a Telegram error.
	fail map[string]struct {
		code int
		desc string
	}
}

func (f *botAPI) client(t *testing.T) *tg.Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, call{method, p})
		for _, key := range []string{method, method + ":" + str(p["document"]) + str(p["photo"]) + str(p["video"])} {
			if e, ok := f.fail[key]; ok {
				w.WriteHeader(e.code)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": e.code, "description": e.desc})
				return
			}
		}
		f.next++
		var result any = map[string]any{"message_id": f.next, "chat": map[string]any{"id": 1}}
		if method == "sendMediaGroup" {
			var msgs []map[string]any
			for range p["media"].([]any) {
				f.next++
				msgs = append(msgs, map[string]any{"message_id": f.next, "chat": map[string]any{"id": 1}})
			}
			result = msgs
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
	}))
	t.Cleanup(srv.Close)
	c, err := tg.New(token, tg.WithBase(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func (f *botAPI) methods() []string {
	var out []string
	for _, c := range f.calls {
		out = append(out, c.method)
	}
	return out
}

func codeOf(kinds ...code.Kind) code.Code {
	c := code.Code{Slug: "abc"}
	for i, k := range kinds {
		c.Items = append(c.Items, code.Item{Position: i, Kind: k, FileID: "F" + string(rune('a'+i)), FileUniqueID: "U", TokenFingerprint: fp})
	}
	return c
}

func render(c code.Code) code.Rendered {
	return code.Render(code.RenderInput{Code: c, Fingerprint: fp})
}

func TestAnAlbumIsOneRequestAndCarriesProtect(t *testing.T) {
	f := &botAPI{}
	c := codeOf(code.KindPhoto, code.KindVideo, code.KindPhoto)
	c.ProtectContent = true
	c.Items[0].Caption = "hi"
	c.Items[0].CaptionEntities = []code.Entity{{Type: "bold", Offset: 0, Length: 2}}
	c.Items[1].Cover = code.Cover{FileID: "COVER", FileUniqueID: "CU", TokenFingerprint: fp}
	c.Items[1].CaptionAbove = true

	res := sendplan.Send(context.Background(), f.client(t), 1, render(c), nil)
	if res.Err != nil || len(res.IDs) != 3 {
		t.Fatalf("%+v", res)
	}
	if got := f.methods(); len(got) != 1 || got[0] != "sendMediaGroup" {
		t.Fatalf("calls = %v", got)
	}
	p := f.calls[0].params
	if p["protect_content"] != true {
		t.Fatalf("protect_content missing: %+v", p)
	}
	media := p["media"].([]any)
	m0, m1 := media[0].(map[string]any), media[1].(map[string]any)
	if m0["type"] != "photo" || m0["caption_entities"] == nil {
		t.Fatalf("entities lost in the album: %+v", m0)
	}
	if m1["type"] != "video" || m1["cover"] != "COVER" || m1["show_caption_above_media"] != true {
		t.Fatalf("video options lost: %+v", m1)
	}
	if _, has := m0["cover"]; has {
		t.Fatal("a cover on a photo")
	}
}

func TestDocumentAlbumNeverGetsCaptionAbove(t *testing.T) {
	f := &botAPI{}
	c := codeOf(code.KindDocument, code.KindDocument)
	c.Items[0].CaptionAbove = true // stored by mistake; must not be sent
	if res := sendplan.Send(context.Background(), f.client(t), 1, render(c), nil); res.Err != nil {
		t.Fatal(res.Err)
	}
	for _, m := range f.calls[0].params["media"].([]any) {
		if _, has := m.(map[string]any)["show_caption_above_media"]; has {
			t.Fatal("show_caption_above_media sent on a document")
		}
	}
}

func TestSinglesCarryTheirOptionsOnlyWhereTelegramTakesThem(t *testing.T) {
	f := &botAPI{}
	c := codeOf(code.KindVideo, code.KindVoice, code.KindDocument)
	c.ProtectContent = true
	c.Items[0].Cover = code.Cover{FileID: "COVER", FileUniqueID: "CU", TokenFingerprint: fp}
	c.Items[0].CaptionAbove = true
	c.Items[0].Caption = "cap"
	c.Items[2].CaptionAbove = true
	c.Items[2].Caption = "doc"
	if res := sendplan.Send(context.Background(), f.client(t), 1, render(c), nil); res.Err != nil {
		t.Fatal(res.Err)
	}
	if got := strings.Join(f.methods(), ","); got != "sendVideo,sendVoice,sendDocument" {
		t.Fatalf("calls = %s", got)
	}
	v, voice, doc := f.calls[0].params, f.calls[1].params, f.calls[2].params
	if v["cover"] != "COVER" || v["show_caption_above_media"] != true || v["protect_content"] != true {
		t.Fatalf("video: %+v", v)
	}
	if _, has := voice["cover"]; has || voice["protect_content"] != true {
		t.Fatalf("voice: %+v", voice)
	}
	if _, has := doc["show_caption_above_media"]; has {
		t.Fatalf("document: %+v", doc)
	}
}

func TestEntitiesRoundTripFromStoredToRequest(t *testing.T) {
	f := &botAPI{}
	c := codeOf(code.KindDocument)
	c.Items[0].Caption = "bold link"
	c.Items[0].CaptionEntities = []code.Entity{
		{Type: "bold", Offset: 0, Length: 4},
		{Type: "text_link", Offset: 5, Length: 4, URL: "https://t.me/x"},
	}
	if res := sendplan.Send(context.Background(), f.client(t), 1, render(c), nil); res.Err != nil {
		t.Fatal(res.Err)
	}
	ents := f.calls[0].params["caption_entities"].([]any)
	if len(ents) != 2 || ents[1].(map[string]any)["url"] != "https://t.me/x" || ents[0].(map[string]any)["type"] != "bold" {
		t.Fatalf("entities = %+v", ents)
	}
	if _, has := f.calls[0].params["parse_mode"]; has {
		t.Fatal("parse_mode sent with entities")
	}
}

func TestPlainCaptionStaysPlain(t *testing.T) {
	f := &botAPI{}
	c := codeOf(code.KindDocument)
	c.Items[0].Caption = "a < b & c"
	_ = sendplan.Send(context.Background(), f.client(t), 1, render(c), nil)
	p := f.calls[0].params
	if p["caption"] != "a < b & c" || p["parse_mode"] != nil || p["caption_entities"] != nil {
		t.Fatalf("%+v", p)
	}
}

func TestADeadAlbumItemFallsBackOneByOne(t *testing.T) {
	f := &botAPI{fail: map[string]struct {
		code int
		desc string
	}{
		"sendMediaGroup":     {400, "Bad Request: wrong file identifier/HTTP URL specified"},
		"sendDocument:Fb":    {400, "Bad Request: wrong file identifier/HTTP URL specified"},
		"sendDocument:Fbxyz": {400, "unused"},
	}}
	c := codeOf(code.KindDocument, code.KindDocument, code.KindDocument)
	var fellBack []int
	res := sendplan.Send(context.Background(), f.client(t), 1, render(c), func(_ context.Context, it code.Item, err error) (tg.Message, bool) {
		fellBack = append(fellBack, it.Position)
		return tg.Message{MessageID: 900}, true
	})
	if res.Err != nil {
		t.Fatalf("the fallback should have recovered: %v", res.Err)
	}
	if len(fellBack) != 1 || fellBack[0] != 1 {
		t.Fatalf("fallback asked for %v, want only the dead item (position 1)", fellBack)
	}
	if len(res.IDs) != 3 || res.IDs[1] != 900 {
		t.Fatalf("ids = %v", res.IDs)
	}
}

func TestBlockedAndRateLimitStopImmediately(t *testing.T) {
	for _, code403 := range []int{403, 429} {
		f := &botAPI{fail: map[string]struct {
			code int
			desc string
		}{"sendMediaGroup": {code403, "x"}}}
		res := sendplan.Send(context.Background(), f.client(t), 1, render(codeOf(code.KindPhoto, code.KindPhoto)), nil)
		if res.Err == nil || len(f.calls) != 1 {
			t.Fatalf("%d: err=%v calls=%v: the singles retry must not run", code403, res.Err, f.methods())
		}
	}
}

func TestTrailerCarriesTheSignatureWhenTheLastItemCannot(t *testing.T) {
	f := &botAPI{}
	c := codeOf(code.KindPhoto, code.KindSticker)
	c.ProtectContent = true
	r := code.Render(code.RenderInput{Code: c, Fingerprint: fp, Settings: code.DeliverySettings{Signature: "sig {code}", SignatureOn: true}})
	res := sendplan.Send(context.Background(), f.client(t), 1, r, nil)
	if res.Err != nil || len(res.IDs) != 3 {
		t.Fatalf("%+v", res)
	}
	last := f.calls[len(f.calls)-1]
	if last.method != "sendMessage" || last.params["text"] != "sig abc" || last.params["protect_content"] != true {
		t.Fatalf("trailer: %+v", last)
	}
}

func TestPreviewSkipsTheSignatureAndSurvivesAFailingChat(t *testing.T) {
	f := &botAPI{fail: map[string]struct {
		code int
		desc string
	}{}}
	cl := f.client(t)
	c := codeOf(code.KindDocument)
	out := sendplan.Preview(context.Background(), cl, []int64{-1, -2}, c, code.DeliverySettings{Signature: "sig", SignatureOn: true}, fp)
	if len(out) != 2 || out[0].Err != nil || out[1].Err != nil {
		t.Fatalf("%+v", out)
	}
	for _, cl := range f.calls {
		if cl.params["caption"] != nil {
			t.Fatalf("signature in a preview: %+v", cl.params)
		}
	}
}

func TestLinkItemIsAMessageWithAURLButton(t *testing.T) {
	f := &botAPI{}
	link, err := code.NewLinkItem("https://youtu.be/abc", "", "")
	if err != nil {
		t.Fatal(err)
	}
	c := codeOf(code.KindPhoto)
	c.ProtectContent = true
	link.Position = 1
	link.Caption = "قسمت اول"
	c.Items = append(c.Items, link)
	res := sendplan.Send(context.Background(), f.client(t), 1, render(c), nil)
	if res.Err != nil || len(res.IDs) != 2 {
		t.Fatalf("%+v", res)
	}
	got := f.calls[1]
	if got.method != "sendMessage" || got.params["text"] != "قسمت اول" || got.params["protect_content"] != true {
		t.Fatalf("link message: %+v", got)
	}
	kb := got.params["reply_markup"].(map[string]any)["inline_keyboard"].([]any)[0].([]any)[0].(map[string]any)
	if kb["url"] != "https://youtu.be/abc" || kb["text"] != code.LinkTextYouTube {
		t.Fatalf("button: %+v", kb)
	}
}

func TestLinkWithoutACaptionStillSendsText(t *testing.T) {
	f := &botAPI{}
	link, _ := code.NewLinkItem("https://example.com/x", "", "")
	c := code.Code{Slug: "abc", Items: []code.Item{link}}
	if res := sendplan.Send(context.Background(), f.client(t), 1, render(c), nil); res.Err != nil {
		t.Fatal(res.Err)
	}
	if f.calls[0].params["text"] != sendplan.LinkText {
		t.Fatalf("%+v", f.calls[0].params)
	}
}
