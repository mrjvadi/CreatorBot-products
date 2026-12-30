package web_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"
)

// inLang asks in the panel's language and returns the body.
func (r *rig) inLang(header, method, path, body string) string {
	r.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set(panelv1.HeaderIdentity, r.sign(owner))
	if header != "" {
		req.Header.Set("Accept-Language", header)
	}
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	return rec.Body.String()
}

// Refusals and labels follow the panel's language; without one they are
// Persian. The bot's language is set here and shown on /api/me.
func TestThePanelIsAnsweredInItsLanguage(t *testing.T) {
	r := setup(t)
	bad := `{"values":{"grace_days":"x"}}`
	fa, en := r.inLang("", "PUT", "/api/settings", bad), r.inLang("en-US,en;q=0.9", "PUT", "/api/settings", bad)
	var a, b struct{ Error string }
	if err := json.Unmarshal([]byte(fa), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(en), &b); err != nil {
		t.Fatal(err)
	}
	if a.Error == "" || b.Error == "" || a.Error == b.Error || strings.ContainsRune(a.Error, '\x01') {
		t.Fatal(fa, en)
	}
	if got := r.inLang("en", "GET", "/api/settings", ""); strings.Contains(got, `\u0001`) || !strings.Contains(got, `"fa":"`) {
		t.Fatal(got)
	}
	if got := r.inLang("", "GET", "/api/me", ""); !strings.Contains(got, `"bot_lang":"fa"`) {
		t.Fatal(got)
	}
	r.ok(owner, "PUT", "/api/lang", map[string]any{"lang": "en"})
	if got := r.inLang("", "GET", "/api/me", ""); !strings.Contains(got, `"bot_lang":"en"`) {
		t.Fatal(got)
	}
}
