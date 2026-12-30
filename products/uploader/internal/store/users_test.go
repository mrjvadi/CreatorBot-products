package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/broadcast"
	"github.com/mrjvadi/products/uploader/internal/store"
)

func TestUsersAreCountedAndListed(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	for _, id := range []int64{5001, 5002, 5003} {
		if _, err := s.TouchUser(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.TouchUser(ctx, 5001); err != nil { // twice is once
		t.Fatal(err)
	}
	if err := s.MarkBlocked(ctx, 5003); err != nil {
		t.Fatal(err)
	}
	st, err := s.UserStats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 3 || st.Active7d != 3 || st.NewToday != 3 || st.Blocked != 1 {
		t.Fatalf("stats: %+v", st)
	}

	// A blocked user who talks again is reachable again.
	if _, err := s.TouchUser(ctx, 5003); err != nil {
		t.Fatal(err)
	}
	st, _ = s.UserStats(ctx)
	if st.Blocked != 0 {
		t.Fatalf("talking should clear a block: %+v", st)
	}

	// Deliveries show up per user.
	if err := s.SaveCode(ctx, newCode(t, "c1", "abc", "x")); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := s.RecordDelivery(ctx, "c1", 5002, nil); err != nil {
			t.Fatal(err)
		}
	}
	users, total, err := s.Users(ctx, "", store.UsersAll, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || len(users) != 3 {
		t.Fatalf("list: %d/%d", len(users), total)
	}
	var found bool
	for _, u := range users {
		if u.TelegramID == 5002 {
			found = true
			if u.Downloads != 2 {
				t.Fatalf("downloads for 5002: %d", u.Downloads)
			}
		}
	}
	if !found {
		t.Fatal("5002 missing")
	}

	// Search is by id prefix; a non-number matches nothing rather than erroring.
	if _, total, _ := s.Users(ctx, "500", store.UsersAll, 10, 0); total != 3 {
		t.Fatalf("prefix search: %d", total)
	}
	if _, total, _ := s.Users(ctx, "5002", store.UsersAll, 10, 0); total != 1 {
		t.Fatalf("exact search: %d", total)
	}
	if _, total, err := s.Users(ctx, "abc", store.UsersAll, 10, 0); err != nil || total != 0 {
		t.Fatalf("non-numeric search: %d %v", total, err)
	}
	// Paging.
	if page, _, _ := s.Users(ctx, "", store.UsersAll, 2, 2); len(page) != 1 {
		t.Fatalf("page 2: %d", len(page))
	}

	// Another instance sees none of them.
	b := openSecond(t, "inst_B")
	if st, _ := b.UserStats(ctx); st.Total != 0 {
		t.Fatalf("B saw A's users: %+v", st)
	}
}

func TestDeliveryStatsAndTopCodes(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	for _, c := range []struct{ id, slug string }{{"c1", "one"}, {"c2", "two"}} {
		if err := s.SaveCode(ctx, newCode(t, c.id, c.slug, c.slug)); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 3; i++ {
		if _, err := s.RecordDelivery(ctx, "c1", int64(100+i), nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.RecordDelivery(ctx, "c2", 100, nil); err != nil {
		t.Fatal(err)
	}
	d, err := s.DeliveryStats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if d.Today != 4 || d.D7 != 4 || d.Total != 4 {
		t.Fatalf("delivery stats: %+v", d)
	}
	days, err := s.DeliveriesByDay(ctx, 14)
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 14 || days[13].Count != 4 || days[0].Count != 0 {
		t.Fatalf("by day: %+v", days)
	}
	top, err := s.TopCodes(ctx, 30, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 2 || top[0].Slug != "one" || top[0].Count != 3 || top[1].Slug != "two" {
		t.Fatalf("top: %+v", top)
	}
	cs, err := s.CodeStats(ctx)
	if err != nil || cs.Total != 2 || cs.Enabled != 2 {
		t.Fatalf("code stats: %+v %v", cs, err)
	}
}

func TestBroadcastLifecycle(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	for _, id := range []int64{10, 20, 30, 40} {
		if _, err := s.TouchUser(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.MarkBlocked(ctx, 30); err != nil {
		t.Fatal(err)
	}

	// Validation speaks in sentences.
	for name, b := range map[string]store.Broadcast{
		"empty":       {CreatedBy: 1},
		"half button": {Text: "x", ButtonTitle: "go", CreatedBy: 1},
		"no creator":  {Text: "x"},
		"long delete": {Text: "x", AutoDeleteAfter: 49 * time.Hour, CreatedBy: 1},
	} {
		if _, err := s.CreateBroadcast(ctx, b); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	q := s.Queue()
	if _, ok, err := q.Running(ctx); ok || err != nil {
		t.Fatalf("empty queue: %v %v", ok, err)
	}

	b, err := s.CreateBroadcast(ctx, store.Broadcast{Text: "hello", ButtonTitle: "site", ButtonURL: "https://t.me/x", AutoDeleteAfter: time.Hour, CreatedBy: 1})
	if err != nil {
		t.Fatal(err)
	}
	if b.Status != store.BroadcastQueued || b.ID == 0 {
		t.Fatalf("created: %+v", b)
	}
	next, ok, err := q.Running(ctx)
	if err != nil || !ok || next.ID != b.ID {
		t.Fatalf("next: %+v %v", next, err)
	}
	started, err := s.Broadcast(ctx, b.ID)
	if err != nil || started.Status != store.BroadcastRunning || started.Total != 3 || started.StartedAt.IsZero() {
		t.Fatalf("started: %+v %v (blocked users are not counted)", started, err)
	}

	// Recipients come in id order, skipping the blocked 30.
	for _, want := range []int64{10, 20, 40} {
		user, ok, err := q.Claim(ctx, b.ID)
		if err != nil || !ok || user != want {
			t.Fatalf("claim: %d %v %v, want %d", user, ok, err, want)
		}
		if err := q.Settle(ctx, b.ID, user, broadcast.Sent); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RecordBroadcastMessage(ctx, b.ID, 40, 777, time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := q.Finish(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Broadcast(ctx, b.ID)
	if got.Status != store.BroadcastDone || got.Sent != 3 || got.Cursor != 40 || got.FinishedAt.IsZero() {
		t.Fatalf("done: %+v", got)
	}
	if err := s.CancelBroadcast(ctx, b.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cancelling a finished broadcast: %v", err)
	}

	// The message is not due yet; nothing pending.
	if p, _ := s.PendingBroadcastDeletes(ctx, 10); len(p) != 0 {
		t.Fatalf("pending too early: %+v", p)
	}

	// A second one can be cancelled while queued, and the list shows both.
	b2, _ := s.CreateBroadcast(ctx, store.Broadcast{Text: "again", CreatedBy: 1})
	if err := s.CancelBroadcast(ctx, b2.ID); err != nil {
		t.Fatal(err)
	}
	list, _ := s.Broadcasts(ctx, 10)
	if len(list) != 2 || list[0].ID != b2.ID || list[0].Status != store.BroadcastCancelled {
		t.Fatalf("list: %+v", list)
	}
	if _, ok, _ := q.Running(ctx); ok {
		t.Fatal("cancelled broadcast offered as next")
	}
}

func TestBroadcastDeleteSweep(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	b, err := s.CreateBroadcast(ctx, store.Broadcast{Text: "bye", AutoDeleteAfter: time.Second, CreatedBy: 1})
	if err != nil {
		t.Fatal(err)
	}
	// delete_at in the past: due immediately.
	if err := s.RecordBroadcastMessage(ctx, b.ID, 9, 1, -time.Minute); err != nil {
		t.Fatal(err)
	}
	p, err := s.PendingBroadcastDeletes(ctx, 10)
	if err != nil || len(p) != 1 || p[0].MessageID != 1 || p[0].TelegramID != 9 {
		t.Fatalf("pending: %+v %v", p, err)
	}
	if err := s.MarkBroadcastMessageDeleted(ctx, b.ID, 9, 1); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.PendingBroadcastDeletes(ctx, 10); len(p) != 0 {
		t.Fatal("deleted message still pending")
	}
}

func TestBans(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	if err := s.EnsureOwner(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TouchUser(ctx, 7001); err != nil {
		t.Fatal(err)
	}

	// Banning someone the bot has never seen creates the row.
	if err := s.BanUser(ctx, 7002, 1, "spam"); err != nil {
		t.Fatal(err)
	}
	u, err := s.User(ctx, 7002)
	if err != nil || !u.Banned() || u.BannedBy != 1 || u.BanReason != "spam" {
		t.Fatalf("banned row: %+v %v", u, err)
	}
	// The next touch reports the ban in the same round trip.
	if u, _ := s.TouchUser(ctx, 7002); !u.Banned() {
		t.Fatal("touch lost the ban")
	}
	// An admin cannot be banned; nobody can be banned by nobody.
	if err := s.BanUser(ctx, 1, 1, ""); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("banning the owner: %v", err)
	}
	if err := s.BanUser(ctx, 7001, 0, ""); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("ban by nobody: %v", err)
	}

	st, _ := s.UserStats(ctx)
	if st.Banned != 1 || st.Total != 2 {
		t.Fatalf("stats: %+v", st)
	}
	banned, total, _ := s.Users(ctx, "", store.UsersBanned, 10, 0)
	if total != 1 || len(banned) != 1 || banned[0].TelegramID != 7002 {
		t.Fatalf("banned filter: %+v", banned)
	}
	if _, total, _ := s.Users(ctx, "", store.UsersBlocked, 10, 0); total != 0 {
		t.Fatalf("blocked filter: %d", total)
	}

	// Broadcasts skip the banned.
	b, _ := s.CreateBroadcast(ctx, store.Broadcast{Text: "x", CreatedBy: 1})
	q := s.Queue()
	if _, _, err := q.Running(ctx); err != nil {
		t.Fatal(err)
	}
	if started, _ := s.Broadcast(ctx, b.ID); started.Total != 1 {
		t.Fatalf("total should exclude the banned: %+v", started)
	}
	if user, _, err := q.Claim(ctx, b.ID); err != nil || user != 7001 {
		t.Fatalf("recipient: %d %v", user, err)
	}
	if _, ok, _ := q.Claim(ctx, b.ID); ok {
		t.Fatal("a banned person is a recipient")
	}
	if err := s.UnbanUser(ctx, 7002); err != nil {
		t.Fatal(err)
	}
	if err := s.UnbanUser(ctx, 7002); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second unban: %v", err)
	}
	if _, err := s.User(ctx, 99999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown user: %v", err)
	}
}
