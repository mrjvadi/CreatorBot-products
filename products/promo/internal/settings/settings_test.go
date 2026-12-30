package settings_test

import (
	"testing"

	"github.com/mrjvadi/products/promo/internal/settings"
)

func TestOnlyAListedKeyWithAValueInRangeCanBeStored(t *testing.T) {
	for _, c := range []struct {
		key, val string
		ok       bool
	}{
		{settings.KeyMaxButtons, "0", true}, {settings.KeyMaxButtons, "10", true}, {settings.KeyMaxButtons, "", true},
		{settings.KeyMaxButtons, "11", false}, {settings.KeyMaxButtons, "-1", false}, {settings.KeyMaxButtons, "x", false},
		{"other", "1", false},
	} {
		if err := settings.Validate(c.key, c.val); (err == nil) != c.ok {
			t.Errorf("%s=%q: %v", c.key, c.val, err)
		}
	}
}

func TestAMissingOrBrokenValueFallsBackToFive(t *testing.T) {
	if settings.Set(nil).MaxButtons() != 5 || (settings.Set{settings.KeyMaxButtons: "99"}).MaxButtons() != 5 {
		t.Fatal("default is five")
	}
	if (settings.Set{settings.KeyMaxButtons: "0"}).MaxButtons() != 0 {
		t.Fatal("zero is a real choice")
	}
}
