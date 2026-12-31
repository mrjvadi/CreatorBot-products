package i18n

import "testing"

func TestParity(t *testing.T) {
	for _, k := range Keys() {
		fa, en, ok := Pair(k)
		if !ok || fa == "" || en == "" {
			t.Fatalf("key %q missing a language: fa=%q en=%q", k, fa, en)
		}
	}
	if FA.Dir() != "rtl" || EN.Dir() != "ltr" {
		t.Fatal("directions wrong")
	}
	if got := Money(FA, 9900000, "IRT"); got != "99,000 تومان" {
		t.Fatalf("money fa: %q", got)
	}
	if got := Money(EN, 1250, "USD"); got != "12.50 USD" {
		t.Fatalf("money en: %q", got)
	}
}
