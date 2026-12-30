package settings_test

import (
	"errors"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/settings"
)

func TestOnlyListedKeysWithInBoundsValuesAreAccepted(t *testing.T) {
	cases := []struct {
		key, val string
		want     error
	}{
		{settings.KeyReminderDays, "3", nil},
		{settings.KeyReminderDays, "", nil}, // back to the default
		{settings.KeyReminderDays, "0", settings.ErrBadValue},
		{settings.KeyReminderDays, "31", settings.ErrBadValue},
		{settings.KeyReminderDays, "x", settings.ErrBadValue},
		{settings.KeyReminderPercent, "49", settings.ErrBadValue},
		{settings.KeyGraceDays, "0", nil},
		{settings.KeyUsernamePattern, "u{tg}_{rand}", nil},
		{settings.KeyUsernamePattern, "fixedname", settings.ErrBadValue},
		{"nope", "1", settings.ErrUnknownKey},
	}
	for _, c := range cases {
		if err := settings.Validate(c.key, c.val); !errors.Is(err, c.want) {
			t.Errorf("Validate(%s,%q) = %v, want %v", c.key, c.val, err, c.want)
		}
	}
}

func TestABadStoredValueFallsBackToTheDefaultAndNeverStopsASale(t *testing.T) {
	v := settings.Parse(map[string]string{
		settings.KeyReminderDays: "999", settings.KeyUsernamePattern: "no-token", settings.KeyGraceDays: "7"})
	if v.ReminderDays != 3 || v.UsernamePattern != "vpn_{rand}" || v.GraceDays != 7 || v.ReminderPercent != 85 {
		t.Fatalf("%+v", v)
	}
}
