package web_test

import (
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/admin"
)

func TestTheTextsPageSavesAndAuditsAndTheOldFieldsAreGone(t *testing.T) {
	r := setup(t)
	view := r.ok(owner, "GET", "/api/texts", nil)
	if view["start"] != "home" {
		t.Fatal(view["start"])
	}
	r.ok(owner, "PUT", "/api/texts", map[string]any{"version": view["version"], "changes": []map[string]any{{"key": "support", "value": "پشتیبانی: @shop"}}})
	_, _, log := r.do(owner, "GET", "/api/audit", nil)
	if !strings.Contains(log, "bottext.set") || !strings.Contains(log, "text:support") || !strings.Contains(log, "@shop") {
		t.Fatalf("no audit line: %s", log)
	}
	// only the settings permission opens it
	r.addAdmin(3, admin.Perms{Users: true, Stats: true})
	r.refused(3, "GET", "/api/texts", nil, 403, "forbidden")

	_, _, settings := r.do(owner, "GET", "/api/settings", nil)
	if strings.Contains(settings, "welcome_text") || !strings.Contains(settings, "card_number") {
		t.Fatalf("settings: %s", settings)
	}
	r.refused(owner, "PUT", "/api/settings", map[string]any{"values": map[string]string{"faq_text": "x"}}, 400, "")
}
