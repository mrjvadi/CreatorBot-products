package i18n

import (
	"strings"
	"testing"
)

// Sale-ready text/button court: fa/en parity, English digits, RTL arrows.
func TestCatalogCourtRules(t *testing.T) {
	fa, en := texts["fa"], texts["en"]
	for key, v := range fa {
		if en[key] == "" {
			t.Errorf("%s: missing en", key)
		}
		if strings.ContainsAny(v, "۰۱۲۳۴۵۶۷۸۹٠١٢٣٤٥٦٧٨٩") {
			t.Errorf("%s: Persian/Arabic digit in fa text", key)
		}
	}
	for key := range en {
		if fa[key] == "" {
			t.Errorf("%s: missing fa", key)
		}
	}
	if got := fa["back"]; got != "↩️ بازگشت" {
		t.Errorf("fa back = %q, want RTL standard", got)
	}
	if got := fa["prev"]; !strings.HasPrefix(got, "▶️") {
		t.Errorf("fa prev = %q, want right-pointing (RTL)", got)
	}
	if got := fa["next"]; !strings.HasSuffix(got, "◀️") {
		t.Errorf("fa next = %q, want left-pointing (RTL)", got)
	}
	if fa["stale"] == "" || en["stale"] == "" {
		t.Error("stale-button text missing")
	}
}
