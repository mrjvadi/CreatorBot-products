package web_test

import (
	"testing"

	"github.com/mrjvadi/products/promo/internal/botcopy"
	"github.com/mrjvadi/products/promo/internal/store"
)

func newWords(t *testing.T, st *store.Store) *botcopy.Copy {
	t.Helper()
	c, err := botcopy.New(st.Pool(), botcopy.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func TestTheTextsPageSavesAndNeedsTheSettingsPermission(t *testing.T) {
	r := setup(t)
	view := r.ok(owner, "GET", "/api/texts", nil)
	r.ok(owner, "PUT", "/api/texts", map[string]any{"version": view["version"],
		"changes": []map[string]any{{"key": botcopy.KeyStranger, "value": "<b>فقط مدیران</b>"}}})
	if code, _ := r.do(owner, "PUT", "/api/texts", map[string]any{"version": view["version"],
		"changes": []map[string]any{{"key": botcopy.KeyStranger, "value": "x"}}}); code != 409 {
		t.Fatal("an older page saved over a newer one", code)
	}
	for _, c := range [][2]string{{"GET", "/api/texts"}, {"PUT", "/api/texts"}, {"POST", "/api/texts/preview"},
		{"GET", "/api/texts/stranger/history"}, {"DELETE", "/api/texts/stranger?version=1"}} {
		if code, _ := r.do(uAds, c[0], c[1], map[string]any{}); code/100 == 2 {
			t.Errorf("%v: %d", c, code)
		}
	}
}
