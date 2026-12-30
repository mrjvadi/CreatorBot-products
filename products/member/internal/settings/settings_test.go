package settings_test

import (
	"errors"
	"testing"

	"github.com/mrjvadi/products/member/internal/settings"
)

func TestOnlyListedKeysAndZeroOrOneAreAccepted(t *testing.T) {
	if err := settings.Validate("nope", "1"); !errors.Is(err, settings.ErrUnknownKey) {
		t.Fatal(err)
	}
	if err := settings.Validate(settings.KeyNotify, "yes"); !errors.Is(err, settings.ErrBadValue) {
		t.Fatal(err)
	}
	for _, v := range []string{"0", "1", ""} {
		if err := settings.Validate(settings.KeyNotify, v); err != nil {
			t.Fatal(v, err)
		}
	}
}

func TestAMissingSwitchTakesItsDefault(t *testing.T) {
	s := settings.Set{}
	if !s.On(settings.KeyNotify) {
		t.Fatal("default is on")
	}
	s[settings.KeyNotify] = "0"
	if s.On(settings.KeyNotify) {
		t.Fatal("stored off was ignored")
	}
	if s.On("unknown") {
		t.Fatal("an unknown key is off")
	}
}
