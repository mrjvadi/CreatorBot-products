package i18n

import "testing"

// هر متن باید در هر دو زبان باشد؛ هیچ متن تک‌زبانه‌ای در مسیر کاربر نیست.
func TestBothLanguagesComplete(t *testing.T) {
	for _, k := range Keys() {
		if !Has(Fa, k) || !Has(En, k) {
			t.Errorf("key %s missing in fa=%v en=%v", k, Has(Fa, k), Has(En, k))
		}
		if T(Fa, k) == string(k) || T(En, k) == string(k) {
			t.Errorf("key %s renders as raw key", k)
		}
	}
}
