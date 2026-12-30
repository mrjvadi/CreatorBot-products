package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Lane B: delivery settings, preview chats and the total cap, on real
// Postgres as the app role.

func resetPreviews(t *testing.T) {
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
		if _, err := conn.Exec(ctx, `delete from preview_chats`); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeliverySettingsRoundTripAndDefaults(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()

	got, err := s.DeliverySettings(ctx)
	if err != nil || got != (code.DeliverySettings{DefaultAutoDeleteSeconds: 30}) {
		t.Fatalf("a fresh instance must default to 30 seconds: %+v %v", got, err)
	}

	want := code.DeliverySettings{
		Signature: "via {code} — {downloads}", SignatureOn: true, RemoveLinks: true,
		DefaultProtect: true, DefaultAutoDeleteSeconds: 30,
		WarnText: "{sec} ثانیه", WarnOff: true, WarnKeep: true,
	}
	if err := s.SaveDeliverySettings(ctx, want); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.DeliverySettings(ctx); got != want {
		t.Fatalf("round trip: %+v", got)
	}

	// Another instance sees none of it.
	other := openSecond(t, "inst_B")
	if g, _ := other.DeliverySettings(ctx); g != (code.DeliverySettings{DefaultAutoDeleteSeconds: 30}) {
		t.Fatalf("B read A's delivery settings: %+v", g)
	}

	// Invalid input is refused with ErrInvalid and changes nothing.
	bad := want
	bad.DefaultAutoDeleteSeconds = code.MaxAutoDeleteSeconds + 1
	if err := s.SaveDeliverySettings(ctx, bad); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("over-limit seconds accepted: %v", err)
	}
	if got, _ = s.DeliverySettings(ctx); got != want {
		t.Fatal("a refused save changed the settings")
	}
}

func TestApplyNewCodeDefaults(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	if err := s.SaveDeliverySettings(ctx, code.DeliverySettings{DefaultProtect: true, DefaultAutoDeleteSeconds: 10}); err != nil {
		t.Fatal(err)
	}
	c := s.ApplyNewCodeDefaults(ctx, newCode(t, "d1", "dflt", "Defaults"))
	if !c.ProtectContent || c.Gates.AutoDeleteAfter != 10*time.Second {
		t.Fatalf("defaults not applied: %+v", c)
	}
	if err := s.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}
	// An existing code is never rewritten by a later change of the defaults.
	if err := s.SaveDeliverySettings(ctx, code.DeliverySettings{}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.CodeBySlug(ctx, "dflt")
	if !got.ProtectContent || got.Gates.AutoDeleteAfter != 10*time.Second {
		t.Fatalf("existing code changed: %+v", got)
	}
}

func TestPreviewChats(t *testing.T) {
	a := open(t, "inst_A")
	b := openSecond(t, "inst_B")
	resetPreviews(t)
	ctx := context.Background()

	if err := a.AddPreviewChat(ctx, -1001, "  Main  "); err != nil {
		t.Fatal(err)
	}
	if err := a.AddPreviewChat(ctx, -1002, ""); err != nil {
		t.Fatal(err)
	}
	if err := a.AddPreviewChat(ctx, -1001, "Renamed"); err != nil { // upsert
		t.Fatal(err)
	}
	got, err := a.PreviewChats(ctx)
	if err != nil || len(got) != 2 || got[0].ChatID != -1001 || got[0].Title != "Renamed" {
		t.Fatalf("list: %+v %v", got, err)
	}
	if err := a.AddPreviewChat(ctx, 0, "x"); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("chat 0 accepted: %v", err)
	}

	// Tenant isolation and the same id as a different row.
	if got, _ := b.PreviewChats(ctx); len(got) != 0 {
		t.Fatalf("B sees A's preview chats: %+v", got)
	}
	if err := b.RemovePreviewChat(ctx, -1001); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B removed A's preview chat: %v", err)
	}
	if err := b.AddPreviewChat(ctx, -1001, "B's"); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.PreviewChats(ctx); got[0].Title != "Renamed" {
		t.Fatal("B's add touched A's row")
	}

	if err := a.RemovePreviewChat(ctx, -1002); err != nil {
		t.Fatal(err)
	}
	if err := a.RemovePreviewChat(ctx, -1002); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second remove: %v", err)
	}
}

func TestPreviewChatsAreBounded(t *testing.T) {
	a := open(t, "inst_A")
	resetPreviews(t)
	ctx := context.Background()
	for i := 1; i <= store.MaxPreviewChats; i++ {
		if err := a.AddPreviewChat(ctx, int64(-1000-i), ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.AddPreviewChat(ctx, -9999, ""); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("a %dth preview chat was accepted: %v", store.MaxPreviewChats+1, err)
	}
	// Renaming one that is already there is not "adding".
	if err := a.AddPreviewChat(ctx, -1001, "rename"); err != nil {
		t.Fatal(err)
	}
}

// The cap's whole point: N users race for the last places and exactly cap of
// them win, however the goroutines interleave.
func TestTotalCapHoldsUnderConcurrency(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	c := newCode(t, "cap1", "capped", "Capped")
	c.Gates.MaxTotalDeliveries = 5
	if err := s.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}

	const racers = 40
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		granted int
		refused int
		other   []error
	)
	start := make(chan struct{})
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(user int64) {
			defer wg.Done()
			<-start
			_, err := s.ReserveDelivery(ctx, c.ID, user)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				granted++
			case errors.Is(err, store.ErrCapReached):
				refused++
			default:
				other = append(other, err)
			}
		}(int64(1000 + i))
	}
	close(start)
	wg.Wait()
	if len(other) > 0 {
		t.Fatalf("unexpected errors: %v", other)
	}
	if granted != 5 || refused != racers-5 {
		t.Fatalf("granted %d, refused %d; want 5 and %d", granted, refused, racers-5)
	}
	if n, _ := s.CodeDeliveries(ctx, c.ID); n != 5 {
		t.Fatalf("the code has %d deliveries, not 5", n)
	}
}

func TestTheLastPlaceGoesToExactlyOneOfTwo(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	c := newCode(t, "cap2", "last", "Last")
	c.Gates.MaxTotalDeliveries = 2
	if err := s.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReserveDelivery(ctx, c.ID, 1); err != nil { // cap-1 used
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, results[i] = s.ReserveDelivery(ctx, c.ID, int64(10+i))
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, err := range results {
		if err == nil {
			ok++
		} else if !errors.Is(err, store.ErrCapReached) {
			t.Fatal(err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d of two racers got the last place", ok)
	}
}

func TestReleasedPlaceCanBeTakenAgain(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	c := newCode(t, "cap3", "release", "Release")
	c.Gates.MaxTotalDeliveries = 1
	if err := s.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}
	id, err := s.ReserveDelivery(ctx, c.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReserveDelivery(ctx, c.ID, 2); !errors.Is(err, store.ErrCapReached) {
		t.Fatalf("over the cap: %v", err)
	}
	if err := s.ReleaseDelivery(ctx, id); err != nil { // the send failed
		t.Fatal(err)
	}
	id2, err := s.ReserveDelivery(ctx, c.ID, 2)
	if err != nil {
		t.Fatalf("a released place was lost: %v", err)
	}
	// Completing a reservation records the messages for auto-delete.
	if err := s.SetDeliveryMessages(ctx, id2, []int64{7, 8}); err != nil {
		t.Fatal(err)
	}
	n, _ := s.Deliveries(ctx, c.ID, 2)
	if n != 1 {
		t.Fatalf("the reserved delivery must count once for the user, got %d", n)
	}
}

func TestACodeWithoutACapIsNeverRefused(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	c := newCode(t, "cap4", "nocap", "No cap")
	if err := s.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		if _, err := s.ReserveDelivery(ctx, c.ID, int64(i)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCapIsPerInstance(t *testing.T) {
	a := open(t, "inst_A")
	b := openSecond(t, "inst_B")
	ctx := context.Background()
	c := newCode(t, "cap5", "same", "Same")
	c.Gates.MaxTotalDeliveries = 1
	if err := a.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ReserveDelivery(ctx, c.ID, 1); err != nil {
		t.Fatal(err)
	}
	// B cannot reserve against A's code: it does not exist for B.
	if _, err := b.ReserveDelivery(ctx, c.ID, 2); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B reserved against A's code: %v", err)
	}
}
