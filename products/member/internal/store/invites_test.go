package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/testdb"
)

func TestTheFirstStoredInviteLinkWinsEvenWhenTwoAreMadeAtOnce(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	if _, err := s.InviteLink(ctx, -100, "p1b2"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	got := make([]string, 8)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i], _ = s.KeepInviteLink(ctx, -100, "p1b2", "https://t.me/+"+string(rune('a'+i)))
		}()
	}
	wg.Wait()
	for _, g := range got {
		if g == "" || g != got[0] {
			t.Fatalf("callers were given different links: %v", got)
		}
	}
	if stored, err := s.InviteLink(ctx, -100, "p1b2"); err != nil || stored != got[0] {
		t.Fatal(stored, err)
	}
}

func TestNameCountsSumPerNameAndDayFromTheDayAsked(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	for _, c := range []struct {
		day  int
		chat int64
		name string
	}{{9, -100, "a"}, {10, -100, "a"}, {10, -100, "a"}, {10, -200, "a"}, {10, -100, "b"}} {
		if err := s.Bump(ctx, t0.AddDate(0, 0, c.day-10), c.chat, store.KindJoined, c.name); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.NameCounts(ctx, []string{"a", "b", "zz"}, "2026-12-10")
	want := []store.NameDay{{Name: "a", Day: "2026-12-10", Joined: 3}, {Name: "b", Day: "2026-12-10", Joined: 1}}
	if err != nil || len(rows) != 2 || rows[0] != want[0] || rows[1] != want[1] {
		t.Fatal(rows, err)
	}
}
