package schedule_test

import (
	"testing"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/domain"
	"github.com/mrjvadi/products/channel-post/internal/schedule"
)

func TestNextRunDailyTehran(t *testing.T) {
	rule := domain.RecurrenceRule{Freq: "daily", Times: []string{"09:00"},
		Timezone: "Asia/Tehran", StartAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	after := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC) // 03:30 Tehran
	next, err := schedule.NextRun(rule, after)
	if err != nil {
		t.Fatal(err)
	}
	// 09:00 Tehran = 05:30 UTC (UTC+3:30, no DST in Iran now).
	want := time.Date(2026, 12, 30, 5, 30, 0, 0, time.UTC)
	if !next.Equal(want) {
		t.Fatalf("next=%s want %s", next, want)
	}
	// Strictly after: exactly at a run time moves to tomorrow.
	next, err = schedule.NextRun(rule, want)
	if err != nil || !next.Equal(want.AddDate(0, 0, 1)) {
		t.Fatalf("strictly-after next=%s err=%v", next, err)
	}
}

func TestNextRunWeeklyAndMonthly(t *testing.T) {
	// 2026-12-30 is a Wednesday.
	rule := domain.RecurrenceRule{Freq: "weekly", Weekdays: []int{5}, // Friday
		Times: []string{"18:00"}, Timezone: "UTC",
		StartAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	next, err := schedule.NextRun(rule, time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if next.Weekday() != time.Friday || next.Day() != 1 { // Fri 2027-01-01
		t.Fatalf("weekly next=%s", next)
	}
	rule = domain.RecurrenceRule{Freq: "monthly", MonthDay: 15, Times: []string{"08:30"},
		Timezone: "UTC", StartAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	next, err = schedule.NextRun(rule, time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC))
	if err != nil || next.Month() != time.January || next.Day() != 15 {
		t.Fatalf("monthly next=%s err=%v", next, err)
	}
}

func TestNextRunDSTGap(t *testing.T) {
	// America/New_York springs forward 2026-03-08: 02:30 does not exist.
	rule := domain.RecurrenceRule{Freq: "daily", Times: []string{"02:30"},
		Timezone: "America/New_York", StartAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	next, err := schedule.NextRun(rule, time.Date(2026, 3, 8, 5, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("America/New_York")
	local := next.In(loc)
	if local.Day() != 8 || local.Hour() < 3 {
		t.Fatalf("DST gap resolved to %s, want first valid time >=03:00 local", local)
	}
}

func TestMissedPolicy(t *testing.T) {
	sched := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	if schedule.DecideMissed("send_late_6h", sched, sched.Add(5*time.Hour)) != schedule.SendLate {
		t.Fatal("5h late should send")
	}
	if schedule.DecideMissed("send_late_6h", sched, sched.Add(7*time.Hour)) != schedule.MarkMissed {
		t.Fatal("7h late should be missed")
	}
	if schedule.DecideMissed("always", sched, sched.Add(72*time.Hour)) != schedule.SendLate {
		t.Fatal("always should send")
	}
	if schedule.DecideMissed("never", sched, sched.Add(time.Hour)) != schedule.MarkMissed {
		t.Fatal("never should mark missed")
	}
}
