package subpage

import (
	"testing"
	"time"
)

func TestJalali(t *testing.T) {
	for _, c := range []struct{ y, m, d, jy, jm, jd int }{
		{2026, 3, 21, 1405, 1, 1}, {2026, 3, 20, 1404, 12, 29}, {2026, 12, 20, 1405, 9, 29},
		{2024, 3, 20, 1403, 1, 1}, {2000, 1, 1, 1378, 10, 11},
	} {
		jy, jm, jd := ToJalali(c.y, c.m, c.d)
		if jy != c.jy || jm != c.jm || jd != c.jd {
			t.Errorf("%d-%d-%d = %d/%d/%d, want %d/%d/%d", c.y, c.m, c.d, jy, jm, jd, c.jy, c.jm, c.jd)
		}
	}
	if got := FormatDate(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC), time.UTC, "fa"); got != "29 آذر 1405" {
		t.Errorf("fa = %q", got)
	}
	if got := FormatDate(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC), time.UTC, "en"); got != "2026-12-20" {
		t.Errorf("en = %q", got)
	}
}
