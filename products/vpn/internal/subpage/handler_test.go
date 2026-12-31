package subpage

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/ratelimit"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const (
	tokOK    = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	tokOld   = "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
	panelURL = "https://panel.secret-host.example:8443/sub/SECRETPATH123"
)

type fakeStore struct {
	svc      store.Service
	page     store.SubPage
	panel    store.Panel
	settings map[string]string
}

func (f *fakeStore) ServiceBySubToken(_ context.Context, t string) (store.Service, error) {
	if t == tokOK {
		return f.svc, nil
	}
	return store.Service{}, store.ErrNotFound // unknown, revoked and removed look the same
}
func (f *fakeStore) Panel(context.Context, int) (store.Panel, error)     { return f.panel, nil }
func (f *fakeStore) SubPage(context.Context) (store.SubPage, error)      { return f.page, nil }
func (f *fakeStore) Settings(context.Context) (map[string]string, error) { return f.settings, nil }
func (f *fakeStore) SetPanelCertPin(_ context.Context, _ int, fp string) error {
	f.panel.CertPin = fp
	return nil
}

var now = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

func rig(t *testing.T, fetch Fetcher) (*Handler, *fakeStore) {
	t.Helper()
	exp := now.Add(10*24*time.Hour + time.Hour)
	fs := &fakeStore{svc: store.Service{ID: 7, ProductTitle: "پلن 30 روزه", Status: "active", UsedBytes: 3 << 30, VolumeBytes: 10 << 30,
		ExpiresAt: &exp, SubURL: panelURL, Username: "vpn_secretuser"},
		page: store.SubPage{Brand: "Acme VPN", Look: "night", SupportURL: "https://t.me/acme", Logo: []byte("png")}}
	if fetch == nil {
		fetch = func(context.Context, string, string, bool, string, func(string) error) ([]byte, error) {
			return []byte(base64.StdEncoding.EncodeToString([]byte("vless://u@h.example.com:443?type=ws&security=tls#one\ntrojan://p@t.example.com:443#two"))), nil
		}
	}
	h, err := New(Options{Store: fs, BaseURL: "https://vpn.example.com/", Fetch: fetch, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	return h, fs
}

func get(h http.Handler, path, ua string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	r.RemoteAddr = "203.0.113.5:1234"
	if ua != "" {
		r.Header.Set("User-Agent", ua)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const browser = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Safari/605.1"

func TestWrongTokensAreIdenticalAndEmpty(t *testing.T) {
	h, _ := rig(t, nil)
	var first string
	for _, p := range []string{"/s/" + tokOld, "/s/short", "/s/" + strings.Repeat("!", 32), "/s/" + tokOld + "/feed", "/s/" + tokOld + "/logo", "/nothing", "/"} {
		w := get(h, p, browser)
		if w.Code != 404 {
			t.Fatalf("%s: %d", p, w.Code)
		}
		if first == "" {
			first = w.Body.String()
		}
		if w.Body.String() != first {
			t.Errorf("%s: body differs: %q", p, w.Body.String())
		}
		for _, leak := range []string{"Acme", "vpn_secretuser", "secret-host", "token"} {
			if strings.Contains(w.Body.String(), leak) {
				t.Errorf("leak %q", leak)
			}
		}
	}
}

func TestRevokedTokenStopsWorking(t *testing.T) {
	h, fs := rig(t, nil)
	if get(h, "/s/"+tokOK, browser).Code != 200 {
		t.Fatal("good token refused")
	}
	fs.svc.ID = 0 // the store now answers ErrNotFound for the old token, as after a rotation
	h.Store = &revoked{}
	if w := get(h, "/s/"+tokOK, browser); w.Code != 404 {
		t.Errorf("revoked: %d", w.Code)
	}
	if w := get(h, "/s/"+tokOK+"/feed", "v2rayNG/1.9"); w.Code != 404 {
		t.Errorf("revoked feed: %d", w.Code)
	}
}

type revoked struct{ fakeStore }

func (*revoked) ServiceBySubToken(context.Context, string) (store.Service, error) {
	return store.Service{}, store.ErrNotFound
}

func TestStoreOutageIs503NotNotFound(t *testing.T) {
	h, _ := rig(t, nil)
	h.Store = &broken{}
	if w := get(h, "/s/"+tokOK, browser); w.Code != 503 {
		t.Errorf("%d", w.Code)
	}
}

type broken struct{ fakeStore }

func (*broken) ServiceBySubToken(context.Context, string) (store.Service, error) {
	return store.Service{}, errors.New("db down: password=hunter2")
}

func TestPageForBrowser(t *testing.T) {
	h, _ := rig(t, nil)
	w := get(h, "/s/"+tokOK, browser)
	body := w.Body.String()
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("%d %s", w.Code, w.Header().Get("Content-Type"))
	}
	for _, want := range []string{"Acme VPN", "https://vpn.example.com/s/" + tokOK, "v2rayNG", "Hiddify", "Happ", "Streisand", "FlClash", "Shadowrocket",
		"v2rayng://install-sub/?url=", "happ://add/https://vpn.example.com/s/" + tokOK, "sub://", "clash://install-config", "streisand://import/", "hiddify://import/",
		"3 گیگ", "data:image/png;base64", "/s/" + tokOK + "/logo?v=", `href="https://t.me/acme"`, `dir="rtl"`, "11 روز", "9 دی 1405"} {
		if want == "3 گیگ" {
			want = "3 GB"
		}
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, leak := range []string{"secret-host", "SECRETPATH123", "vpn_secretuser", "8443"} {
		if strings.Contains(body, leak) {
			t.Errorf("page leaks %q", leak)
		}
	}
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("headers: %q", csp)
	}
	nonce := csp[strings.Index(csp, "'nonce-")+7:]
	nonce, _, _ = strings.Cut(nonce, "'")
	if !strings.Contains(body, `nonce="`+nonce+`"`) {
		t.Errorf("script nonce does not match the CSP")
	}
	en := get(h, "/s/"+tokOK+"?lang=en", browser).Body.String()
	if !strings.Contains(en, "How to connect") || !strings.Contains(en, "2026-12-30") || !strings.Contains(en, `<bdi dir="ltr">3 GB</bdi> / <bdi dir="ltr">10 GB</bdi>`) {
		t.Errorf("english page: %s", en[:400])
	}
}

// The feed is our built list (base64 of our lines), never the panel body
// passed through (LAW-BOT-VPN-10).
func TestFeedHeadersAndOurList(t *testing.T) {
	var fetched []string
	h, _ := rig(t, func(_ context.Context, u, ua string, _ bool, _ string, _ func(string) error) ([]byte, error) {
		fetched = append(fetched, u+"|"+ua)
		return []byte("vless://u@h.example.com:443#raw"), nil
	})
	w := get(h, "/s/"+tokOK, "v2rayNG/1.9.0")
	decoded, err := base64.StdEncoding.DecodeString(w.Body.String())
	if w.Code != 200 || err != nil || string(decoded) != "vless://u@h.example.com:443#raw" {
		t.Fatalf("%d %q", w.Code, w.Body.String())
	}
	exp := now.Add(10*24*time.Hour + time.Hour).Unix()
	if got, want := w.Header().Get("Subscription-Userinfo"), "upload=0; download=3221225472; total=10737418240; expire="+itoa(exp); got != want {
		t.Errorf("userinfo %q want %q", got, want)
	}
	title, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(w.Header().Get("Profile-Title"), "base64:"))
	if string(title) != "Acme VPN" || w.Header().Get("Profile-Update-Interval") != "6" ||
		w.Header().Get("Support-Url") != "https://t.me/acme" || w.Header().Get("Profile-Web-Page-URL") != "https://vpn.example.com/s/"+tokOK {
		t.Errorf("headers: %v", w.Header())
	}
	// The panel is asked with a neutral agent, never with the client's, and its address stays inside.
	if len(fetched) != 1 || fetched[0] != panelURL+"|"+fetchAgent {
		t.Errorf("fetched %v", fetched)
	}
	all := ""
	for k, v := range w.Header() {
		all += k + strings.Join(v, ",")
	}
	if strings.Contains(all, "secret-host") || strings.Contains(all, "SECRETPATH") {
		t.Errorf("headers leak the panel: %s", all)
	}
	// a second client within the cache window does not hit the panel again
	get(h, "/s/"+tokOK+"/feed", "Hiddify/2.0")
	if len(fetched) != 1 {
		t.Errorf("not cached: %v", fetched)
	}
}

func TestFeedUnlimitedHasNoTotalOrExpire(t *testing.T) {
	if got := UserInfo(5, 0, nil); got != "upload=0; download=5" {
		t.Errorf("%q", got)
	}
}

func TestClashByFormatAndByAgent(t *testing.T) {
	h, _ := rig(t, nil)
	for name, w := range map[string]*httptest.ResponseRecorder{
		"format": get(h, "/s/"+tokOK+"?format=clash", browser),
		"ua":     get(h, "/s/"+tokOK, "clash-verge/v2.0"),
		"feed":   get(h, "/s/"+tokOK+"/feed?format=clash", "x"),
		"meta":   get(h, "/s/"+tokOK, "mihomo/1.18"),
	} {
		b := w.Body.String()
		if w.Code != 200 || !strings.Contains(b, "proxies:") || !strings.Contains(b, `type: "vless"`) || !strings.Contains(b, `type: "trojan"`) {
			t.Errorf("%s: %d %s", name, w.Code, b)
		}
		if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/yaml") || w.Header().Get("Subscription-Userinfo") == "" {
			t.Errorf("%s: headers %v", name, w.Header())
		}
		if strings.Contains(b, "secret-host") {
			t.Errorf("%s leaks the panel", name)
		}
	}
	if w := get(h, "/s/"+tokOK+"?format=raw", "clash"); strings.Contains(w.Body.String(), "proxies:") {
		t.Errorf("format=raw gave clash")
	}
}

func TestFeedPanelDownDoesNotLeak(t *testing.T) {
	h, _ := rig(t, func(context.Context, string, string, bool, string, func(string) error) ([]byte, error) {
		return nil, errors.New("dial https://panel.secret-host.example:8443: refused; token=abc")
	})
	w := get(h, "/s/"+tokOK+"/feed", "v2rayNG")
	if w.Code != 503 || strings.Contains(w.Body.String(), "secret") || w.Header().Get("Retry-After") == "" {
		t.Errorf("%d %q", w.Code, w.Body.String())
	}
}

func TestStockConfigIsTheFeed(t *testing.T) {
	h, fs := rig(t, func(context.Context, string, string, bool, string, func(string) error) ([]byte, error) {
		t.Fatal("must not fetch")
		return nil, nil
	})
	fs.svc.SubURL = "vless://u@h.example.com:443#stock"
	w := get(h, "/s/"+tokOK+"/feed", "v2rayNG")
	decoded, err := base64.StdEncoding.DecodeString(w.Body.String())
	if err != nil || string(decoded) != fs.svc.SubURL {
		t.Errorf("%q", w.Body.String())
	}
}

func TestLogoRoute(t *testing.T) {
	h, _ := rig(t, nil)
	w := get(h, "/s/"+tokOK+"/logo", browser)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Body.String() != "png" {
		t.Errorf("%d", w.Code)
	}
}

func TestRateLimit(t *testing.T) {
	h, _ := rig(t, nil)
	h.all = ratelimit.New(1, 5, 100, func() time.Time { return now })
	codes := map[int]int{}
	for i := 0; i < 8; i++ {
		codes[get(h, "/s/"+tokOK, browser).Code]++
	}
	if codes[200] != 5 || codes[429] != 3 {
		t.Errorf("codes %v", codes)
	}
	// another client is not affected
	r := httptest.NewRequest("GET", "/s/"+tokOK, nil)
	r.RemoteAddr = "198.51.100.9:1"
	r.Header.Set("User-Agent", browser)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Errorf("other client: %d", w.Code)
	}
}

func TestGuessingTokensIsThrottledHarder(t *testing.T) {
	h, _ := rig(t, nil)
	codes := map[int]int{}
	for i := 0; i < 20; i++ {
		codes[get(h, "/s/"+tokOld, browser).Code]++
	}
	if codes[404] != 8 || codes[429] != 12 {
		t.Errorf("codes %v", codes)
	}
	// the owner of the same address still reaches a real page? Misses do not block valid tokens.
	if w := get(h, "/s/"+tokOK, browser); w.Code != 200 {
		t.Errorf("valid token after misses: %d", w.Code)
	}
}

func TestClientIPComesFromTheEdgeHeader(t *testing.T) {
	h, _ := rig(t, nil)
	h.all = ratelimit.New(0.001, 1, 100, func() time.Time { return now })
	a := get(h, "/s/"+tokOK, browser, "X-Forwarded-For", "9.9.9.9")
	b := get(h, "/s/"+tokOK, browser, "X-Forwarded-For", "8.8.8.8")
	c := get(h, "/s/"+tokOK, browser, "X-Forwarded-For", "1.2.3.4, 9.9.9.9") // appended by the edge: last wins
	if a.Code != 200 || b.Code != 200 || c.Code != 429 {
		t.Errorf("%d %d %d", a.Code, b.Code, c.Code)
	}
}

func TestMethodsAndBodyLeakNothing(t *testing.T) {
	h, _ := rig(t, nil)
	r := httptest.NewRequest("POST", "/s/"+tokOK, strings.NewReader("x"))
	r.RemoteAddr = "203.0.113.7:1"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	b, _ := io.ReadAll(w.Body)
	if w.Code == 200 || strings.Contains(string(b), "Acme") {
		t.Errorf("POST: %d", w.Code)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
