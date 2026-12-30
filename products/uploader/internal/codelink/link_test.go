package codelink

import (
	"testing"
	"time"
)

func TestALinkThatIsOffExpiredOrFullIsNotUsable(t *testing.T) {
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		link  Link
		taken int
		holds bool
		want  State
	}{
		"on":                       {Link{Active: true}, 100, false, OK},
		"off":                      {Link{}, 0, false, Off},
		"off beats a held place":   {Link{}, 0, true, Off},
		"expired at the very time": {Link{Active: true, ExpiresAt: now}, 0, false, Expired},
		"not yet expired":          {Link{Active: true, ExpiresAt: now.Add(time.Second)}, 0, false, OK},
		"full":                     {Link{Active: true, MaxPeople: 2}, 2, false, Full},
		"full but already counted": {Link{Active: true, MaxPeople: 2}, 2, true, OK},
		"expired although counted": {Link{Active: true, ExpiresAt: now}, 0, true, Expired},
		"one place left":           {Link{Active: true, MaxPeople: 2}, 1, false, OK},
	} {
		if got := c.link.StateFor(now, c.taken, c.holds); got != c.want {
			t.Errorf("%s: got %d want %d", name, got, c.want)
		}
	}
}

func TestPayloadsAreRandomAndRecognisable(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		p, err := NewPayload()
		if err != nil || !ValidPayload(p) || seen[p] {
			t.Fatalf("payload %q: %v", p, err)
		}
		seen[p] = true
	}
	for _, bad := range []string{"", "abc", "ABCDEFGHIJKLMNOP", "abcdefghijklmno-", "gt1.abcdefghijkl"} {
		if ValidPayload(bad) {
			t.Errorf("%q passes", bad)
		}
	}
}
