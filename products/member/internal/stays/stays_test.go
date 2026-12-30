package stays_test

import (
	"context"
	"testing"
	"time"

	"github.com/mrjvadi/products/member/internal/stays"
	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/testdb"
)

const chat = int64(-1001234567890)

func setup(t *testing.T, db testdb.DB, inst string, now *time.Time) (*stays.Stays, *store.Store) {
	t.Helper()
	st, err := store.Open(context.Background(), db.AppDSN, inst)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return stays.New(st.Pool(), func() time.Time { return *now }, nil), st
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestEachBotReadsOnlyTheStaysOfTheLinksItAskedFor(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	now := time.Now().Truncate(time.Second)
	s, st := setup(t, db, "inst_A", &now)
	for _, name := range []string{"p1b1", "p2b1", "own"} {
		_, err := st.KeepInviteLink(ctx, chat, name, "https://t.me/+"+name)
		must(t, err)
	}
	must(t, s.Claim(ctx, "promo-one", chat, "p1b1"))
	must(t, s.Claim(ctx, "promo-two", chat, "p1b1")) // the first keeps it
	must(t, s.Claim(ctx, "promo-two", chat, "p2b1"))
	s.Joined(ctx, chat, 5, "p1b1", now)
	s.Joined(ctx, chat, 5, "p1b1", now)
	s.Joined(ctx, chat, 6, "p2b1", now)
	s.Joined(ctx, chat, 7, "not a link of ours", now)
	now = now.Add(time.Hour)
	s.Left(ctx, chat, 5, now)

	got, err := s.Feed(ctx, "promo-one", 0)
	must(t, err)
	if len(got.Rows) != 1 || got.Rows[0].User != 5 || got.Rows[0].Left != now.UnixMilli() || got.Next == 0 {
		t.Fatalf("%+v", got)
	}
	again, err := s.Feed(ctx, "promo-one", got.Next)
	must(t, err)
	if len(again.Rows) != 1 || again.Next != got.Next || again.More {
		t.Fatalf("a row read again changes nothing and ends the reading: %+v", again)
	}
	if other, err := s.Feed(ctx, "promo-two", 0); err != nil || len(other.Rows) != 1 || other.Rows[0].User != 6 {
		t.Fatal(other, err)
	}
	// Another account sees nothing of this one.
	b, _ := setup(t, db, "inst_B", &now)
	if none, err := b.Feed(ctx, "promo-one", 0); err != nil || len(none.Rows) != 0 {
		t.Fatal(none, err)
	}
}

func TestWhatWasRecordedBeforeALinkWasClaimedIsReadAfter(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	now := time.Now().Truncate(time.Second)
	s, st := setup(t, db, "inst_A", &now)
	for _, name := range []string{"p1b1", "p2b1"} {
		_, err := st.KeepInviteLink(ctx, chat, name, "https://t.me/+"+name)
		must(t, err)
	}
	must(t, s.Claim(ctx, "promo", chat, "p2b1"))
	s.Joined(ctx, chat, 5, "p1b1", now) // nobody's yet
	for user := int64(100); user < 300; user++ {
		s.Joined(ctx, chat, user, "p2b1", now)
	}
	first, err := s.Feed(ctx, "promo", 0)
	must(t, err)
	must(t, s.Claim(ctx, "promo", chat, "p1b1"))
	after, err := s.Feed(ctx, "promo", first.Next)
	must(t, err)
	found := false
	for _, r := range after.Rows {
		found = found || r.User == 5
	}
	if !found {
		t.Fatalf("the earlier stay never reached the peer: %+v", after)
	}
}

func TestAfterAnOutageThePeopleRecordedInsideAreAskedAgain(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	now := time.Now().Truncate(time.Second)
	s, st := setup(t, db, "inst_A", &now)
	_, err := st.KeepInviteLink(ctx, chat, "p1b1", "https://t.me/+p1b1")
	must(t, err)
	must(t, s.Claim(ctx, "promo", chat, "p1b1"))
	s.Joined(ctx, chat, 5, "p1b1", now)
	s.Joined(ctx, chat, 6, "p1b1", now)
	s.Healthy(ctx, chat)
	now = now.Add(time.Hour)
	s.Lost(ctx, chat)
	now = now.Add(time.Hour)
	s.Healthy(ctx, chat)
	must(t, s.Recheck(ctx, func(_ context.Context, c, user int64) (bool, bool) { return user == 6, c == chat }))
	got, err := s.Feed(ctx, "promo", 0)
	must(t, err)
	for _, r := range got.Rows {
		gone := r.User == 5
		if (r.Left != 0) != gone || r.Approx != gone || r.InGap != gone {
			t.Fatalf("%+v", r)
		}
	}
	if len(got.Rows) != 2 {
		t.Fatalf("%+v", got)
	}
}
