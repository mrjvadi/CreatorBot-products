package store_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/domain"
	"github.com/mrjvadi/products/channel-post/internal/store"
)

func TestSnapshotRoundTripAndClaim(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snap.json")
	m, err := store.NewMemory(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = m.PutChannel(domain.Channel{ID: "ch_1", InstanceID: "a", ChatID: -1, Title: "الف"})
	_ = m.PutDelivery(domain.Delivery{ID: "dl_1", InstanceID: "a", PublicationID: "pb_1",
		ChannelID: "ch_1", State: domain.DeliveryPending})
	_ = m.PutInbox(domain.InboxMessage{ID: "ib_1", InstanceID: "a", SenderHash: "hash", Text: "سلام"})

	// Claim is atomic: second claim fails.
	now := time.Now()
	if !m.ClaimDelivery("a", "dl_1", now) {
		t.Fatal("first claim should win")
	}
	if m.ClaimDelivery("a", "dl_1", now) {
		t.Fatal("second claim must fail")
	}
	// Another instance cannot claim or read it.
	if m.ClaimDelivery("b", "dl_1", now) {
		t.Fatal("cross-instance claim succeeded")
	}
	if _, err := m.Channel("b", "ch_1"); err == nil {
		t.Fatal("cross-instance read succeeded")
	}

	// Snapshot reload keeps data, including the inbox sender hash.
	m2, err := store.NewMemory(path)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := m2.InboxMessage("a", "ib_1")
	if err != nil || msg.SenderHash != "hash" {
		t.Fatalf("reloaded inbox=%+v err=%v", msg, err)
	}
	if _, err := m2.Channel("a", "ch_1"); err != nil {
		t.Fatal(err)
	}
}
