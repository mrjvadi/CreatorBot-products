package i18n

import "testing"

// Both languages must be complete: no missing or empty user-facing string.
func TestCompleteness(t *testing.T) {
	for _, k := range Keys() {
		for _, lang := range []Lang{FA, EN} {
			if !Has(lang, k) {
				t.Fatalf("missing %s for %s", k, lang)
			}
		}
	}
	if Parse("fa-IR") != FA || Parse("en") != EN || Parse("") != EN {
		t.Fatal("language parse wrong")
	}
	if Dir(FA) != "rtl" || Dir(EN) != "ltr" {
		t.Fatal("direction wrong")
	}
}
