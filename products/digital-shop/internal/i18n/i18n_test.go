package i18n_test

import (
	"strings"
	"testing"

	"github.com/mrjvadi/products/digital-shop/internal/i18n"
	"github.com/mrjvadi/products/digital-shop/internal/mask"
)

func TestFaEnParity(t *testing.T) {
	for _, k := range i18n.Keys() {
		if !i18n.Has(i18n.FA, k) || !i18n.Has(i18n.EN, k) {
			t.Errorf("key %s missing a language", k)
		}
		if i18n.T(i18n.FA, k) == "" || i18n.T(i18n.EN, k) == "" {
			t.Errorf("key %s empty", k)
		}
	}
}

func TestDisplayCurrencyByLanguage(t *testing.T) {
	fa := i18n.DisplayAmount(i18n.FA, 1_800_000_000, 3, 90000)
	en := i18n.DisplayAmount(i18n.EN, 1_800_000_000, 3, 90000)
	if !strings.Contains(fa, "تومان") || !strings.Contains(en, "$") {
		t.Fatalf("fa=toman en=dollar expected: %q %q", fa, en)
	}
}

func TestMasking(t *testing.T) {
	if strings.Contains(mask.Secret("GIFT-TEST-CODE-42"), "GIFT") {
		t.Fatal("secret not masked")
	}
	if mask.Username("@alice") == "@alice" {
		t.Fatal("username not masked")
	}
	if strings.Contains(mask.Phone("+10000000042"), "0000000") {
		t.Fatal("phone not masked")
	}
}
