package store_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/runreport"
	"github.com/mrjvadi/products/uploader/internal/store"
)

func reportsOf(s *store.Store) *forcejoin.Reports {
	return s.NewLockReports(forcejoin.Verifier{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestEveryTimeALockIsOnHasItsOwnReportAndNoneIsDeleted(t *testing.T) {
	s := openLocks(t, "inst_A")
	ctx := context.Background()
	x := reportsOf(s)
	l, err := s.UpsertLock(ctx, chatLock(-4100, forcejoin.Mandatory, 1))
	if err != nil {
		t.Fatal(err)
	}
	subject := forcejoin.Subject(l.ID)
	runs := func(want int, reason string) {
		t.Helper()
		got, total, err := x.Runs.List(ctx, subject, 10, 0)
		if err != nil || total != want || got[0].EndReason != reason || (got[0].EndedAt == nil) != (reason == "") {
			t.Fatalf("want %d runs, newest %q: %d %+v %v", want, reason, total, got, err)
		}
	}
	runs(1, "")
	off, on := false, true
	if _, err := s.PatchLock(ctx, l.ID, store.LockPatch{Active: &off}); err != nil {
		t.Fatal(err)
	}
	runs(1, runreport.EndManual)
	// A higher cap, so switching on is not refused.
	two := 2
	if _, err := s.PatchLock(ctx, l.ID, store.LockPatch{Active: &on, MemberCap: &two}); err != nil {
		t.Fatal(err)
	}
	runs(2, "")
	for _, user := range []int64{5, 6} {
		if err := s.RecordMembership(ctx, -4100, user, true, l.CapFrom.Add(1e9)); err != nil {
			t.Fatal(err)
		}
	}
	if won, err := s.EnforceCap(ctx, l.ID); err != nil || !won {
		t.Fatal(won, err)
	}
	runs(2, runreport.EndMembers)
	one := 9
	if _, err := s.PatchLock(ctx, l.ID, store.LockPatch{Active: &on, MemberCap: &one}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteLock(ctx, l.ID); err != nil {
		t.Fatal(err)
	}
	runs(3, runreport.EndRemoved)

	other := reportsOf(openSecond(t, "inst_B"))
	if got, total, err := other.Runs.List(ctx, subject, 10, 0); err != nil || total != 0 {
		t.Fatalf("another bot reads the reports: %+v %v", got, err)
	}
	mine, _, _ := x.Runs.List(ctx, subject, 1, 0)
	if _, err := other.Runs.Run(ctx, mine[0].ID); err == nil {
		t.Fatal("another bot opens a report by its ID")
	}
}
