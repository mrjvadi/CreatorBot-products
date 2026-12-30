package web

import (
	"context"
	"net/http"
	"testing"
)

// widgetStore is a lane's narrow interface: only a store that has it gets the
// route.
type widgetStore interface {
	Widgets(ctx context.Context) ([]string, error)
}

type storeWithWidgets struct{ *fakeStore }

func (storeWithWidgets) Widgets(context.Context) ([]string, error) { return []string{"w1"}, nil }

func init() {
	registrars = append(registrars, func(h *Handler, mux *http.ServeMux) {
		ws, ok := storeAs[widgetStore](h)
		if !ok {
			return
		}
		mux.HandleFunc("GET /api/registrytest/widgets", func(w http.ResponseWriter, r *http.Request) {
			if !h.require(w, r, "manage_settings") {
				return
			}
			got, _ := ws.Widgets(r.Context())
			if token, ok := ext[string](h, "token"); ok {
				got = append(got, token)
			}
			reply(w, http.StatusOK, got)
		})
	})
}

func TestARegistrarGetsRoutesOnlyWhenTheStoreHasItsInterface(t *testing.T) {
	plain := newHarness(t) // fakeStore has no Widgets
	expect(t, plain.do(100, "GET", "/api/registrytest/widgets", nil, nil), http.StatusNotFound)

	h := newHarness(t)
	h2, err := New(Options{Store: storeWithWidgets{h.st}, Sponsor: h.sp, Key: h.h.key, Instance: instance, Now: h.h.now,
		Ext: map[string]any{"token": "from-host"}})
	if err != nil {
		t.Fatal(err)
	}
	h.h = h2
	var got []string
	expect(t, h.do(100, "GET", "/api/registrytest/widgets", nil, &got), http.StatusOK)
	if len(got) != 2 || got[0] != "w1" || got[1] != "from-host" {
		t.Fatalf("got %v", got)
	}
}

func TestExtIsAbsentNotAPanic(t *testing.T) {
	h := newHarness(t)
	if _, ok := ext[int](h.h, "nothing"); ok {
		t.Fatal("an unwired dependency must read as absent")
	}
}

func TestFileSenderIsOptional(t *testing.T) {
	h := newHarness(t)
	if _, ok := h.h.fileSender(); ok {
		t.Fatal("the test messenger cannot send files")
	}
}
