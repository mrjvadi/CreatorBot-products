package store_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// clearLocks empties the lock tables (and the memberships they count) for
// both test instances; the shared reset does not know about migration 0008.
func clearLocks(t *testing.T) {
	t.Helper()
	_, owner := dsns(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, inst := range []string{"inst_A", "inst_B"} {
		if _, err := conn.Exec(ctx, `select set_config('uploader.instance', $1, false)`, inst); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, `delete from instance_locks; delete from lock_notifications; delete from memberships`); err != nil {
			t.Fatal(err)
		}
	}
}

func openLocks(t *testing.T, inst string) *store.Store {
	t.Helper()
	s := open(t, inst)
	clearLocks(t)
	t.Cleanup(func() { clearLocks(t) })
	return s
}

func chatLock(chat int64, mode forcejoin.Mode, cap int) forcejoin.Lock {
	return forcejoin.Lock{Kind: forcejoin.KindChat, Mode: mode, ChatID: chat, Title: "T", URL: "https://t.me/x", MemberCap: cap, CreatedBy: 1}
}

func TestLockLibraryRoundTripAndSettingMirror(t *testing.T) {
	s := openLocks(t, "inst_A")
	ctx := context.Background()

	got, err := s.UpsertLock(ctx, chatLock(-100, forcejoin.Mandatory, 5))
	if err != nil {
		t.Fatal(err)
	}
	if got.ID == 0 || !got.Active || got.Mode != forcejoin.Mandatory || got.MemberCap != 5 || got.Title != "T" {
		t.Fatalf("%+v", got)
	}
	// The join button reads the title and link from the lock.<chat> setting.
	if v, _ := s.Setting(ctx, store.ChatSettingKey(-100)); v != "T\nhttps://t.me/x" {
		t.Fatalf("setting = %q", v)
	}
	link, err := s.UpsertLock(ctx, forcejoin.Lock{Kind: forcejoin.KindLink, Mode: forcejoin.Optional, Title: "Site", URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	lib, _ := s.LockLibrary(ctx)
	if len(lib) != 2 || lib[0].ID != got.ID || lib[1].ID != link.ID {
		t.Fatalf("library %+v", lib)
	}
	if _, err := s.UpsertLock(ctx, forcejoin.Lock{Kind: forcejoin.KindLink, Mode: forcejoin.Mandatory, URL: "https://x.y"}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("a mandatory link must be refused as invalid: %v", err)
	}

	// Adding the same chat again updates it instead of failing.
	again, err := s.UpsertLock(ctx, chatLock(-100, forcejoin.Optional, 0))
	if err != nil || again.ID != got.ID || again.Mode != forcejoin.Optional || again.MemberCap != 0 {
		t.Fatalf("%+v %v", again, err)
	}
	byChat, err := s.LockForChat(ctx, -100)
	if err != nil || byChat.ID != got.ID {
		t.Fatal(err)
	}
	active, _ := s.ActiveLocks(ctx)
	if len(active) != 2 {
		t.Fatalf("active %d", len(active))
	}
}

func TestPatchLockModeActiveTitleAndCap(t *testing.T) {
	s := openLocks(t, "inst_A")
	ctx := context.Background()
	l, _ := s.UpsertLock(ctx, chatLock(-100, forcejoin.Mandatory, 0))

	opt, off, ttl, nine := forcejoin.Optional, false, "New", 9
	got, err := s.PatchLock(ctx, l.ID, store.LockPatch{Mode: &opt, Active: &off, Title: &ttl, MemberCap: &nine})
	if err != nil || got.Mode != forcejoin.Optional || got.Active || got.Title != "New" || got.MemberCap != 9 {
		t.Fatalf("%+v %v", got, err)
	}
	if v, _ := s.Setting(ctx, store.ChatSettingKey(-100)); v != "New\nhttps://t.me/x" {
		t.Fatalf("setting %q", v)
	}
	zero, bad := 0, "ftp://x"
	got, err = s.PatchLock(ctx, l.ID, store.LockPatch{MemberCap: &zero})
	if err != nil || got.MemberCap != 0 {
		t.Fatalf("cap removal: %+v %v", got, err)
	}
	if _, err := s.PatchLock(ctx, l.ID, store.LockPatch{URL: &bad}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("bad url: %v", err)
	}
	if _, err := s.PatchLock(ctx, 999999, store.LockPatch{Active: &off}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	// A link lock cannot be made mandatory.
	link, _ := s.UpsertLock(ctx, forcejoin.Lock{Kind: forcejoin.KindLink, Mode: forcejoin.Optional, URL: "https://example.com"})
	mand := forcejoin.Mandatory
	if _, err := s.PatchLock(ctx, link.ID, store.LockPatch{Mode: &mand}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("mandatory link: %v", err)
	}
}

func TestACapSwitchesTheLockOffExactlyOnceUnderConcurrentJoins(t *testing.T) {
	s := openLocks(t, "inst_A")
	ctx := context.Background()
	l, _ := s.UpsertLock(ctx, chatLock(-100, forcejoin.Mandatory, 10))
	at := time.Now().Add(time.Second)

	var wins atomic.Int32
	var wg sync.WaitGroup
	for u := int64(1); u <= 40; u++ { // 40 people join a lock capped at 10
		wg.Add(1)
		go func(u int64) {
			defer wg.Done()
			if err := s.RecordMembership(ctx, -100, u, true, at); err != nil {
				t.Error(err)
				return
			}
			if won, err := s.EnforceCap(ctx, l.ID); err != nil {
				t.Error(err)
			} else if won {
				wins.Add(1)
			}
		}(u)
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("the cap switched the lock off %d times, want exactly once", wins.Load())
	}
	got, _ := s.Lock(ctx, l.ID)
	if got.Active || got.OffReason != forcejoin.OffCap {
		t.Fatalf("%+v", got)
	}
	// Already off: nobody wins again.
	if won, _ := s.EnforceCap(ctx, l.ID); won {
		t.Fatal("a lock that is already off was switched off again")
	}
}

func TestACapIsNotReachedBelowItAndCountsOnlyJoinsSinceTheLockWasAdded(t *testing.T) {
	s := openLocks(t, "inst_A")
	ctx := context.Background()
	// Seven people joined this chat BEFORE the lock was in the library.
	before := time.Now().Add(-48 * time.Hour)
	for u := int64(1); u <= 7; u++ {
		_ = s.RecordMembership(ctx, -100, u, true, before)
	}
	l, _ := s.UpsertLock(ctx, chatLock(-100, forcejoin.Mandatory, 3))
	if won, _ := s.EnforceCap(ctx, l.ID); won {
		t.Fatal("old joins must not count toward a cap set now")
	}
	now := time.Now().Add(time.Second)
	_ = s.RecordMembership(ctx, -100, 100, true, now)
	_ = s.RecordMembership(ctx, -100, 101, true, now)
	if won, _ := s.EnforceCap(ctx, l.ID); won {
		t.Fatal("two of three")
	}
	if n, _ := s.JoinsSince(ctx, -100, l.CapFrom); n != 2 {
		t.Fatalf("joins %d", n)
	}
	joins, _ := s.LockJoins(ctx)
	if joins[l.ID] != 2 {
		t.Fatalf("LockJoins %v", joins)
	}
	_ = s.RecordMembership(ctx, -100, 102, true, now)
	if won, _ := s.EnforceCap(ctx, l.ID); !won {
		t.Fatal("the third join reaches the cap")
	}
}

func TestSwitchingOnAReachedCapIsRefusedUntilItIsRaisedOrReset(t *testing.T) {
	s := openLocks(t, "inst_A")
	ctx := context.Background()
	l, _ := s.UpsertLock(ctx, chatLock(-100, forcejoin.Mandatory, 1))
	_ = s.RecordMembership(ctx, -100, 1, true, time.Now().Add(time.Second))
	if won, _ := s.EnforceCap(ctx, l.ID); !won {
		t.Fatal("cap reached")
	}
	on := true
	if _, err := s.PatchLock(ctx, l.ID, store.LockPatch{Active: &on}); !errors.Is(err, store.ErrLockCapReached) {
		t.Fatalf("got %v", err)
	}
	two := 2
	got, err := s.PatchLock(ctx, l.ID, store.LockPatch{Active: &on, MemberCap: &two})
	if err != nil || !got.Active || got.OffReason != "" {
		t.Fatalf("raise and enable: %+v %v", got, err)
	}
	// Reset: progress restarts from now.
	one := 1
	if _, err := s.PatchLock(ctx, l.ID, store.LockPatch{MemberCap: &one}); !errors.Is(err, store.ErrLockCapReached) {
		t.Fatalf("lowering the cap below the joins must be refused: %v", err)
	}
	_ = s.RecordMembership(ctx, -100, 2, true, time.Now().Add(time.Second))
	if won, _ := s.EnforceCap(ctx, l.ID); !won {
		t.Fatal("cap 2 with 2 joins")
	}
	time.Sleep(10 * time.Millisecond)
	got, err = s.PatchLock(ctx, l.ID, store.LockPatch{Active: &on, ResetProgress: true})
	if err != nil || !got.Active {
		t.Fatalf("reset and enable: %+v %v", got, err)
	}
}

func TestDeleteLockKeepsTheButtonSettingWhileACodeStillUsesTheChat(t *testing.T) {
	s := openLocks(t, "inst_A")
	ctx := context.Background()
	l1, _ := s.UpsertLock(ctx, chatLock(-100, forcejoin.Mandatory, 0))
	l2, _ := s.UpsertLock(ctx, chatLock(-200, forcejoin.Mandatory, 0))

	c, _ := code.New("cx", "cx", "X", 1, time.Now())
	c.Gates.RequireMembership = []int64{-200}
	if err := s.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.UsageCount(ctx, -200); n != 1 {
		t.Fatalf("usage %d", n)
	}
	counts, _ := s.UsageCounts(ctx, []int64{-100, -200})
	if counts[-100] != 0 || counts[-200] != 1 {
		t.Fatalf("%v", counts)
	}

	if err := s.DeleteLock(ctx, l1.ID); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Setting(ctx, store.ChatSettingKey(-100)); v != "" {
		t.Fatalf("an unused chat's setting must go: %q", v)
	}
	if err := s.DeleteLock(ctx, l2.ID); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Setting(ctx, store.ChatSettingKey(-200)); v == "" {
		t.Fatal("a code still uses -200: its button must keep its title and link")
	}
	if err := s.DeleteLock(ctx, l2.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestLeaveNoticesAreClaimedOncePerCooldownAndReopenedByARejoin(t *testing.T) {
	s := openLocks(t, "inst_A")
	ctx := context.Background()
	first, err := s.ClaimLeaveNotice(ctx, -100, 5, time.Hour)
	if err != nil || !first {
		t.Fatalf("first claim: %v %v", first, err)
	}
	var winners atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _ := s.ClaimLeaveNotice(ctx, -100, 5, time.Hour); ok {
				winners.Add(1)
			}
		}()
	}
	wg.Wait()
	if winners.Load() != 0 {
		t.Fatalf("%d duplicate notices", winners.Load())
	}
	if ok, _ := s.ClaimLeaveNotice(ctx, -100, 6, time.Hour); !ok {
		t.Fatal("another person is told")
	}
	if ok, _ := s.ClaimLeaveNotice(ctx, -200, 5, time.Hour); !ok {
		t.Fatal("another chat is told")
	}
	// Coming back clears it, so leaving again is told again.
	_ = s.ClearLeaveNotice(ctx, -100, 5)
	if ok, _ := s.ClaimLeaveNotice(ctx, -100, 5, time.Hour); !ok {
		t.Fatal("after a rejoin the next leave is told")
	}
	// A zero cooldown always allows.
	if ok, _ := s.ClaimLeaveNotice(ctx, -100, 5, 0); !ok {
		t.Fatal("zero cooldown")
	}
}

func TestLockChat(t *testing.T) {
	s := openLocks(t, "inst_A")
	ctx := context.Background()
	if info, _ := s.LockChat(ctx, -100); info.Tracked || info.Holds {
		t.Fatal("nothing locks -100 yet")
	}
	l, _ := s.UpsertLock(ctx, chatLock(-100, forcejoin.Mandatory, 0))
	if info, _ := s.LockChat(ctx, -100); !info.Tracked || !info.Holds {
		t.Fatalf("a mandatory library lock: %+v", info)
	}
	opt := forcejoin.Optional
	_, _ = s.PatchLock(ctx, l.ID, store.LockPatch{Mode: &opt})
	if info, _ := s.LockChat(ctx, -100); !info.Tracked || info.Holds {
		t.Fatalf("an optional lock is tracked but does not hold users: %+v", info)
	}
	c, _ := code.New("cy", "cy", "Y", 1, time.Now())
	c.Gates.RequireMembership = []int64{-100}
	_ = s.SaveCode(ctx, c)
	if info, _ := s.LockChat(ctx, -100); !info.Holds {
		t.Fatalf("a code that requires it holds users: %+v", info)
	}
}

func TestLocksAreInvisibleToAnotherInstance(t *testing.T) {
	a := openLocks(t, "inst_A")
	b := openSecond(t, "inst_B")
	ctx := context.Background()
	l, _ := a.UpsertLock(ctx, chatLock(-100, forcejoin.Mandatory, 2))
	_, _ = a.ClaimLeaveNotice(ctx, -100, 5, time.Hour)

	if lib, _ := b.LockLibrary(ctx); len(lib) != 0 {
		t.Fatalf("B sees %d of A's locks", len(lib))
	}
	if _, err := b.Lock(ctx, l.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B read A's lock: %v", err)
	}
	off := false
	if _, err := b.PatchLock(ctx, l.ID, store.LockPatch{Active: &off}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B patched A's lock: %v", err)
	}
	if err := b.DeleteLock(ctx, l.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B deleted A's lock: %v", err)
	}
	// B's claim for the same chat and person is independent of A's.
	if ok, _ := b.ClaimLeaveNotice(ctx, -100, 5, time.Hour); !ok {
		t.Fatal("B is told on its own")
	}
	if got, _ := a.Lock(ctx, l.ID); !got.Active {
		t.Fatal("A's lock was changed")
	}
}
