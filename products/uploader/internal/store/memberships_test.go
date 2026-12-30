package store_test

import (
	"context"
	"testing"
	"time"
)

// A lock's numbers: sent, joined, inside, left — and that leaving after
// joining is remembered as "joined, then left", never as "never came".
func TestLockStatsCountWhoCameAndWhoStayed(t *testing.T) {
	s := open(t, "inst_A")
	other := open(t, "inst_B")
	ctx := context.Background()
	at := time.Date(2026, 9, 22, 10, 0, 0, 0, time.UTC)

	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	// 1 was sent and never joined; 2 joined and stayed; 3 joined and left;
	// 4 was checked twice while out, then joined.
	must(s.RecordMembership(ctx, -100, 1, false, at))
	must(s.RecordMembership(ctx, -100, 2, true, at))
	must(s.RecordMembership(ctx, -100, 3, true, at))
	must(s.RecordMembership(ctx, -100, 3, false, at.Add(time.Hour)))
	must(s.RecordMembership(ctx, -100, 4, false, at))
	must(s.RecordMembership(ctx, -100, 4, false, at.Add(time.Minute)))
	must(s.RecordMembership(ctx, -100, 4, true, at.Add(2*time.Minute)))
	// Another chat, and another instance's rows, are not mixed in.
	must(s.RecordMembership(ctx, -200, 9, true, at))
	must(other.RecordMembership(ctx, -100, 77, true, at))

	got, err := s.LockStatsFor(ctx, []int64{-100, -200, -300})
	if err != nil {
		t.Fatal(err)
	}
	if st := got[-100]; st.Sent != 4 || st.Joined != 3 || st.Inside != 2 || st.Left() != 1 {
		t.Fatalf("chat -100: %+v", st)
	}
	if st := got[-200]; st.Sent != 1 || st.Joined != 1 || st.Inside != 1 {
		t.Fatalf("chat -200: %+v", st)
	}
	if st, ok := got[-300]; !ok || st.Sent != 0 || st.Joined != 0 || st.Inside != 0 {
		t.Fatalf("an unhit lock must be present with zeros: %+v %v", st, ok)
	}
}
