package panel

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/downloader/internal/ads"
	"github.com/mrjvadi/products/downloader/internal/bus"
	"github.com/mrjvadi/products/downloader/internal/cache"
	"github.com/mrjvadi/products/downloader/internal/domain"
	"github.com/mrjvadi/products/downloader/internal/payments"
	"github.com/mrjvadi/products/downloader/internal/queue"
	"github.com/mrjvadi/products/downloader/internal/quota"
	"github.com/mrjvadi/products/downloader/internal/resolver"
	"github.com/mrjvadi/products/downloader/internal/service"
	"github.com/mrjvadi/products/downloader/internal/store"
)

func newPanel(t *testing.T) (*Panel, http.Handler) {
	t.Helper()
	sh := service.NewShared(store.New(), quota.New(),
		queue.New(queue.Config{Workers: 1, Capacity: 10}),
		cache.NewMediaCache(time.Hour, 10), cache.NewFileIDCache(),
		resolver.NewMock(), &bus.Mock{})
	t.Cleanup(sh.Queue.Close)
	svc := service.New("inst-a", domain.PlanFree, sh,
		payments.NewFake(nil), &ads.Mock{Allowed: true})
	p := New(svc, map[string]Session{
		"good-token":    {InstanceID: "inst-a", ExpiresAt: time.Now().Add(time.Hour), CSRF: "csrf-1"},
		"expired-token": {InstanceID: "inst-a", ExpiresAt: time.Now().Add(-time.Hour), CSRF: "csrf-1"},
		"other-token":   {InstanceID: "inst-b", ExpiresAt: time.Now().Add(time.Hour), CSRF: "csrf-1"},
	})
	return p, p.Handler()
}

func req(h http.Handler, method, path, token, csrf, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if csrf != "" {
		r.Header.Set("X-Panel-CSRF", csrf)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAuthFailClosed(t *testing.T) {
	_, h := newPanel(t)
	if w := req(h, "GET", "/api/stats", "", "", ""); w.Code != 401 {
		t.Fatalf("no token: %d", w.Code)
	}
	if w := req(h, "GET", "/api/stats", "expired-token", "", ""); w.Code != 401 {
		t.Fatalf("expired token: %d", w.Code)
	}
	if w := req(h, "GET", "/api/stats", "other-token", "", ""); w.Code != 403 {
		t.Fatalf("other instance token: %d", w.Code)
	}
	if w := req(h, "GET", "/api/stats?instance_id=inst-b", "good-token", "", ""); w.Code != 403 {
		t.Fatalf("cross-instance query: %d", w.Code)
	}
	if w := req(h, "GET", "/api/stats", "good-token", "", ""); w.Code != 200 {
		t.Fatalf("good token: %d %s", w.Code, w.Body)
	}
}

func TestCSRFAndFreeAdsCannotBeDisabled(t *testing.T) {
	p, h := newPanel(t)
	body := `{"ForceJoin":false,"AdsEnabled":false,"MaxFileMB":50}`
	if w := req(h, "POST", "/api/settings", "good-token", "", body); w.Code != 403 {
		t.Fatalf("missing csrf: %d", w.Code)
	}
	if w := req(h, "POST", "/api/settings", "good-token", "csrf-1", body); w.Code != 200 {
		t.Fatalf("save settings: %d %s", w.Code, w.Body)
	}
	s := p.Svc.Shared.Store.Settings("inst-a")
	if !s.AdsEnabled || !s.ForceJoin {
		t.Fatal("free instance disabled mandatory ads/force-join via panel")
	}
	if s.MaxFileMB != 50 {
		t.Fatal("legitimate setting not saved")
	}
}

func TestPagesAndPlansAPI(t *testing.T) {
	_, h := newPanel(t)
	for _, path := range []string{"/", "/users", "/plans", "/settings", "/blocklist", "/ads"} {
		if w := req(h, "GET", path+"?lang=fa", "good-token", "", ""); w.Code != 200 ||
			!strings.Contains(w.Body.String(), `dir="rtl"`) {
			t.Fatalf("page %s fa: %d", path, w.Code)
		}
		if w := req(h, "GET", path+"?lang=en", "good-token", "", ""); w.Code != 200 ||
			!strings.Contains(w.Body.String(), `dir="ltr"`) {
			t.Fatalf("page %s en: %d", path, w.Code)
		}
	}
	w := req(h, "POST", "/api/plans", "good-token", "csrf-1",
		`{"tier":"pro","monthly_milli_ton":700}`)
	if w.Code != 200 {
		t.Fatalf("set plan: %d %s", w.Code, w.Body)
	}
	w = req(h, "GET", "/api/plans", "good-token", "", "")
	if !strings.Contains(w.Body.String(), "700") {
		t.Fatalf("plan price not updated: %s", w.Body)
	}
	// Invalid price rejected.
	if w := req(h, "POST", "/api/plans", "good-token", "csrf-1",
		`{"tier":"pro","monthly_milli_ton":-5}`); w.Code != 400 {
		t.Fatalf("negative price: %d", w.Code)
	}
}
