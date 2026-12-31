package subpage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/ratelimit"
	"github.com/mrjvadi/products/vpn/internal/store"
)

func TestFetchNeverFollowsARedirectToAnotherServer(t *testing.T) {
	var reached bool
	inner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		_, _ = w.Write([]byte("internal secret"))
	}))
	defer inner.Close()
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/away":
			http.Redirect(w, r, inner.URL, http.StatusFound)
		case "/here":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/big":
			_, _ = w.Write([]byte(strings.Repeat("a", maxFeedBytes+1)))
		default:
			_, _ = w.Write([]byte("vless://ok"))
		}
	}))
	defer panel.Close()
	ctx := context.Background()
	if b, err := httpFetch(ctx, panel.URL+"/away", "x", false, "", nil); err == nil || reached {
		t.Errorf("followed to another server: %q %v", b, err)
	}
	if b, err := httpFetch(ctx, panel.URL+"/here", "x", false, "", nil); err != nil || string(b) != "vless://ok" {
		t.Errorf("same server redirect: %q %v", b, err)
	}
	for _, p := range []string{"/loop", "/big"} {
		if _, err := httpFetch(ctx, panel.URL+p, "x", false, "", nil); err == nil {
			t.Errorf("%s accepted", p)
		}
	}
}

func TestFetchSelfSignedOnlyWhenTheOwnerAllowedIt(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
	defer srv.Close()
	if _, err := httpFetch(context.Background(), srv.URL, "x", false, "", nil); err == nil {
		t.Error("self-signed accepted without the owner's choice")
	}
	var pinned string
	if _, err := httpFetch(context.Background(), srv.URL, "x", true, "", func(fp string) error { pinned = fp; return nil }); err != nil {
		t.Error(err)
	}
	if pinned == "" {
		t.Error("first-use fingerprint was not reported for pinning")
	}
	var got []bool
	h, fs := rig(t, func(_ context.Context, _, _ string, insecure bool, _ string, _ func(string) error) ([]byte, error) {
		got = append(got, insecure)
		return []byte("vless://u@h.example.com:443#a"), nil
	})
	fs.panel = store.Panel{InsecureTLS: true, Host: "panel.secret-host.example:8443"}
	get(h, "/s/"+tokOK+"/feed", "v2rayNG")
	fs.svc.SubURL = "https://elsewhere.example/sub/1" // a new address is not the cached one
	get(h, "/s/"+tokOK+"/feed", "v2rayNG")
	if len(got) != 2 || !got[0] || got[1] {
		t.Errorf("insecure per fetch: %v", got)
	}
}

func TestSelfSignedCoversEveryPortOfThePanelAndNoOtherServer(t *testing.T) {
	p := store.Panel{InsecureTLS: true, Host: "203.0.113.9:2053"}
	for _, c := range []struct {
		name  string
		panel store.Panel
		sub   string
		want  bool
	}{
		{"3x-ui feed on its own port", p, "https://203.0.113.9:2096/sub/x", true},
		{"same port", p, "https://203.0.113.9:2053/sub/x", true},
		{"another server", p, "https://203.0.113.10:2096/sub/x", false},
		{"a longer name that starts alike", store.Panel{InsecureTLS: true, Host: "p.example"}, "https://p.example.evil.test/x", false},
		{"letter case and default port", store.Panel{InsecureTLS: true, Host: "P.example"}, "https://p.example:2096/x", true},
		{"IPv6", store.Panel{InsecureTLS: true, Host: "[2001:db8::1]:2053"}, "https://[2001:db8::1]:2096/x", true},
		{"typed subscription base", store.Panel{InsecureTLS: true, Host: "p.example", SubBaseURL: "https://s.example:1/sub"}, "https://s.example:2/x", true},
		{"no host known", store.Panel{InsecureTLS: true}, "/sub/x", false},
		{"the owner did not allow it", store.Panel{Host: "203.0.113.9:2053"}, "https://203.0.113.9:2096/x", false},
	} {
		if got := SelfSigned(c.panel, c.sub); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestPanelErrorPagesAndRelativeAddressesAreNotPassedOn(t *testing.T) {
	h, fs := rig(t, func(context.Context, string, string, bool, string, func(string) error) ([]byte, error) {
		return []byte("\n<!doctype html><title>Marzban login</title>"), nil
	})
	if w := get(h, "/s/"+tokOK+"/feed", "v2rayNG"); w.Code != 503 || strings.Contains(w.Body.String(), "Marzban") {
		t.Errorf("html: %d %q", w.Code, w.Body.String())
	}
	fs.svc.SubURL = "/sub/SECRET"
	if w := get(h, "/s/"+tokOK+"/feed", "v2rayNG"); w.Code != 503 || strings.Contains(w.Body.String(), "SECRET") {
		t.Errorf("relative: %d %q", w.Code, w.Body.String())
	}
}

func TestInAppBrowsersGetThePageAndIPv6IsCountedBySubnet(t *testing.T) {
	h, _ := rig(t, nil)
	w := get(h, "/s/"+tokOK, "Mozilla/5.0 (iPhone) AppleWebKit MetaIAB Facebook")
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Errorf("in-app browser got %s", w.Header().Get("Content-Type"))
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "[2001:db8:1:2:aaaa::1]:5"
	if got := ratelimit.ClientIP(r); got != "2001:db8:1:2::/64" {
		t.Errorf("%q", got)
	}
}

// Text the owner and the panel typed is escaped, and a bad accent never
// reaches the style attribute.
func TestPageEscapesOwnerText(t *testing.T) {
	h, fs := rig(t, nil)
	fs.page = store.SubPage{Brand: `<script>x()</script>`, Look: LookNight, Accent: `red;}</style>`, SupportURL: "javascript:alert(1)"}
	fs.svc.ProductTitle = `"><img src=x>`
	body := get(h, "/s/"+tokOK, browser).Body.String()
	for _, bad := range []string{"<script>x()", "<img src=x>", "javascript:alert", "red;}"} {
		if strings.Contains(body, bad) {
			t.Errorf("unescaped %q", bad)
		}
	}
}

func TestTextOnTheAccentReads(t *testing.T) {
	for accent, want := range map[string]string{"#2563eb": "#ffffff", "#e11d48": "#ffffff", "#4f9cff": "#0b1220", "#facc15": "#0b1220"} {
		if got := onColor(accent); got != want {
			t.Errorf("%s: %s", accent, got)
		}
	}
}
