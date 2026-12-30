package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

type switchStore struct{ *fakeStore }

func (s switchStore) SettingsByKeys(_ context.Context, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for _, k := range keys {
		if v, ok := s.settings[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

var pathVar = regexp.MustCompile(`\{[a-z_]+\}`)

// Every panel write of a switched-off capability is refused; reading and
// removing are not.
func TestASwitchedOffCapabilityTakesNoNewWrite(t *testing.T) {
	h := newHarness(t)
	st := switchStore{h.st}
	h2, err := New(Options{Store: st, Sponsor: h.sp, Key: h.h.key, Instance: instance, Now: h.h.now, Messenger: h.tg})
	if err != nil {
		t.Fatal(err)
	}
	h.h = h2
	sw, err := switches.New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	// The gate is asked directly for routes this fake store does not mount.
	for _, f := range switches.Catalogue {
		for _, s := range switches.List(switches.Surfaces[f.Key]) {
			route, ok := strings.CutPrefix(s, "route:")
			if !ok {
				continue
			}
			method, pattern, _ := strings.Cut(route, " ")
			mux := http.NewServeMux()
			mux.HandleFunc(route, func(http.ResponseWriter, *http.Request) {})
			gate := &Handler{mux: mux, store: h2.store, log: h2.log}
			r := httptest.NewRequest(method, pathVar.ReplaceAllString(pattern, "1"), nil)
			writes := method != http.MethodGet && method != http.MethodDelete
			if gate.routeOff(r) && f.Default {
				t.Errorf("%s refused while %s is untouched", route, f.Key)
			}
			if err := sw.Change(context.Background(), f.Key, features.ValueOff); err != nil {
				t.Fatal(err)
			}
			if gate.routeOff(r) != writes {
				t.Errorf("%s with %s off: refused=%v", route, f.Key, !writes)
			}
			if err := sw.Change(context.Background(), f.Key, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	// And through the real door.
	expect(t, h.do(100, "PUT", "/api/codes/abc", codeUpdate{Title: "x", Enabled: true}, nil), http.StatusOK)
	if err := sw.Change(context.Background(), switches.Password, features.ValueOff); err != nil {
		t.Fatal(err)
	}
	expect(t, h.do(100, "PUT", "/api/codes/abc", codeUpdate{Title: "x", Enabled: true, Password: "secret1"}, nil), http.StatusConflict)
	if err := sw.Change(context.Background(), switches.Codes, features.ValueOff); err != nil {
		t.Fatal(err)
	}
	expect(t, h.do(100, "PUT", "/api/codes/abc", codeUpdate{Title: "y", Enabled: true}, nil), http.StatusConflict)
	expect(t, h.do(100, "GET", "/api/codes/abc", nil, nil), http.StatusOK)
}
