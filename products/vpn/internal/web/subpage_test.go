package web_test

import (
	"bytes"
	"crypto/ed25519"
	"fmt"
	"image"
	pngenc "image/png"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"

	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/web"
)

func (r *rig) raw(user int64, method, path string, body []byte) (int, string) {
	r.t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set(panelv1.HeaderIdentity, r.sign(user))
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestSubPageSettingsLogoPreviewAndPermissions(t *testing.T) {
	r := setup(t)
	out := r.ok(owner, "GET", "/api/subpage", nil)
	if out["style"].(map[string]any)["look"] != "light" || out["has_logo"] != false || out["enabled"] != false {
		t.Fatalf("%v", out)
	}
	r.ok(owner, "PUT", "/api/subpage", map[string]any{"brand": "Acme", "look": "custom", "accent": "#112233", "background": "#fafafa", "foreground": "#101010", "support_url": "https://t.me/acme"})
	for name, body := range map[string]map[string]any{
		"look":        {"look": "neon"},
		"accent":      {"look": "light", "accent": "javascript:1"},
		"support_url": {"look": "light", "support_url": "javascript:alert(1)"},
		"brand":       {"look": "light", "brand": strings.Repeat("x", 41)},
	} {
		got := r.refused(owner, "PUT", "/api/subpage", body, 400, "invalid")
		if got["field"] != name {
			t.Errorf("%s: field %v", name, got["field"])
		}
	}
	r.refused(owner, "PUT", "/api/subpage", map[string]any{"look": "light", "support_url": "http://insecure.example"}, 400, "invalid")

	// logo: a real PNG is re-encoded; junk is refused and changes nothing
	var pb bytes.Buffer
	_ = pngenc.Encode(&pb, image.NewRGBA(image.Rect(0, 0, 500, 500)))
	if code, body := r.raw(owner, "PUT", "/api/subpage/logo", pb.Bytes()); code != 200 || !strings.Contains(body, `"has_logo":true`) {
		t.Fatalf("%d %s", code, body)
	}
	if code, _ := r.raw(owner, "PUT", "/api/subpage/logo", []byte("<svg onload=alert(1)>")); code != 400 {
		t.Fatalf("svg accepted: %d", code)
	}
	if code, _ := r.raw(owner, "PUT", "/api/subpage/logo", make([]byte, 400<<10)); code != 400 {
		t.Fatalf("huge accepted: %d", code)
	}
	p, _ := r.st.SubPage(t.Context())
	cfg, _, err := image.DecodeConfig(bytes.NewReader(p.Logo))
	if err != nil || cfg.Width != 256 || p.Brand != "Acme" {
		t.Fatalf("stored logo %v %v brand %q", cfg, err, p.Brand)
	}

	// preview: the real page, the draft look, the stored logo, nothing saved
	pv := r.ok(owner, "POST", "/api/subpage/preview", map[string]any{"brand": "Draft Co", "look": "night", "lang": "en", "status": "active"})
	html := pv["html"].(string)
	for _, want := range []string{"Draft Co", "How to connect", "data:image/png;base64,", "#0b1220"} {
		if !strings.Contains(html, want) {
			t.Errorf("preview lacks %q", want)
		}
	}
	if strings.Contains(html, "<script") {
		t.Error("the preview runs a script")
	}
	if cur, _ := r.st.SubPage(t.Context()); cur.Brand != "Acme" {
		t.Error("preview saved something")
	}
	if ex := r.ok(owner, "POST", "/api/subpage/preview", map[string]any{"look": "glass", "status": "expired"})["html"].(string); !strings.Contains(ex, "منقضی") {
		t.Error("expired sample")
	}

	r.ok(owner, "DELETE", "/api/subpage/logo", nil)
	if cur, _ := r.st.SubPage(t.Context()); cur.Logo != nil {
		t.Error("logo not removed")
	}

	// permissions: settings for the designer, users for service links
	r.addAdmin(60, admin.Perms{Users: true})
	r.refused(60, "GET", "/api/subpage", nil, 403, "forbidden")
	r.refused(60, "PUT", "/api/subpage", map[string]any{"look": "light"}, 403, "forbidden")
	if code, _ := r.raw(60, "PUT", "/api/subpage/logo", pb.Bytes()); code != 403 {
		t.Errorf("logo without settings: %d", code)
	}
	r.refused(60, "POST", "/api/subpage/preview", map[string]any{"look": "light"}, 403, "forbidden")
	r.refused(0, "GET", "/api/subpage", nil, 403, "")
}

func TestServiceDetailShowsPageLinkAndRotationAndAudit(t *testing.T) {
	r := setup(t)
	pid, f := r.addPanel("marzban")
	v := r.seedSvc(pid, f, "page_one", svcOpt{vol: 10 * gb})
	// the page is off by default: no link, but a token exists for later
	out := r.ok(owner, "GET", fmt.Sprintf("/api/services/%d", v.ID), nil)
	if out["page_url"] != "" {
		t.Fatalf("link without a public address: %v", out["page_url"])
	}
	tok, _ := r.st.SubToken(t.Context(), v.ID)
	if !store.ValidToken(tok) {
		t.Fatal(tok)
	}
	out = r.ok(owner, "POST", fmt.Sprintf("/api/services/%d/page-token", v.ID), nil)
	if _, ok := out["page_url"]; !ok {
		t.Fatal(out)
	}
	if now, _ := r.st.SubToken(t.Context(), v.ID); now == tok {
		t.Fatal("not rotated")
	}
	if got := r.auditActions(fmt.Sprintf("service:%d", v.ID)); !strings.Contains(strings.Join(got, ","), "service.page_token") {
		t.Errorf("audit %v", got)
	}
	r.refused(owner, "POST", "/api/services/99999/page-token", nil, 404, "not_found")
	r.addAdmin(61, admin.Perms{Settings: true})
	r.refused(61, "POST", fmt.Sprintf("/api/services/%d/page-token", v.ID), nil, 403, "forbidden")
	r.refused(owner, "GET", fmt.Sprintf("/api/services/%d/page-qr", v.ID), nil, 404, "not_found") // off: no QR of nothing

}

func TestPageLinkAndQRAppearOnceThePublicPageIsOn(t *testing.T) {
	r := setup(t)
	h, err := web.New(web.Options{Store: r.st, Key: r.priv.Public().(ed25519.PublicKey), Instance: inst, PublicURL: "https://vpn.example.com", PageOn: true,
		Now: func() time.Time { return r.now }})
	if err != nil {
		t.Fatal(err)
	}
	r.h = h
	pid, f := r.addPanel("marzban")
	v := r.seedSvc(pid, f, "page_two", svcOpt{vol: gb})
	out := r.ok(owner, "GET", fmt.Sprintf("/api/services/%d", v.ID), nil)
	tok, _ := r.st.SubToken(t.Context(), v.ID)
	if out["page_url"] != "https://vpn.example.com/s/"+tok {
		t.Fatalf("%v", out["page_url"])
	}
	code, body := r.raw(owner, "GET", fmt.Sprintf("/api/services/%d/page-qr", v.ID), nil)
	if code != 200 || !strings.HasPrefix(body, "\x89PNG") {
		t.Fatalf("qr %d", code)
	}
	if s := r.ok(owner, "GET", "/api/subpage", nil); s["enabled"] != true || s["public_url"] != "https://vpn.example.com" {
		t.Fatalf("%v", s)
	}
	// the panel's own address and account are never part of the admin reply about the page
	if raw := fmt.Sprint(out["page_url"]); strings.Contains(raw, "fake.example") || strings.Contains(raw, "page_two") {
		t.Fatal(raw)
	}
}
