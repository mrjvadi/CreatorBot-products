package texts

import "testing"

func TestValidate(t *testing.T) {
	cases := []struct {
		key, val string
		ok       bool
	}{
		{KeyRobotOn, "1", true}, {KeyRobotOn, "", true}, {KeyRobotOn, "yes", false},
		{KeyRatePerMin, "0", true}, {KeyRatePerMin, "121", false}, {KeyRatePerMin, "-1", false}, {KeyRatePerMin, "x", false},
		{KeyTicketMin, "0", false}, {KeyTicketMin, "60", true}, {KeyTicketMin, "61", false},
		// words are edited on the texts page, never written here
		{KeyWelcome, "hi", false}, {KeyBtnGet, "ok", false},
		{"settings.bot_paused", "1", false},
	}
	for _, c := range cases {
		if err := Validate(c.key, c.val); (err == nil) != c.ok {
			t.Errorf("%s=%q: %v", c.key, c.val, err)
		}
	}
}

func TestSet(t *testing.T) {
	s := Set{KeyRatePerMin: "3", KeyRobotOn: "1"}
	if s.Int(KeyRatePerMin) != 3 || !s.On(KeyRobotOn) || s.Int(KeyTicketMin) != 10 || s.On("nope") {
		t.Fatal(s)
	}
}

func TestEverySettingIsNamedOnce(t *testing.T) {
	seen := map[string]bool{}
	for _, it := range All() {
		if seen[it.Key] || it.Fa == "" || it.En == "" {
			t.Fatal("duplicate or unnamed", it.Key)
		}
		seen[it.Key] = true
		if err := Validate(it.Key, it.Default); err != nil {
			t.Error(it.Key, err)
		}
	}
}
