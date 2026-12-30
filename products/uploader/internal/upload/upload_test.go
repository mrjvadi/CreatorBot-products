package upload

import (
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/uploader/internal/code"
)

func TestDefaultsAreOffFiveAndFifty(t *testing.T) {
	d := Defaults()
	if d.On || d.DailyCap != 5 || d.MaxMB != 50 || d.MaxBytes() != 50*1024*1024 {
		t.Fatalf("%+v", d)
	}
	if got := FromValues(nil); got != d {
		t.Fatalf("nothing stored must read as the defaults: %+v", got)
	}
}

func TestFromValuesIgnoresDamageAndOnlyAnExactOneSwitchesOn(t *testing.T) {
	for _, on := range []string{"", "0", "true", "yes", "on", " 1"} {
		if FromValues(map[string]string{KeyOn: on}).On {
			t.Fatalf("%q switched uploads on", on)
		}
	}
	if !FromValues(map[string]string{KeyOn: "1"}).On {
		t.Fatal("1 is on")
	}
	got := FromValues(map[string]string{KeyDailyCap: "abc", KeyMaxMB: "99999"})
	if got.DailyCap != DefaultDailyCap || got.MaxMB != DefaultMaxMB {
		t.Fatalf("damaged values must fall back: %+v", got)
	}
}

func TestSettingsBounds(t *testing.T) {
	for _, s := range []Settings{{DailyCap: 1, MaxMB: 1}, {DailyCap: 100, MaxMB: 2000}} {
		if err := s.Validate(); err != nil {
			t.Fatalf("%+v: %v", s, err)
		}
	}
	for _, s := range []Settings{{DailyCap: 0, MaxMB: 1}, {DailyCap: 101, MaxMB: 1}, {DailyCap: 1, MaxMB: 0}, {DailyCap: 1, MaxMB: 2001}} {
		if s.Validate() == nil {
			t.Fatalf("%+v accepted", s)
		}
	}
}

func TestTheQuotaDayIsTheUTCDate(t *testing.T) {
	tehran := time.FixedZone("x", 3*3600+1800)
	a := Day(time.Date(2026, 5, 1, 23, 59, 0, 0, time.UTC))
	b := Day(time.Date(2026, 5, 2, 0, 0, 1, 0, time.UTC))
	if !b.After(a) || a.Day() != 1 || b.Day() != 2 {
		t.Fatalf("%v %v", a, b)
	}
	// 01:00 on the 2nd in Tehran is still the 1st in UTC.
	if got := Day(time.Date(2026, 5, 2, 1, 0, 0, 0, tehran)); got.Day() != 1 {
		t.Fatalf("%v", got)
	}
}

func TestKindsAndReasons(t *testing.T) {
	if SupportedKind(code.KindSticker) || !SupportedKind(code.KindDocument) || !SupportedKind(code.KindPhoto) || SupportedKind("zip") {
		t.Fatal("supported kinds")
	}
	for _, r := range append(Reasons(), "") {
		if !ValidReason(r) {
			t.Fatalf("%q", r)
		}
	}
	if ValidReason("rude") || ValidReason("SPAM") {
		t.Fatal("the reason set is fixed")
	}
}

func TestTitleIsTheFirstLineShortened(t *testing.T) {
	if Title("  Hello\nworld ") != "Hello" || Title("") != "" || Title("\n") != "" {
		t.Fatal("first line")
	}
	if n := len([]rune(Title(strings.Repeat("ب", 200)))); n != 60 {
		t.Fatalf("%d", n)
	}
}
