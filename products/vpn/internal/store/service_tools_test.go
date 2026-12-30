package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

func TestAnActionKeyIsClaimedOnceUnderConcurrentRetriesAndCanBeReleased(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	p, _ := s.CreatePanel(ctx, input("a"))
	if err := seedService(t, s, p.ID, 7, "vpn_abc123"); err != nil {
		t.Fatal(err)
	}
	svcs, _ := s.Services(ctx, store.ServiceFilter{})
	id := svcs[0].ID
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := s.ClaimAction(ctx, "same-key-0001", id, "add_gb", 1)
			if err != nil {
				t.Error(err)
			}
			if ok {
				mu.Lock()
				won++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if won != 1 {
		t.Fatalf("%d retries won the same key", won)
	}
	if err := s.ReleaseAction(ctx, "same-key-0001", id); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.ClaimAction(ctx, "same-key-0001", id, "add_gb", 1); !ok {
		t.Fatal("a released key must be usable again")
	}
	// a key is per service
	if _, err := s.ClaimAction(ctx, "same-key-0001", id+999, "add_gb", 1); err == nil {
		t.Fatal("a claim on a service that does not exist must fail")
	}
}

func TestOnHoldAccountLearnsItsEndDateWhenThePanelStartsCounting(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	p, _ := s.CreatePanel(ctx, input("a"))
	if _, _, err := s.EnsureUser(ctx, 7, "u"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	held, _, err := s.CreateService(ctx, store.NewService{UserID: 7, ProductTitle: "p", Currency: "IRT", PanelID: p.ID, Username: "held_001", Status: store.SvcOnHold})
	if err != nil {
		t.Fatal(err)
	}
	never, _, _ := s.CreateService(ctx, store.NewService{UserID: 7, ProductTitle: "p", Currency: "IRT", PanelID: p.ID, Username: "never_01", Status: store.SvcActive})
	end := now.Add(7 * 24 * time.Hour)
	seen := now.Add(-time.Minute)
	for _, id := range []int64{held.ID, never.ID} {
		if err := s.RecordSync(ctx, id, store.SyncUpdate{Used: 5, Status: store.SvcActive, PanelExpiresAt: end, OnlineAt: seen}, now); err != nil {
			t.Fatal(err)
		}
	}
	h, _ := s.Service(ctx, held.ID)
	n, _ := s.Service(ctx, never.ID)
	if h.ExpiresAt == nil || !h.ExpiresAt.Equal(end) {
		t.Fatalf("the on-hold account must take the date the panel started: %v", h.ExpiresAt)
	}
	if n.ExpiresAt != nil {
		t.Fatal("an account sold as never-ending must not get an end date from the panel")
	}
	if h.OnlineAt == nil || !h.OnlineAt.Equal(seen) {
		t.Fatalf("last activity %v", h.OnlineAt)
	}
	// a sync that does not report activity keeps the stored value
	if err := s.RecordSync(ctx, held.ID, store.SyncUpdate{Used: 6, Status: store.SvcActive}, now); err != nil {
		t.Fatal(err)
	}
	if h, _ = s.Service(ctx, held.ID); h.OnlineAt == nil {
		t.Fatal("a sync without activity erased it")
	}
}

func TestTheListQueryRefusesUnknownWordsAndKeepsRemovedOutOfEveryStateButItsOwn(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	if _, _, err := s.FindServices(ctx, store.ServiceQuery{State: "bogus"}); !errors.Is(err, store.ErrInvalid) {
		t.Fatal(err)
	}
	if _, _, err := s.FindServices(ctx, store.ServiceQuery{Sort: "id; drop table services"}); !errors.Is(err, store.ErrInvalid) {
		t.Fatal(err)
	}
	p, _ := s.CreatePanel(ctx, input("a"))
	if _, _, err := s.EnsureUser(ctx, 7, "u"); err != nil {
		t.Fatal(err)
	}
	v, _, _ := s.CreateService(ctx, store.NewService{UserID: 7, ProductTitle: "p", Currency: "IRT", PanelID: p.ID, Username: "gone_001", Status: store.SvcActive})
	if err := s.ApplyServiceChange(ctx, v.ID, store.ServiceChange{Status: store.SvcRemoved}); err != nil {
		t.Fatal(err)
	}
	for _, st := range []string{"", store.StateActive, store.StateNeverConnected, store.StateOnline, store.StateOutOfData} {
		if _, n, err := s.FindServices(ctx, store.ServiceQuery{State: st}); err != nil || n != 0 {
			t.Errorf("state %q shows a removed service (%d, %v)", st, n, err)
		}
	}
	if _, n, _ := s.FindServices(ctx, store.ServiceQuery{State: store.StateRemoved}); n != 1 {
		t.Fatal("removed is findable by its own state")
	}
	// notes and the device limit have their own bounds
	if err := s.SetServiceNote(ctx, v.ID, "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a note on a removed service: %v", err)
	}
}
