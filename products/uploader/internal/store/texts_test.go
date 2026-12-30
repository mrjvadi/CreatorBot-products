package store_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/uploader/internal/backup"
	"github.com/mrjvadi/products/uploader/internal/botcopy"
	"github.com/mrjvadi/products/uploader/internal/store"
)

func textNow(t *testing.T, c *botcopy.Copy, key string) string {
	t.Helper()
	c.Forget()
	r, err := c.Render(context.Background(), key, bottext.Values{"time": "1 دقیقه"})
	if err != nil {
		t.Fatal(err)
	}
	return r.HTML
}

func TestTheTextsSchemaMatches(t *testing.T) {
	bottext.AssertSchema(t, open(t, "inst_A").Pool())
}

// The page's words win over a setting until the setting is written again.
func TestTheTextsPageAndTheOldSettingsAgree(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.SetSetting(ctx, "text.help", "راهنمای قدیمی"))
	c := botcopy.Must(s, botcopy.Options{})
	if got := textNow(t, c, "text.help"); got != "راهنمای قدیمی" {
		t.Fatalf("carried: %q", got)
	}

	mux := http.NewServeMux()
	must(c.Routes(mux, bottext.Access{
		Can:   func(*http.Request) bool { return true },
		Actor: func(*http.Request) int64 { return 1 },
		Audit: func(context.Context, int64, []bottext.AuditEntry) {},
	}))
	// page does one request of the texts page and returns the answer.
	page := func(method, path, body string) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		var out map[string]any
		must(json.Unmarshal(w.Body.Bytes(), &out))
		return out
	}
	view := "راهنمای تازه"
	version := page("GET", "/api/texts", "")["version"].(float64)
	body, err := json.Marshal(map[string]any{"version": int64(version), "changes": []map[string]any{{"key": "text.help", "value": view}}})
	must(err)
	page("PUT", "/api/texts", string(body))
	if got := textNow(t, c, "text.help"); got != view {
		t.Fatalf("saved: %q", got)
	}
	if v, _ := s.Setting(ctx, "text.help"); v != "راهنمای قدیمی" {
		t.Fatalf("the released bot's row changed: %q", v)
	}

	must(s.SetSettings(ctx, map[string]string{"text.help": "راهنمای قدیمی"}))
	if got := textNow(t, c, "text.help"); got != view {
		t.Fatalf("an unchanged write must not take over: %q", got)
	}
	must(s.SetSetting(ctx, "text.help", "از ویرایشگر ربات"))
	if got := textNow(t, c, "text.help"); got != "از ویرایشگر ربات" {
		t.Fatalf("a newer write takes over: %q", got)
	}
}

func TestTheTextsTravelInABackup(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	words := "متن صفحهٔ متن‌ها"
	_, err := bottext.NewPGStore(s.Pool()).Save(ctx, 1, 0, map[string]bottext.Override{"text.password": {Value: &words}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetSettings(ctx, map[string]string{"text.help": "قدیمی", "bottext.own.text.password": "1"}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := s.WriteBackup(ctx, &buf, store.BackupMeta{Instance: "inst_A", Fingerprint: "tok-fingerprint-1", Now: time.Now(), By: 1, Source: "panel"}); err != nil {
		t.Fatal(err)
	}
	doc, err := backup.ParseBytes(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	other := open(t, "inst_A") // the same database, emptied
	if _, err := other.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicyOverwrite, By: 1}); err != nil {
		t.Fatal(err)
	}
	c := botcopy.Must(other, botcopy.Options{})
	if got := textNow(t, c, "text.password"); got != words {
		t.Fatalf("page text: %q", got)
	}
	if got := textNow(t, c, "text.help"); got != "قدیمی" {
		t.Fatalf("setting: %q", got)
	}
	if v, _ := other.Setting(ctx, "bottext.v.text.password"); v != "" {
		t.Fatal("a page row was restored as a setting")
	}
}
