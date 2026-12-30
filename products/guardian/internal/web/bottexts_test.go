package web_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/guardian/internal/admin"
	"github.com/mrjvadi/products/guardian/internal/botcopy"
	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/guardian/internal/texts"
)

func newWords(t *testing.T, st *store.Store) *botcopy.Copy {
	t.Helper()
	c, err := botcopy.New(st.Pool(), st, botcopy.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func textValue(t *testing.T, view map[string]any, key string) any {
	t.Helper()
	for _, list := range []string{"texts", "buttons"} {
		for _, v := range view[list].([]any) {
			if m := v.(map[string]any); m["key"] == key {
				return m["value"]
			}
		}
	}
	t.Fatal("no key", key)
	return nil
}

func TestTheTextsPageCarriesOldWordsAndSavesNewOnes(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	if err := r.st.SetSetting(ctx, texts.KeyWelcome, "سلام <دوست> {title}"); err != nil {
		t.Fatal(err)
	}
	view := r.ok(ownerU, "GET", "/api/texts", nil)
	if got := textValue(t, view, texts.KeyWelcome); got != "سلام <دوست> &#123;title}" {
		t.Fatalf("carried: %q", got)
	}
	version := view["version"]
	r.ok(ownerU, "PUT", "/api/texts", map[string]any{"version": version, "changes": []map[string]any{
		{"key": texts.KeyHelp, "value": "<b>راهنمای تازه</b>"}, {"key": texts.KeyBtnGet, "value": "بگیر"}}})
	// an old page saved again must not undo the newer one
	code, out, _ := r.do(ownerU, "PUT", "/api/texts", map[string]any{"version": version, "changes": []map[string]any{{"key": texts.KeyHelp, "value": "x"}}})
	if code != 409 {
		t.Fatal(code, out)
	}
	view = r.ok(ownerU, "GET", "/api/texts", nil)
	if textValue(t, view, texts.KeyHelp) != "<b>راهنمای تازه</b>" || textValue(t, view, texts.KeyBtnGet) != "بگیر" {
		t.Fatal(view)
	}
	// back to the default: the old row stays but no longer counts
	r.ok(ownerU, "DELETE", "/api/texts/"+texts.KeyWelcome+"?version=1", nil)
	view = r.ok(ownerU, "GET", "/api/texts", nil)
	if got := textValue(t, view, texts.KeyWelcome); got != nil {
		t.Fatalf("reset: %q", got)
	}
	if v, _ := r.st.Setting(ctx, texts.KeyWelcome); !strings.HasPrefix(v, "سلام") {
		t.Fatal("the old row was lost:", v)
	}
}

func TestTheTextsPageNeedsTheTextsPermission(t *testing.T) {
	r := setup(t)
	if _, err := r.st.ChangeAdmin(context.Background(), ownerU, 5, &admin.Perms{ViewStats: true}); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{{"GET", "/api/texts"}, {"PUT", "/api/texts"}, {"POST", "/api/texts/preview"},
		{"GET", "/api/texts/text.help/history"}, {"DELETE", "/api/texts/text.help?version=0"}, {"POST", "/api/texts/text.help/restore"}} {
		if code, _ := r.status(5, c[0], c[1], map[string]any{}); code != 403 {
			t.Errorf("%v: %d", c, code)
		}
	}
}
