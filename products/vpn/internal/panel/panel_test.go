package panel_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/marzfam"
)

func TestOnlyUsernamesEveryPanelAcceptsPass(t *testing.T) {
	for _, ok := range []string{"abc", "alice_01", "u_123456789012345678901234567890"} {
		if err := panel.CheckUsername(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "ab", "Alice", "a b", "a/b", "a..b", "ünï", "../x", "x?y=1", "this_name_is_far_too_long_for_a_panel"} {
		if err := panel.CheckUsername(bad); !errors.Is(err, panel.ErrRejected) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestAnUnknownStatusIsNeverActive(t *testing.T) {
	for _, s := range []string{"", "weird", "ACTIVE", "inactive"} {
		if got := panel.ParseStatus(s); got != panel.StatusDisabled {
			t.Errorf("%q -> %q", s, got)
		}
	}
	if panel.ParseStatus("active") != panel.StatusActive || panel.ParseStatus("on_hold") != panel.StatusOnHold {
		t.Error("known words must map")
	}
}

func TestAbsoluteJoinsOnlyRelativeLinks(t *testing.T) {
	cases := [][3]string{
		{"https://p.example:8000/dash", "/sub/x", "https://p.example:8000/sub/x"},
		{"https://p.example", "https://other.example/s", "https://other.example/s"},
		{"https://p.example", "", ""},
	}
	for _, c := range cases {
		if got := panel.Absolute(c[0], c[1]); got != c[2] {
			t.Errorf("Absolute(%q,%q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestExpiryReadsEveryShapeAPanelUses(t *testing.T) {
	want := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, raw := range []string{`1798859045`, `"2027-01-02T03:04:05Z"`, `"2027-01-02T03:04:05"`, `"1798859045"`} {
		var v struct{ E marzfam.FlexTime }
		if err := json.Unmarshal([]byte(`{"E":`+raw+`}`), &v); err != nil || !v.E.Equal(want) {
			t.Errorf("%s -> %v, %v", raw, v.E.Time, err)
		}
	}
	for _, raw := range []string{`null`, `0`, `""`} {
		var v struct{ E marzfam.FlexTime }
		if err := json.Unmarshal([]byte(`{"E":`+raw+`}`), &v); err != nil || !v.E.IsZero() {
			t.Errorf("%s must mean never: %v %v", raw, v.E.Time, err)
		}
	}
	var v struct{ E marzfam.FlexTime }
	if err := json.Unmarshal([]byte(`{"E":"tomorrow"}`), &v); err == nil {
		t.Error("garbage accepted")
	}
}
