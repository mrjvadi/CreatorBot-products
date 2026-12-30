package settings_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/settings"
)

func TestAnAnnouncementShowsOnlyWhileOnAndBeforeItsEnd(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	stored := func(on string, until time.Time) map[string]string {
		m := map[string]string{settings.KeyAnnouncementOn: on, settings.KeyAnnouncementText: " سرور تازه "}
		if !until.IsZero() {
			m[settings.KeyAnnouncementUntil] = strconv.FormatInt(until.Unix(), 10)
		}
		return m
	}
	for _, c := range []struct {
		name string
		m    map[string]string
		want string
	}{
		{"on, no end", stored("1", time.Time{}), "سرور تازه"},
		{"on, not yet over", stored("1", now.Add(time.Hour)), "سرور تازه"},
		{"over", stored("1", now), ""},
		{"off", stored("0", time.Time{}), ""},
		{"nothing stored", map[string]string{}, ""},
	} {
		if got := settings.ParseAnnouncement(c.m).Shown(now); got != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}
