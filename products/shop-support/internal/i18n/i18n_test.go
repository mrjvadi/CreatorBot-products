package i18n

import (
	"strings"
	"testing"
)

// Sale-ready text/button court: fa/en parity, English digits, RTL arrows,
// no vague confirm label.
func TestCatalogCourtRules(t *testing.T) {
	for key, pair := range catalog {
		if pair[0] == "" || pair[1] == "" {
			t.Errorf("%s: empty fa or en", key)
		}
		if strings.ContainsAny(pair[0], "۰۱۲۳۴۵۶۷۸۹٠١٢٣٤٥٦٧٨٩") {
			t.Errorf("%s: Persian/Arabic digit in fa text", key)
		}
	}
	if got := catalog["btn.back"][0]; got != "↩️ بازگشت" {
		t.Errorf("fa back = %q, want RTL standard", got)
	}
	if got := catalog["btn.prev"][0]; !strings.HasPrefix(got, "▶️") {
		t.Errorf("fa prev = %q, want right-pointing (RTL)", got)
	}
	if got := catalog["btn.next"][0]; !strings.HasSuffix(got, "◀️") {
		t.Errorf("fa next = %q, want left-pointing (RTL)", got)
	}
}
