package i18n

import "testing"

// Both languages must be complete: neither is a second-class version.
func TestCatalogueCompleteness(t *testing.T) {
	fa, en := Keys(FA), Keys(EN)
	for k := range fa {
		if !en[k] {
			t.Errorf("key %q missing in en", k)
		}
		if T(FA, k) == "" || T(FA, k) == k {
			t.Errorf("fa %q empty", k)
		}
	}
	for k := range en {
		if !fa[k] {
			t.Errorf("key %q missing in fa", k)
		}
		if T(EN, k) == "" || T(EN, k) == k {
			t.Errorf("en %q empty", k)
		}
	}
}
