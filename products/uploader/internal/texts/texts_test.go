package texts

import "testing"

func TestOnlyWhitelistedKeysValidate(t *testing.T) {
	for _, k := range []string{"bot.paused", "lock.-100", "sponsor.offered", "menu.nope.label", ""} {
		if _, err := Validate(k, "x"); err != ErrUnknownKey {
			t.Errorf("%q: %v", k, err)
		}
	}
	for _, k := range Keys() {
		if _, ok := Lookup(k); !ok {
			t.Errorf("%s", k)
		}
	}
}

func TestValidationPerKind(t *testing.T) {
	cases := []struct {
		key, in, want string
		bad           error
	}{
		{KeyHelp, "  hi ", "hi", nil},
		{KeyHelp, "  ", "", ErrEmpty},
		{LabelKey("top"), "/x", "", ErrLabel},
		{LabelKey("top"), "a\nb", "", ErrLabel},
		{OnKey("top"), "ON", "1", nil},
		{OnKey("top"), "maybe", "", ErrToggle},
		{KeySpamDelay, "5", "5", nil},
		{KeySpamDelay, "-1", "", ErrNumber},
		{KeySpamDelay, "3601", "", ErrNumber},
		{KeyStartButtons, "A|https://x.y\n\nB|tg://resolve?domain=z", "A|https://x.y\nB|tg://resolve?domain=z", nil},
		{KeyStartButtons, "A|http://x.y", "", ErrLines},
		{KeyStartButtons, "no pipe", "", ErrLines},
	}
	for _, c := range cases {
		got, err := Validate(c.key, c.in)
		if err != c.bad || got != c.want {
			t.Errorf("%s %q: got %q, %v", c.key, c.in, got, err)
		}
	}
}

func TestMenuLabelsMustBeDistinct(t *testing.T) {
	_, err := ValidateChange(map[string]string{LabelKey("help"): "🔍 جستجو"}, func(string) string { return "" })
	if err != ErrDuplicate {
		t.Fatal(err)
	}
	if _, err := ValidateChange(map[string]string{LabelKey("help"): "کمک"}, func(string) string { return "" }); err != nil {
		t.Fatal(err)
	}
}

func TestEveryItemHasAPersianLabel(t *testing.T) {
	for _, it := range All() {
		if it.FaLabel == "" {
			t.Errorf("%s has no FaLabel", it.Key)
		}
	}
}

func TestPlaceholdersComeFromTheDefault(t *testing.T) {
	if got := Placeholders(KeyLocked); len(got) != 1 || got[0] != "{time}" {
		t.Fatalf("locked: %v", got)
	}
	if got := Placeholders(KeyHelp); len(got) != 0 {
		t.Fatalf("help: %v", got)
	}
	if _, err := Validate(KeyLocked, "صبر کنید {time}"); err != nil {
		t.Fatal(err)
	}
	if _, err := Validate(KeyLocked, "صبر کنید {name}"); err != ErrPlaceholder {
		t.Fatalf("an unknown placeholder must be refused, got %v", err)
	}
	if _, err := Validate(KeyHelp, "یک {time}"); err != ErrPlaceholder {
		t.Fatalf("help takes no placeholders, got %v", err)
	}
}

// Every default is plain text a person can read: no placeholder is left that
// the default's own message does not fill in.
func TestDefaultsAreDistinctAndValid(t *testing.T) {
	seen := map[string]string{}
	for _, it := range All() {
		if it.Kind != KindText || it.Direct {
			continue
		}
		if other, dup := seen[it.Default]; dup {
			t.Errorf("%s and %s share a default", other, it.Key)
		}
		seen[it.Default] = it.Key
		if _, err := Validate(it.Key, it.Default); err != nil {
			t.Errorf("%s: its own default does not validate: %v", it.Key, err)
		}
	}
}
