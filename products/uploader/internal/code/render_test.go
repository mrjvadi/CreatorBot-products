package code_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/uploader/internal/code"
)

const rfp = "0123456789abcdef"

func items(kinds ...code.Kind) []code.Item {
	var out []code.Item
	for i, k := range kinds {
		out = append(out, code.Item{Position: i, Kind: k, FileID: "F" + string(rune('a'+i)), FileUniqueID: "U", TokenFingerprint: rfp})
	}
	return out
}

func render(kinds ...code.Kind) code.Rendered {
	return code.Render(code.RenderInput{Code: code.Code{Slug: "abc", Items: items(kinds...)}, Fingerprint: rfp})
}

func shape(r code.Rendered) []int {
	var out []int
	for _, p := range r.Plans {
		n := len(p.Items)
		if !p.Album {
			n = -n
		}
		out = append(out, n)
	}
	return out
}

func TestRenderAlbumSplitting(t *testing.T) {
	ph := code.KindPhoto
	cases := []struct {
		name  string
		kinds []code.Kind
		want  []int // positive: album of n; negative: single
	}{
		{"one is a single", []code.Kind{ph}, []int{-1}},
		{"two photos are an album", []code.Kind{ph, ph}, []int{2}},
		{"ten is one album", []code.Kind{ph, ph, ph, ph, ph, ph, ph, ph, ph, ph}, []int{10}},
		{"eleven is ten and one", []code.Kind{ph, ph, ph, ph, ph, ph, ph, ph, ph, ph, ph}, []int{10, -1}},
		{"photo and video mix", []code.Kind{ph, code.KindVideo, ph}, []int{3}},
		{"documents never mix with a photo", []code.Kind{code.KindDocument, code.KindDocument, ph}, []int{2, -1}},
		{"audio only with audio", []code.Kind{code.KindAudio, code.KindAudio, code.KindDocument, code.KindDocument}, []int{2, 2}},
		{"voice sticker video note animation alone", []code.Kind{code.KindVoice, code.KindSticker, code.KindVideoNote, code.KindAnimation}, []int{-1, -1, -1, -1}},
		{"a voice splits two runs of photos", []code.Kind{ph, ph, code.KindVoice, ph, ph}, []int{2, -1, 2}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := shape(render(c.kinds...)); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("shape = %v, want %v", got, c.want)
			}
		})
	}
}

func TestRenderKeepsOrder(t *testing.T) {
	r := render(code.KindPhoto, code.KindPhoto, code.KindVoice, code.KindDocument)
	var ids []string
	for _, p := range r.Plans {
		for _, it := range p.Items {
			ids = append(ids, it.FileID)
		}
	}
	if !reflect.DeepEqual(ids, []string{"Fa", "Fb", "Fc", "Fd"}) {
		t.Fatalf("order changed: %v", ids)
	}
}

func TestRenderCaptionEntitiesProtectAndAbove(t *testing.T) {
	its := items(code.KindPhoto, code.KindDocument)
	its[0].Caption = "hello"
	its[0].CaptionEntities = []code.Entity{{Type: "bold", Offset: 0, Length: 5}}
	its[0].CaptionAbove = true
	its[1].CaptionAbove = true // not allowed on a document
	r := code.Render(code.RenderInput{Code: code.Code{Items: its, ProtectContent: true}, Fingerprint: rfp})
	if !r.Protect {
		t.Fatal("protect_content lost")
	}
	p0 := r.Plans[0].Items[0]
	if p0.Caption != "hello" || len(p0.Entities) != 1 || !p0.CaptionAbove {
		t.Fatalf("photo: %+v", p0)
	}
	if r.Plans[1].Items[0].CaptionAbove {
		t.Fatal("caption-above kept on a document")
	}
}

func TestRenderCoverOnlyOnVideoWithTheRunningToken(t *testing.T) {
	its := items(code.KindVideo, code.KindPhoto, code.KindVideo)
	good := code.Cover{FileID: "C1", FileUniqueID: "CU", TokenFingerprint: rfp}
	its[0].Cover = good
	its[1].Cover = good // a photo has no cover
	its[2].Cover = code.Cover{FileID: "C2", FileUniqueID: "CU", TokenFingerprint: "ffffffffffffffff"}
	r := code.Render(code.RenderInput{Code: code.Code{Items: its}, Fingerprint: rfp})
	var covers []string
	for _, p := range r.Plans {
		for _, it := range p.Items {
			covers = append(covers, it.Cover)
		}
	}
	if !reflect.DeepEqual(covers, []string{"C1", "", ""}) {
		t.Fatalf("covers = %q", covers)
	}
}

func TestRenderSignature(t *testing.T) {
	its := items(code.KindPhoto, code.KindPhoto)
	its[1].Caption = "end"
	s := code.DeliverySettings{Signature: "{code} has {count} files, {downloads} taken", SignatureOn: true}
	r := code.Render(code.RenderInput{Code: code.Code{Slug: "xyz", Items: its}, Settings: s, Downloads: 7})
	got := r.Plans[0].Items[1].Caption
	if got != "end\n\nxyz has 2 files, 7 taken" {
		t.Fatalf("caption = %q", got)
	}
	if r.Plans[0].Items[0].Caption != "" {
		t.Fatal("signature must go on the LAST item only")
	}

	if r := code.Render(code.RenderInput{Code: code.Code{Slug: "xyz", Items: its}, Settings: code.DeliverySettings{Signature: "x"}}); r.Plans[0].Items[1].Caption != "end" {
		t.Fatal("signature added while switched off")
	}
	if r := code.Render(code.RenderInput{Code: code.Code{Slug: "xyz", Items: its}, Settings: s, NoSignature: true}); r.Plans[0].Items[1].Caption != "end" {
		t.Fatal("signature added to a preview")
	}
}

func TestRenderSignatureNeverLost(t *testing.T) {
	s := code.DeliverySettings{Signature: "sig", SignatureOn: true}

	// The last item is a sticker: it cannot hold a caption.
	r := code.Render(code.RenderInput{Code: code.Code{Items: items(code.KindPhoto, code.KindSticker)}, Settings: s})
	if r.Trailer != "sig" {
		t.Fatalf("trailer = %q", r.Trailer)
	}

	// The caption is already at the limit.
	its := items(code.KindPhoto)
	its[0].Caption = strings.Repeat("a", code.MaxCaptionUnits)
	r = code.Render(code.RenderInput{Code: code.Code{Items: its}, Settings: s})
	if r.Trailer != "sig" || r.Plans[0].Items[0].Caption != its[0].Caption {
		t.Fatalf("overflow: trailer %q, caption len %d", r.Trailer, len(r.Plans[0].Items[0].Caption))
	}
}

func TestRenderSignatureKeepsEntityOffsets(t *testing.T) {
	its := items(code.KindPhoto)
	its[0].Caption = "😀 bold"
	its[0].CaptionEntities = []code.Entity{{Type: "bold", Offset: 3, Length: 4}}
	r := code.Render(code.RenderInput{Code: code.Code{Items: its}, Settings: code.DeliverySettings{Signature: "s", SignatureOn: true}})
	e := r.Plans[0].Items[0].Entities
	if len(e) != 1 || e[0].Offset != 3 || e[0].Length != 4 {
		t.Fatalf("entities moved: %+v", e)
	}
}

func TestRenderClampsLongCaption(t *testing.T) {
	its := items(code.KindDocument)
	its[0].Caption = strings.Repeat("x", 1100)
	its[0].CaptionEntities = []code.Entity{{Type: "bold", Offset: 1000, Length: 100}, {Type: "bold", Offset: 1050, Length: 5}}
	p := code.Render(code.RenderInput{Code: code.Code{Items: its}}).Plans[0].Items[0]
	if len(p.Caption) != code.MaxCaptionUnits {
		t.Fatalf("caption not clamped: %d", len(p.Caption))
	}
	if len(p.Entities) != 1 || p.Entities[0].Length != 24 {
		t.Fatalf("entities not clamped: %+v", p.Entities)
	}
}

func TestDefaultsApplyToNewCodesOnly(t *testing.T) {
	s := code.DeliverySettings{DefaultProtect: true, DefaultAutoDeleteSeconds: 5}
	c := s.ApplyDefaults(code.Code{})
	if !c.ProtectContent || c.Gates.AutoDeleteAfter != 5*time.Second {
		t.Fatalf("%+v", c)
	}
	keep := code.Code{}
	keep.Gates.AutoDeleteAfter = time.Hour
	if got := s.ApplyDefaults(keep); got.Gates.AutoDeleteAfter != time.Hour {
		t.Fatal("default overrode an explicit auto-delete")
	}
	if got := (code.DeliverySettings{}).ApplyDefaults(code.Code{}); got.ProtectContent || got.Gates.AutoDeleteAfter != 0 {
		t.Fatal("zero settings changed a code")
	}
}

func TestDeliverySettingsValidate(t *testing.T) {
	bad := []code.DeliverySettings{
		{Signature: strings.Repeat("a", code.MaxSignatureLen+1)},
		{WarnText: strings.Repeat("a", code.MaxWarnTextLen+1)},
		{DefaultAutoDeleteSeconds: -1},
		{DefaultAutoDeleteSeconds: code.MaxAutoDeleteSeconds + 1},
	}
	for i, s := range bad {
		if s.Validate() == nil {
			t.Fatalf("case %d accepted", i)
		}
	}
	if err := (code.DeliverySettings{DefaultAutoDeleteSeconds: code.MaxAutoDeleteSeconds}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestWarnMessage(t *testing.T) {
	if got := (code.DeliverySettings{}).WarnMessage(5*time.Second, "5 ثانیه"); !strings.Contains(got, "5 ثانیه") || strings.Contains(got, "{") {
		t.Fatalf("default: %q", got)
	}
	s := code.DeliverySettings{WarnText: "{sec}s / {min}m / {time}"}
	if got := s.WarnMessage(90*time.Second, "x"); got != "90s / 2m / x" {
		t.Fatalf("custom: %q", got)
	}
}

func TestStripLinks(t *testing.T) {
	cases := []struct {
		name string
		in   string
		ents []code.Entity
		want string
		wEnt []code.Entity
	}{
		{"plain url", "see https://example.com now", nil, "see  now", nil},
		{"mention and tme", "ask @bob or t.me/chan", nil, "ask  or ", nil},
		{"entity shifts", "go to https://x.io bold", []code.Entity{{Type: "bold", Offset: 19, Length: 4}}, "go to  bold", []code.Entity{{Type: "bold", Offset: 7, Length: 4}}},
		{"text_link keeps words", "click here", []code.Entity{{Type: "text_link", Offset: 0, Length: 5, URL: "https://x"}, {Type: "bold", Offset: 6, Length: 4}}, "click here", []code.Entity{{Type: "bold", Offset: 6, Length: 4}}},
		{"url entity text removed", "a b c", []code.Entity{{Type: "url", Offset: 2, Length: 1}}, "a  c", nil},
		{"emoji before link", "😀 www.x.com ok", []code.Entity{{Type: "italic", Offset: 13, Length: 2}}, "😀  ok", []code.Entity{{Type: "italic", Offset: 4, Length: 2}}},
		{"entity eaten whole", "x @bob", []code.Entity{{Type: "bold", Offset: 2, Length: 4}}, "x ", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ents := code.StripLinks(c.in, c.ents)
			if got != c.want || !reflect.DeepEqual(ents, c.wEnt) {
				t.Fatalf("got %q %+v, want %q %+v", got, ents, c.want, c.wEnt)
			}
		})
	}
}
